// Package dataadmin 迁移「数据管理」的基础只读端点。
//
// 已迁移：数据库状态、池数据查询。
// 未迁移：手工抓取、日线回补、备份下载（依赖外部数据源与文件任务）。
package dataadmin

import (
	"context"
	"log/slog"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Service 是数据管理业务逻辑。
type Service struct {
	store          Store
	now            func() time.Time
	poolFetch      PoolFetcher
	snapshotSource SnapshotSource
	upReasonSource func(ctx context.Context) (map[string]string, error)
	cache          *cache.Cache
}

// WithCache 注入 Redis 缓存。
func (s *Service) WithCache(c *cache.Cache) *Service {
	s.cache = c
	return s
}

// WithUpReasonSource 注入涨停原因抓取器（财联社，仅当天有效）。
func (s *Service) WithUpReasonSource(f func(ctx context.Context) (map[string]string, error)) *Service {
	s.upReasonSource = f
	return s
}

// EnrichLimitUpReasons 仅在 date 为今天时补充涨停原因（尽力而为）。
func (s *Service) EnrichLimitUpReasons(ctx context.Context, date string) {
	if s.upReasonSource == nil {
		return
	}
	if date != s.now().In(timeutil.CN).Format(timeutil.DateLayout) {
		return
	}
	reasons, err := s.upReasonSource(ctx)
	if err != nil || len(reasons) == 0 {
		return
	}
	if _, err := s.store.UpdateLimitUpReasons(ctx, date, reasons); err != nil {
		slog.Default().Warn("补充涨停原因失败", "date", date, "error", err)
	}
}

// SnapshotSource 抓取全市场快照原始行。
type SnapshotSource func(ctx context.Context) ([]map[string]any, error)

// WithSnapshotSource 注入全市场快照抓取器。
func (s *Service) WithSnapshotSource(f SnapshotSource) *Service {
	s.snapshotSource = f
	return s
}

// EnsureSnapshot 确保某日全市场快照已入库（幂等）。
func (s *Service) EnsureSnapshot(ctx context.Context, date string) (map[string]any, error) {
	exists, err := s.store.SnapshotExists(ctx, date)
	if err != nil {
		return nil, err
	}
	if exists {
		return map[string]any{"date": date, "status": "cached", "count": 0}, nil
	}
	if s.snapshotSource == nil {
		return map[string]any{"date": date, "status": "empty", "count": 0}, nil
	}
	rows, err := s.snapshotSource(ctx)
	if err != nil {
		slog.Default().Error("全市场快照抓取失败", "date", date, "error", err)
		return map[string]any{"date": date, "status": "failed", "count": 0, "error": "全市场快照抓取失败，请稍后重试"}, nil
	}
	if len(rows) == 0 {
		return map[string]any{"date": date, "status": "empty", "count": 0}, nil
	}
	n, err := s.store.SaveMarketSnapshot(ctx, date, rows)
	if err != nil {
		return nil, err
	}
	if err := s.store.SetFetchMeta(ctx, date, "snapshot"); err != nil {
		slog.Default().Warn("写入快照抓取标记失败", "date", date, "error", err)
	}
	return map[string]any{"date": date, "status": "ok", "count": n}, nil
}

// NewService 创建服务。
func NewService(st Store) *Service { return &Service{store: st, now: time.Now} }

// Status 返回数据库状态。
func (s *Service) Status(ctx context.Context) (map[string]any, error) {
	// 数据池/K线统计与库大小属低频展示数据，缓存 60s 以摊掉偶发慢查询，
	// 60s 滞后对「数据管理」查看场景无业务影响。
	if s.cache != nil && s.cache.Available() {
		var cached map[string]any
		if s.cache.GetJSON(ctx, statusCacheKey, &cached) {
			return cached, nil
		}
	}
	out, err := s.status(ctx)
	if err != nil {
		return nil, err
	}
	if s.cache != nil && s.cache.Available() {
		s.cache.SetJSON(ctx, statusCacheKey, out, statusCacheTTL)
	}
	return out, nil
}

// PurgeBeijing 物理清理北交所/北证/新三板数据，并清空接口缓存，避免仍读到清理前的统计。
func (s *Service) PurgeBeijing(ctx context.Context) (*store.PurgeBeijingResult, error) {
	res, err := s.store.PurgeBeijingData(ctx)
	// 清理可能在提交后因汇总重算返回告警/错误，无论结果如何都失效接口缓存，避免继续读取旧统计。
	if s.cache != nil && s.cache.Available() {
		if _, cerr := s.cache.InvalidatePrefix(ctx, "api:"); cerr != nil {
			slog.Default().Warn("清理北交所数据后失效缓存失败", "error", cerr)
		}
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

// statusCacheKey 与 statusCacheTTL 是数据状态接口的缓存参数。
const (
	statusCacheKey = "api:dataadmin:status"
	statusCacheTTL = 60 * time.Second
)

func (s *Service) status(ctx context.Context) (map[string]any, error) {
	poolDates, err := s.store.PoolDates(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	klineDates, err := s.store.KlineDatesRecent(ctx, 30)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	klineCount, klineCodes, _, err := s.store.KlineStatsFast(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{
		"pool_dates":  poolDates,
		"kline_dates": klineDates,
		"kline_count": klineCount,
		"kline_codes": klineCodes,
		"db_size":     s.store.DatabaseSize(),
	}, nil
}

// Pool 返回指定类型的池数据。start 为空时取最新交易日。
func (s *Service) Pool(ctx context.Context, kind, start, end string) (map[string]any, error) {
	var poolKind store.PoolKind
	switch kind {
	case "", "limit_up":
		kind = "limit_up"
		poolKind = store.PoolLimitUp
	case "break":
		poolKind = store.PoolBreak
	case "limit_down":
		poolKind = store.PoolLimitDown
	default:
		return nil, apperr.BadRequest("kind must be limit_up|break|limit_down")
	}
	if start == "" {
		dates, err := s.store.PoolDates(ctx)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		last := ""
		if len(dates) > 0 {
			last = dates[len(dates)-1]
		}
		start, end = last, last
	}
	if end == "" {
		end = start
	}
	rows, err := s.store.GetPool(ctx, poolKind, start, end)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	return map[string]any{"kind": kind, "rows": rows}, nil
}

// WithPoolFetcher 注入三池抓取器。
func (s *Service) WithPoolFetcher(f PoolFetcher) *Service {
	s.poolFetch = f
	return s
}

// Today 抓取当日池数据（工作日 15:20 之后）。
func (s *Service) Today(ctx context.Context) (map[string]any, error) {
	now := s.now().In(timeutil.CN)
	d := now.Format(timeutil.DateLayout)

	if now.Weekday() == time.Saturday || now.Weekday() == time.Sunday {
		return map[string]any{"date": d, "status": "weekend", "fetched": false}, nil
	}
	if now.Hour() < 15 || (now.Hour() == 15 && now.Minute() < 20) {
		return map[string]any{"date": d, "status": "market_open", "fetched": false}, nil
	}
	if exists, err := s.store.PoolExists(ctx, store.PoolLimitUp, d); err == nil && exists {
		if _, err := s.EnsureSnapshot(ctx, d); err != nil { // 尽力而为，失败不阻断
			slog.Default().Warn("补齐全市场快照失败", "date", d, "error", err)
		}
		return map[string]any{"date": d, "status": "cached", "fetched": false}, nil
	}
	if open, err := s.store.IsTradingDay(ctx, d); err == nil && open != nil && !*open {
		return map[string]any{"date": d, "status": "not_trading_day", "fetched": true}, nil
	}
	if s.poolFetch == nil {
		return map[string]any{"date": d, "status": "failed", "fetched": false, "error": "三池抓取器未配置"}, nil
	}
	res, err := s.poolFetch(ctx, d)
	if err != nil {
		slog.Default().Error("三池数据抓取失败", "date", d, "error", err)
		return map[string]any{"date": d, "status": "failed", "fetched": false, "error": "行情数据抓取失败，请稍后重试"}, nil
	}
	s.EnrichLimitUpReasons(ctx, d)                      // 财联社涨停原因（仅当天，尽力而为）
	if _, err := s.EnsureSnapshot(ctx, d); err != nil { // 尽力而为，失败不阻断
		slog.Default().Warn("补齐全市场快照失败", "date", d, "error", err)
	}

	out := map[string]any{"date": d, "status": "ok", "fetched": true}
	for k, v := range res {
		out[k] = v
	}
	return out, nil
}

// TradingDaysBetween 生成区间内的工作日（截止今天，含两端）。
func TradingDaysBetween(now time.Time, start, end string) ([]string, error) {
	st, err := timeutil.ParseDate(start)
	if err != nil {
		return nil, err
	}
	en, err := timeutil.ParseDate(end)
	if err != nil {
		return nil, err
	}
	today := now.In(timeutil.CN)
	cap := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, timeutil.CN)
	if en.After(cap) {
		en = cap
	}
	out := make([]string, 0, 32)
	for cur := st; !cur.After(en); cur = cur.AddDate(0, 0, 1) {
		if cur.Weekday() != time.Saturday && cur.Weekday() != time.Sunday {
			out = append(out, cur.Format(timeutil.DateLayout))
		}
	}
	return out, nil
}
