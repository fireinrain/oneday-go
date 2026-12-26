package live

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// THSAnomaly 是盘面异动解读条目（领域类型，隔离具体行情源）。
type THSAnomaly struct {
	AnalysisID       string
	Domain           string
	AnalysisContent  string
	KeyWordList      []string
	AnomalyType      string
	TagCode          string
	TagName          string
	LinkURL          string
	CreateTime       int64
	LastAnomalyTime  int64
	FirstPublishTime int64
}

// THSHotStock 是热股榜单条目（领域类型，隔离具体行情源）。
type THSHotStock struct {
	THSCode    string
	Ticker     string
	Name       string
	Rank       int
	Heat       string
	RankChange int
	RankTrend  string
}

// Service 是盘面动态业务逻辑。
type Service struct {
	store     Store
	changes   *ChangesSource
	telegraph *TelegraphSource
	yesterday *YesterdaySource
	now       func() time.Time
	cache     *cache.Cache

	thsChanges    func(ctx context.Context) ([]THSAnomaly, error)
	thsPopularity func(ctx context.Context, limit int) ([]THSHotStock, error)
}

// WithCache 注入 Redis 缓存（未注入时退化为每次实时抓取）。
func (s *Service) WithCache(c *cache.Cache) *Service {
	s.cache = c
	return s
}

// WithTHSSources 注入同花顺官方数据源（未注入时端点返回 503）。
func (s *Service) WithTHSSources(
	changes func(ctx context.Context) ([]THSAnomaly, error),
	popularity func(ctx context.Context, limit int) ([]THSHotStock, error),
) *Service {
	s.thsChanges, s.thsPopularity = changes, popularity
	return s
}

// THSChanges 返回盘面异动解读。
func (s *Service) THSChanges(ctx context.Context) ([]THSAnomaly, error) {
	if s.thsChanges == nil {
		return nil, errors.New("同花顺数据源未配置")
	}
	return s.thsChanges(ctx)
}

// THSPopularity 返回热股榜单。
func (s *Service) THSPopularity(ctx context.Context, limit int) ([]THSHotStock, error) {
	if s.thsPopularity == nil {
		return nil, errors.New("同花顺数据源未配置")
	}
	return s.thsPopularity(ctx, limit)
}

// NewService 创建服务。
func NewService(st Store, changes *ChangesSource) *Service {
	return &Service{store: st, changes: changes, now: time.Now}
}

// WithTelegraph 注入电报数据源。
func (s *Service) WithTelegraph(t *TelegraphSource) *Service {
	s.telegraph = t
	return s
}

// WithYesterday 注入昨涨停数据源。
func (s *Service) WithYesterday(y *YesterdaySource) *Service {
	s.yesterday = y
	return s
}

// Telegraph 返回财联社当日电报（带市场状态）。
//
// TTL 对齐 Python 版（@cached(ttl=30)）。市场状态随响应一起缓存，与另外两个 live 接口一致。
func (s *Service) Telegraph(ctx context.Context, category, before string, pages int) (TelegraphResult, error) {
	if s.telegraph == nil {
		return TelegraphResult{}, apperr.New(502, 502, "财联社电报数据源未配置")
	}
	loader := func(loadCtx context.Context) (any, error) {
		res, ferr := s.telegraph.Fetch(loadCtx, category, before, pages)
		if ferr != nil {
			return nil, ferr
		}
		res.N = MarketStatus(s.now())
		return res, nil
	}
	res, err := getOrSetLive[TelegraphResult](s.cache,
		cache.Key(liveCachePrefix, "telegraph", []string{category, before, strconv.Itoa(pages)}),
		telegraphTTL, loader, ctx)
	if err != nil {
		return TelegraphResult{}, apperr.New(502, 502, "财联社电报获取失败: "+err.Error())
	}
	return res, nil
}

// 盘面接口缓存 key 前缀与按市场状态自适应的 TTL。
//
// TTL 对齐 Python 版（fight-for-stock/app/routers/live.py）：
// changes=15s、yesterday-zt=60s。两个接口每次抓取东财本身就要约 0.6s，
// 15s/60s 的缓存既能把绝大多数重复请求压到毫秒级，又不会让盘中数据明显滞后。
const (
	liveCachePrefix = "api:live"
	changesTTL      = 15 * time.Second
	yesterdayTTL    = 60 * time.Second
	telegraphTTL    = 30 * time.Second
)

// getOrSetLive 读缓存或执行 loader，并把结果安全还原为具体类型。
//
// cache.GetOrSet 在「命中 Redis」时返回 JSON 反序列化后的 map[string]any，
// 在「刚执行 loader」时返回 loader 给的原值。两种情况统一走一次 JSON 往返，
// 保证调用方拿到的始终是同一种结构，不因命中与否而改变行为。
func getOrSetLive[T any](c *cache.Cache, key string, ttl time.Duration,
	loader func(context.Context) (any, error), ctx context.Context) (T, error) {
	var zero T
	if c == nil || !c.Available() {
		anyV, err := loader(ctx)
		if err != nil {
			return zero, err
		}
		return toLiveValue[T](anyV)
	}
	anyV, err := c.GetOrSet(ctx, key, ttl, loader)
	if err != nil {
		return zero, err
	}
	return toLiveValue[T](anyV)
}

// toLiveValue 通过 JSON 往返把缓存值还原为具体类型。
func toLiveValue[T any](v any) (T, error) {
	var out T
	raw, err := json.Marshal(v)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// yesterdayKeyTags 取缓存 key 的日期维度：显式 date 或当日（与抓取目标日一致）。
func (s *Service) yesterdayKeyDate(date string) string {
	if date != "" {
		return date
	}
	return s.now().In(timeutil.CN).Format("20060102")
}

// YesterdayZT 返回昨日涨停今日表现（带市场状态）。
func (s *Service) YesterdayZT(ctx context.Context, date string) (YesterdayResult, error) {
	if s.yesterday == nil {
		return YesterdayResult{}, apperr.New(502, 502, "东财昨涨停数据源未配置")
	}
	// 与 Python 版一致：市场状态随响应一起缓存（N 在 loader 内计算）。
	loader := func(loadCtx context.Context) (any, error) {
		res, ferr := s.yesterday.Fetch(loadCtx, date, 7)
		if ferr != nil {
			return nil, ferr
		}
		res.N = MarketStatus(s.now())
		return res, nil
	}
	res, err := getOrSetLive[YesterdayResult](s.cache,
		cache.Key(liveCachePrefix, "yzt", []string{s.yesterdayKeyDate(date)}),
		yesterdayTTL, loader, ctx)
	if err != nil {
		return YesterdayResult{}, apperr.New(502, 502, "东财昨日涨停表现获取失败: "+err.Error())
	}
	return res, nil
}

// CaptureYesterdayZT 抓取并落库某表现日的昨涨停表现（当天已有记录则跳过）。
// 返回写入行数。
func (s *Service) CaptureYesterdayZT(ctx context.Context, date string) (int, error) {
	if s.yesterday == nil {
		return 0, apperr.New(502, 502, "东财昨涨停数据源未配置")
	}
	res, err := s.YesterdayZT(ctx, date)
	if err != nil {
		return 0, err
	}
	if len(res.Items) == 0 {
		return 0, nil
	}
	exists, err := s.store.YesterdayZTPerfExists(ctx, date)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	if exists {
		return 0, nil
	}
	rows := make([]map[string]any, 0, len(res.Items))
	for _, it := range res.Items {
		rows = append(rows, map[string]any{
			"date": date, "code": it.Code, "name": it.Name, "price": it.Price,
			"zt_price": it.ZTPrice, "change_pct": it.ChangePct, "amount": it.Amount,
			"turnover_rate": it.TurnoverRate, "amplitude": it.Amplitude,
			"open_ratio": it.OpenRatio, "yesterday_cont": it.YesterdayCont,
			"sector": it.Sector, "zt_days": it.ZTDays, "zt_count": it.ZTCount,
		})
	}
	n, err := s.store.SaveYesterdayZTPerf(ctx, rows)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	return n, nil
}

// Changes 返回东财盘口异动（带市场状态）。
func (s *Service) Changes(ctx context.Context, changeType string, filterST bool, limit int) (ChangesResult, error) {
	if _, ok := ChangeTypeMap[changeType]; !ok {
		return ChangesResult{}, apperr.Validation("不支持的异动类型: " + changeType)
	}
	if s.changes == nil {
		return ChangesResult{}, apperr.New(502, 502, "东财盘口异动数据源未配置")
	}
	// 与 Python 版一致：市场状态随响应一起缓存（N 在 loader 内计算）。
	loader := func(loadCtx context.Context) (any, error) {
		res, ferr := s.changes.Fetch(loadCtx, changeType, filterST, limit)
		if ferr != nil {
			return nil, ferr
		}
		res.N = MarketStatus(s.now())
		return res, nil
	}
	res, err := getOrSetLive[ChangesResult](s.cache,
		cache.Key(liveCachePrefix, "changes", []string{changeType, strconv.FormatBool(filterST), strconv.Itoa(limit)}),
		changesTTL, loader, ctx)
	if err != nil {
		return ChangesResult{}, apperr.New(502, 502, "东财盘口异动获取失败: "+err.Error())
	}
	return res, nil
}

// YesterdayZTStats 返回落库的昨涨停按日聚合。
func (s *Service) YesterdayZTStats(ctx context.Context, days int) (map[string]any, error) {
	series, err := s.store.YesterdayZTPerfStats(ctx, days)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"series": series}, nil
}

// YesterdayZTDetail 返回某日昨涨停明细。
func (s *Service) YesterdayZTDetail(ctx context.Context, date string) (map[string]any, error) {
	items, err := s.store.GetYesterdayZTPerf(ctx, date)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"date": date, "items": items}, nil
}
