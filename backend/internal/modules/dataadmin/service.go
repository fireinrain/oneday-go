// Package dataadmin 迁移「数据管理」的基础只读端点。
//
// 已迁移：数据库状态、池数据查询。
// 未迁移：手工抓取、日线回补、备份下载（依赖外部数据源与文件任务）。
package dataadmin

import (
	"context"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
)

// Service 是数据管理业务逻辑。
type Service struct {
	store     *store.Store
	now       func() time.Time
	poolFetch PoolFetcher
}

// NewService 创建服务。
func NewService(st *store.Store) *Service { return &Service{store: st, now: time.Now} }

// Status 返回数据库状态。
func (s *Service) Status(ctx context.Context) (map[string]any, error) {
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
		msg := err.Error()
		if len(msg) > 120 {
			msg = msg[:120]
		}
		return map[string]any{"date": d, "status": "failed", "fetched": false, "error": msg}, nil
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
