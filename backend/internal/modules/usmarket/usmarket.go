package usmarket

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
)

const (
	batchSize   = 100
	lastGoodKey = "usmarket:last_good"
)

var lastGoodTTL = 7 * 24 * time.Hour

// QuoteSource 批量获取腾讯美股行情（ticker → 原始字段）。
type QuoteSource func(ctx context.Context, tickers []string) (map[string][]string, error)

// Service 是美股观察业务逻辑。
type Service struct {
	cache  *cache.Cache
	now    func() time.Time
	quotes QuoteSource
}

// NewService 创建服务；c 可为 nil（无 last_good 兜底）。
func NewService(c *cache.Cache) *Service {
	return &Service{cache: c, now: time.Now}
}

// WithQuoteSource 注入行情源。
func (s *Service) WithQuoteSource(f QuoteSource) *Service {
	s.quotes = f
	return s
}

// Snapshot 查询 4 大指数 + 312 只代表股，按成交额降序展示。
func (s *Service) Snapshot(ctx context.Context) map[string]any {
	idxCodes := make([]string, 0, len(indices))
	for _, it := range indices {
		idxCodes = append(idxCodes, it.Code)
	}
	idxRaw := map[string][]string{}
	if s.quotes != nil {
		if got, err := s.quotes(ctx, idxCodes); err == nil {
			idxRaw = got
		}
	}
	indicesOut := make([]map[string]any, 0, len(indices))
	for _, it := range indices {
		indicesOut = append(indicesOut, quote(idxRaw[it.Code], it.Code, it.Name))
	}

	raw := make(map[string][]string)
	if s.quotes != nil {
		batches := make([][]string, 0, len(tickers)/batchSize+1)
		for i := 0; i < len(tickers); i += batchSize {
			end := i + batchSize
			if end > len(tickers) {
				end = len(tickers)
			}
			batches = append(batches, tickers[i:end])
		}
		// 各批独立，限并发抓取。
		results := make([]map[string][]string, len(batches))
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for i, b := range batches {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int, b []string) {
				defer wg.Done()
				defer func() { <-sem }()
				if got, err := s.quotes(ctx, b); err == nil {
					results[i] = got
				}
			}(i, b)
		}
		wg.Wait()
		for _, m := range results {
			for k, v := range m {
				raw[k] = v
			}
		}
	}

	stocks := make([]map[string]any, 0, len(tickers))
	for _, t := range tickers {
		q := quote(raw[t], t, "")
		if q["price"] != nil {
			stocks = append(stocks, q)
		}
	}
	sort.SliceStable(stocks, func(i, j int) bool {
		return orZero(stocks[i]["amount"]) > orZero(stocks[j]["amount"])
	})

	pcts := make([]float64, 0, len(stocks))
	up, down, flat := 0, 0, 0
	for _, st := range stocks {
		if p, ok := st["pct"].(float64); ok {
			pcts = append(pcts, p)
			switch {
			case p > 0:
				up++
			case p < 0:
				down++
			default:
				flat++
			}
		}
	}
	breadth := map[string]any{"up": up, "down": down, "flat": flat, "avg_pct": nil}
	if len(pcts) > 0 {
		sum := 0.0
		for _, p := range pcts {
			sum += p
		}
		breadth["avg_pct"] = numutil.Round(sum/float64(len(pcts)), 2)
	}

	stamps := make([]string, 0)
	for _, q := range indicesOut {
		if ts, ok := q["updated_at"].(string); ok && ts != "" {
			stamps = append(stamps, ts)
		}
	}
	for _, q := range stocks {
		if ts, ok := q["updated_at"].(string); ok && ts != "" {
			stamps = append(stamps, ts)
		}
	}
	var updatedAt any
	if len(stamps) > 0 {
		sort.Strings(stamps)
		updatedAt = stamps[len(stamps)-1]
	}

	hot := stocks
	if len(hot) > 8 {
		hot = hot[:8]
	}
	result := map[string]any{
		"indices": indicesOut, "stocks": stocks, "hot": hot,
		"pool_size": len(tickers), "breadth": breadth, "source": "tencent",
		"updated_at": updatedAt, "error": nil, "stale": false,
	}
	if len(stocks) > 0 {
		s.saveLastGood(ctx, result)
		return result
	}
	if last := s.loadLastGood(ctx); last != nil {
		last["stale"] = true
		upd := last["updated_at"]
		if upd == nil {
			upd = "时间未知"
		}
		last["error"] = fmt.Sprintf("行情源暂无数据，显示上次成功快照（%v，美东时间）", upd)
		return last
	}
	return emptySnapshot("行情源暂无数据，且无历史快照可回退")
}

// quote 组装单个标的行情。字段下标与原实现一致。
func quote(f []string, code, name string) map[string]any {
	display := name
	if display == "" {
		if len(f) > 1 && f[1] != "" {
			display = f[1]
		} else {
			display = code
		}
	}
	if len(f) == 0 {
		return map[string]any{
			"code": code, "name": display, "price": nil, "change": nil,
			"pct": nil, "high": nil, "low": nil, "amount": nil,
			"market_cap": nil, "updated_at": nil,
		}
	}
	var marketCap any
	if cap := fieldNum(f, 45); cap != nil {
		marketCap = *cap * 1e8
	}
	var updatedAt any
	if len(f) > 30 {
		updatedAt = f[30]
	}
	return map[string]any{
		"code": code, "name": display,
		"price": opt(fieldNum(f, 3)), "change": opt(fieldNum(f, 31)),
		"pct": opt(fieldNum(f, 32)), "high": opt(fieldNum(f, 33)),
		"low": opt(fieldNum(f, 34)), "amount": opt(fieldNum(f, 37)),
		"market_cap": marketCap, "updated_at": updatedAt,
	}
}

func emptySnapshot(message string) map[string]any {
	idx := make([]map[string]any, 0, len(indices))
	for _, it := range indices {
		idx = append(idx, quote(nil, it.Code, it.Name))
	}
	return map[string]any{
		"indices": idx, "stocks": []map[string]any{}, "hot": []map[string]any{},
		"pool_size": len(tickers),
		"breadth":   map[string]any{"up": 0, "down": 0, "flat": 0, "avg_pct": nil},
		"source":    "tencent", "updated_at": nil, "error": message, "stale": false,
	}
}

func (s *Service) saveLastGood(ctx context.Context, data map[string]any) {
	if s.cache == nil {
		return
	}
	s.cache.SetJSON(ctx, lastGoodKey, data, lastGoodTTL)
}

func (s *Service) loadLastGood(ctx context.Context) map[string]any {
	if s.cache == nil {
		return nil
	}
	var last map[string]any
	if !s.cache.GetJSON(ctx, lastGoodKey, &last) {
		return nil
	}
	return last
}

func fieldNum(f []string, i int) *float64 {
	if i >= len(f) {
		return nil
	}
	v := f[i]
	if v == "" || v == "-" {
		return nil
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return nil
	}
	return &n
}

func opt(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func orZero(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}
