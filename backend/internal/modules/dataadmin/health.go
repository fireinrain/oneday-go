package dataadmin

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// maxLagDays 是允许的交易日滞后。
const maxLagDays = 3

// Health 汇总数据新鲜度与覆盖度。
func (s *Service) Health(ctx context.Context) (map[string]any, error) {
	latest := make(map[string]any, len(storeTables()))
	for _, table := range storeTables() {
		v, err := s.store.MaxDateForTable(ctx, table)
		if err != nil || v == nil {
			latest[table] = nil
		} else {
			latest[table] = *v
		}
	}

	today := s.now().In(timeutil.CN).Format(timeutil.DateLayout)
	tablesOut := make([]map[string]any, 0, len(storeTables()))
	stale := make([]string, 0)
	for _, table := range storeTables() {
		l := latest[table]
		lag := s.lagTradingDays(ctx, asStr(l), today)
		isStale := false
		if lag == nil {
			isStale = l != nil
		} else if lag.(int) > maxLagDays {
			isStale = true
		}
		if isStale {
			stale = append(stale, table)
		}
		tablesOut = append(tablesOut, map[string]any{
			"table": table, "latest": l, "lag_trading_days": lag, "stale": isStale,
		})
	}

	ref := today
	if open, err := s.store.IsTradingDay(ctx, ref); err != nil || open == nil || !*open {
		prev, perr := s.store.PrevTradingDay(ctx, ref)
		if perr != nil {
			slog.Default().Warn("健康检查: 读取上一交易日失败", "date", ref, "error", perr)
		} else if prev != "" {
			ref = prev
		}
	}

	klineDates, klineCodes, maxDate, err := s.store.KlineStatsFast(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	yearRows, err := s.store.KlineYearStatRows(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	byYear := make([]map[string]any, 0, len(yearRows))
	covered := make(map[string]bool, len(yearRows))
	for _, r := range yearRows {
		y := dbval.String(r, "year")
		covered[y] = true
		byYear = append(byYear, map[string]any{
			"year": y, "dates": dbval.Int(r, "dates"), "codes": dbval.Int(r, "codes"),
		})
	}
	gaps := make([]string, 0)
	currentYear := 0
	if len(today) >= 4 {
		currentYear, _ = strconv.Atoi(today[:4])
	}
	for y := 2015; y <= currentYear; y++ {
		ys := strconv.Itoa(y)
		if !covered[ys] {
			gaps = append(gaps, ys)
		}
	}

	stockRows, err := s.store.StockListBasic(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	board688, nonShSz := 0, 0
	for _, r := range stockRows {
		if strings.HasPrefix(dbval.String(r, "code"), "688") {
			board688++
		}
		if mk := dbval.String(r, "market"); mk != "sh" && mk != "sz" {
			nonShSz++
		}
	}

	pending, err := s.store.PendingPickPerfReasonCounts(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	costGap, err := s.store.PickPerfCostGap(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	pickPerf := make(map[string]any, len(pending)+len(costGap))
	for k, v := range pending {
		pickPerf[k] = v
	}
	for k, v := range costGap {
		pickPerf[k] = v
	}

	hasToday, isToday := false, false
	if open, err := s.store.IsTradingDay(ctx, today); err == nil && open != nil {
		hasToday = true
		isToday = *open
	}
	var poolLatest any
	if poolDates, err := s.store.PoolDates(ctx); err == nil && len(poolDates) > 0 {
		poolLatest = poolDates[len(poolDates)-1]
	}

	var klineLatest any
	if maxDate != "" {
		klineLatest = maxDate
	}

	return map[string]any{
		"checked_at":      s.now().In(timeutil.CN).Format("2006-01-02T15:04:05-07:00"),
		"ref_trading_day": ref,
		"tables":          tablesOut,
		"stale_tables":    stale,
		"kline": map[string]any{
			"dates": klineDates, "codes": klineCodes, "latest": klineLatest,
			"lag_trading_days": s.lagTradingDays(ctx, maxDate, today),
			"by_year":          byYear, "empty_years": gaps,
		},
		"calendar": map[string]any{
			"has_today": hasToday, "is_today_trading": isToday, "pool_latest": poolLatest,
		},
		"stock_list": map[string]any{
			"total": len(stockRows), "688": board688, "non_sh_sz": nonShSz,
		},
		"pick_perf": pickPerf,
	}, nil
}

// lagTradingDays 返回 latest 相对 ref 落后的交易日数；算不出返回 nil。
func (s *Service) lagTradingDays(ctx context.Context, latest, ref string) any {
	if latest == "" {
		return nil
	}
	if latest >= ref {
		return 0
	}
	days, err := s.store.TradingDaysBetween(ctx, latest, ref)
	if err != nil {
		return nil
	}
	n := len(days)
	if open, err := s.store.IsTradingDay(ctx, ref); err == nil && open != nil && *open {
		n++
	}
	return n
}

func asStr(v any) string {
	if sv, ok := v.(string); ok {
		return sv
	}
	return ""
}

func storeTables() []string {
	return store.HealthDateTables
}
