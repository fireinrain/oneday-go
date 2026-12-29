// Package watchlist 迁移自选观察模块。
//
// 端点：自选 CRUD、批量删除、提醒阈值、批量行情、分组 CRUD 与分组条目。
// 区间涨幅在本地无日 K 时会补抓一次（需注入 KlineEnsurer）。
package watchlist

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/marketclock"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

const (
	quoteTTL = 5 * time.Second
	rangeTTL = time.Hour
)

// RangeProvider 返回某票的区间涨幅与均线（maN / pctN）。
type RangeProvider func(ctx context.Context, code string) map[string]any

// KlineEnsurer 按需补齐个股日线。
type KlineEnsurer func(ctx context.Context, code, start, end string) error

// Service 是自选业务逻辑。
type Service struct {
	store  Store
	quotes QuoteProvider
	ranges RangeProvider
	cache  *cache.Cache
	now    func() time.Time
	ensure KlineEnsurer
}

// NewService 创建服务；quotes / ranges / cache 均可为 nil。
func NewService(st Store, quotes QuoteProvider, ranges RangeProvider, c *cache.Cache) *Service {
	return &Service{store: st, quotes: quotes, ranges: ranges, cache: c, now: time.Now}
}

// WithKlineEnsurer 注入日线补抓器（本地无 K 线时使用）。
func (s *Service) WithKlineEnsurer(f KlineEnsurer) *Service {
	s.ensure = f
	return s
}

func (s *Service) status() string { return marketclock.Status(s.now()) }

// List 返回自选列表，可附带行情与区间涨幅。
func (s *Service) List(ctx context.Context, withQuote, withPct bool) (map[string]any, error) {
	items, err := s.store.ListWatchlist(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	// 历史自选可能包含北交所/北证/新三板标的，读取时统一剔除。
	cleanItems := make([]map[string]any, 0, len(items))
	for _, it := range items {
		if stockcode.IsExcludedCode(dbval.String(it, "code")) {
			continue
		}
		cleanItems = append(cleanItems, it)
	}
	items = cleanItems
	if len(items) == 0 {
		return map[string]any{"items": []map[string]any{}, "market_status": s.status()}, nil
	}

	if withQuote && s.quotes != nil {
		codes := make([]string, 0, len(items))
		for _, it := range items {
			codes = append(codes, dbval.String(it, "code"))
		}
		// 行情失败时与原实现一样降级为空（fetch_quotes 内部吞异常）。
		if quotes, err := s.quotes(ctx, codes); err == nil {
			for _, it := range items {
				code := dbval.String(it, "code")
				q, ok := quotes[code]
				if !ok {
					continue
				}
				it["quote"] = q
				if dbval.String(it, "name") == "" && q.Name != "" {
					it["name"] = q.Name
				}
			}
		}
	}

	if withPct && s.ranges != nil {
		for _, it := range items {
			for k, v := range s.rangeData(ctx, dbval.String(it, "code")) {
				it[k] = v
			}
		}
	}
	return map[string]any{"items": items, "market_status": s.status()}, nil
}

// Add 添加自选（重复添加幂等）。add_price 尝试用行情补齐。
func (s *Service) Add(ctx context.Context, in AddInput) (map[string]any, error) {
	code := strings.TrimSpace(in.Code)
	if len(code) != 6 || !isDigits(code) {
		return nil, apperr.BadRequest("code 必须为 6 位数字")
	}
	if stockcode.IsExcludedCode(code) {
		return nil, apperr.BadRequest("已按规则排除北交所/北证/新三板股票")
	}
	var addPrice *float64
	if s.quotes != nil {
		if quotes, err := s.quotes(ctx, []string{code}); err == nil {
			if q, ok := quotes[code]; ok {
				addPrice = q.Price
			}
		}
	}
	kind := in.Kind
	if kind == "" {
		kind = "stock"
	}
	id, err := s.store.AddWatchlist(ctx, code, strings.TrimSpace(in.Name), kind, addPrice)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"id": id, "code": code}, nil
}

// Remove 删除单条自选。
func (s *Service) Remove(ctx context.Context, id int64) error {
	ok, err := s.store.RemoveWatchlist(ctx, id)
	if err != nil {
		return apperr.Internal(err)
	}
	if !ok {
		return apperr.NotFound("自选不存在")
	}
	return nil
}

// Import 批量导入自选/分组（单次上限 500 只）。
// 无效代码逐条返回，不因个别脏行中断整批。
func (s *Service) Import(ctx context.Context, in ImportInput) (store.ImportResult, error) {
	total := len(in.Rows)
	for _, g := range in.Groups {
		total += len(g.Stocks)
	}
	if total > 500 {
		return store.ImportResult{}, apperr.BadRequest("单次最多导入 500 只自选")
	}

	codes := make([]string, 0, total)
	seen := make(map[string]bool, total)
	collect := func(code string) {
		code = strings.TrimSpace(code)
		if len(code) == 6 && isDigits(code) && !stockcode.IsExcludedCode(code) && !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
	}
	for _, g := range in.Groups {
		for _, st := range g.Stocks {
			collect(st.Code)
		}
	}
	for _, st := range in.Rows {
		collect(st.Code)
	}

	prices := make(map[string]*float64, len(codes))
	if s.quotes != nil && len(codes) > 0 {
		if quotes, err := s.quotes(ctx, codes); err == nil {
			for code, q := range quotes {
				prices[code] = q.Price
			}
		}
	}

	groups := make([]store.ImportGroup, 0, len(in.Groups))
	for _, g := range in.Groups {
		stocks := make([]store.ImportStock, 0, len(g.Stocks))
		for _, st := range g.Stocks {
			stocks = append(stocks, store.ImportStock{Code: st.Code, Name: st.Name})
		}
		groups = append(groups, store.ImportGroup{Name: g.Name, Stocks: stocks})
	}
	rows := make([]store.ImportStock, 0, len(in.Rows))
	for _, st := range in.Rows {
		rows = append(rows, store.ImportStock{Code: st.Code, Name: st.Name})
	}

	res, err := s.store.ImportWatchlist(ctx, groups, rows, in.GroupID, prices)
	if err != nil {
		return store.ImportResult{}, apperr.Internal(err)
	}
	return res, nil
}

// RemoveMany 批量彻底删除（连同分组关联）。
func (s *Service) RemoveMany(ctx context.Context, ids []int64) (map[string]any, error) {
	if len(ids) == 0 {
		return nil, apperr.Validation("ids: 至少一项")
	}
	clean := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] && len(clean) < 500 {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	removed, err := s.store.RemoveWatchlistMany(ctx, clean)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"ids": clean, "removed": removed}, nil
}

// SetAlerts 更新提醒阈值。
func (s *Service) SetAlerts(ctx context.Context, id int64, in AlertsInput) error {
	err := s.store.SetWatchlistAlerts(ctx, id, store.WatchlistAlerts{
		PctUp: in.PctUp, PctDown: in.PctDown, Price: in.Price,
		PriceDown: in.PriceDown, MA: in.MA, MADir: in.MADir,
	})
	if err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// Quote 按代码批量返回行情（缓存 5s）。
func (s *Service) Quote(ctx context.Context, codes []string) (map[string]any, error) {
	clean := make([]string, 0, len(codes))
	for _, code := range codes {
		if code == "" || stockcode.IsExcludedCode(code) {
			continue
		}
		clean = append(clean, code)
	}
	codes = clean
	if len(codes) == 0 {
		return map[string]any{"quotes": map[string]Quote{}}, nil
	}
	load := func(ctx context.Context) (map[string]Quote, error) {
		if s.quotes == nil {
			return map[string]Quote{}, nil
		}
		q, err := s.quotes(ctx, codes)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		return q, nil
	}
	var (
		quotes map[string]Quote
		err    error
	)
	if s.cache != nil {
		// 用 JSON 缓存路径：Redis 命中会反序列化为 map[string]any，
		// 不能再对缓存值做 map[string]Quote 类型断言，否则命中时永远返回空行情。
		var raw json.RawMessage
		raw, err = s.cache.GetOrSetJSON(ctx, cache.Key("api", "watchlist/quote",
			map[string]any{"codes": codes}), quoteTTL, func(ctx context.Context) (any, error) {
			return load(ctx)
		})
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &quotes); err != nil {
			return nil, apperr.Internal(err)
		}
	} else {
		quotes, err = load(ctx)
		if err != nil {
			return nil, err
		}
	}
	if quotes == nil {
		quotes = map[string]Quote{}
	}
	for code := range quotes {
		if stockcode.IsExcludedCode(code) {
			delete(quotes, code)
		}
	}
	return map[string]any{"quotes": quotes, "market_status": s.status()}, nil
}

// Groups 返回全部分组及条目。
func (s *Service) Groups(ctx context.Context) ([]map[string]any, error) {
	groups, err := s.store.ListWatchlistGroups(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	for _, g := range groups {
		items, _ := g["items"].([]map[string]any)
		clean := make([]map[string]any, 0, len(items))
		for _, it := range items {
			if stockcode.IsExcludedCode(dbval.String(it, "code")) {
				continue
			}
			clean = append(clean, it)
		}
		g["items"] = clean
	}
	return groups, nil
}

// CreateGroup 新建分组。
func (s *Service) CreateGroup(ctx context.Context, name string) (int64, error) {
	id, err := s.store.CreateWatchlistGroup(ctx, name)
	if err != nil {
		if strings.Contains(err.Error(), "不能为空") {
			return 0, apperr.BadRequest(err.Error())
		}
		return 0, apperr.Internal(err)
	}
	return id, nil
}

// UpdateGroup 修改分组；无字段或不存在返回 404。
func (s *Service) UpdateGroup(ctx context.Context, id int64, in GroupUpdateInput) error {
	ok, err := s.store.UpdateWatchlistGroup(ctx, id, in.Name, in.SortOrder)
	if err != nil {
		if strings.Contains(err.Error(), "不能为空") {
			return apperr.BadRequest(err.Error())
		}
		return apperr.Internal(err)
	}
	if !ok {
		return apperr.NotFound("分组不存在或无更新")
	}
	return nil
}

// DeleteGroup 删除分组。
func (s *Service) DeleteGroup(ctx context.Context, id int64) error {
	ok, err := s.store.DeleteWatchlistGroup(ctx, id)
	if err != nil {
		return apperr.Internal(err)
	}
	if !ok {
		return apperr.NotFound("分组不存在")
	}
	return nil
}

// AddGroupItem 把自选加入分组。
func (s *Service) AddGroupItem(ctx context.Context, groupID, watchlistID int64) (bool, error) {
	ok, err := s.store.AddToWatchlistGroup(ctx, groupID, watchlistID)
	if err != nil {
		return false, apperr.Internal(err)
	}
	return ok, nil
}

// RemoveGroupItem 从分组移除自选。
func (s *Service) RemoveGroupItem(ctx context.Context, groupID, watchlistID int64) (bool, error) {
	ok, err := s.store.RemoveFromWatchlistGroup(ctx, groupID, watchlistID)
	if err != nil {
		return false, apperr.Internal(err)
	}
	return ok, nil
}

// rangeData 计算并缓存区间涨幅/均线（缓存 key 与原实现一致）。
// 注：曾评估过一次窗口函数批量查询，75 只票实测 272ms，
// 远慢于逐票 LIMIT 查询（7.7ms），故保留逐票。
func (s *Service) rangeData(ctx context.Context, code string) map[string]any {
	if s.ranges == nil || stockcode.IsExcludedCode(code) {
		return map[string]any{}
	}
	compute := func(ctx context.Context) any {
		data := s.ranges(ctx, code)
		if s.ensure != nil && allPctMissing(data) {
			now := s.now().In(timeutil.CN)
			start := now.AddDate(0, 0, -180).Format(timeutil.DateLayout)
			end := now.Format(timeutil.DateLayout)
			if err := s.ensure(ctx, code, start, end); err == nil {
				data = s.ranges(ctx, code)
			}
		}
		return data
	}
	if s.cache == nil {
		m, _ := compute(ctx).(map[string]any)
		return m
	}
	raw, err := s.cache.GetOrSet(ctx, "watchlist:rangedata:"+code, rangeTTL,
		func(ctx context.Context) (any, error) { return compute(ctx), nil })
	if err != nil {
		return map[string]any{}
	}
	m, _ := raw.(map[string]any)
	return m
}

// allPctMissing 判断 5/10/30/60 日涨幅是否全为空（与原实现的补抓条件一致）。
func allPctMissing(data map[string]any) bool {
	for _, n := range []string{"pct_5", "pct_10", "pct_30", "pct_60"} {
		if data[n] != nil {
			return false
		}
	}
	return true
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
