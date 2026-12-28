package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// HealthDateTables 是健康检查关注的表（均有 date 列）。
var HealthDateTables = []string{
	"daily_kline", "limit_up_pool", "break_pool", "limit_down_pool",
	"market_snapshot", "market_amount", "sector_fund_flow", "yesterday_zt_perf",
}

var healthDateTableSet = func() map[string]bool {
	m := make(map[string]bool, len(HealthDateTables))
	for _, t := range HealthDateTables {
		m[t] = true
	}
	return m
}()

// MaxDateForTable 返回某表的最大 date；表必须在白名单内。
func (s *Store) MaxDateForTable(ctx context.Context, table string) (*string, error) {
	if !healthDateTableSet[table] {
		return nil, fmt.Errorf("非法表 %q", table)
	}
	var v sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(date) FROM `+table).Scan(&v); err != nil {
		return nil, err
	}
	if !v.Valid {
		return nil, nil
	}
	return &v.String, nil
}

// StockListBasic 返回股票池的代码与市场。
func (s *Store) StockListBasic(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, market FROM stock_list WHERE `+notExcludedSQL("code"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	// 双重保险：历史 stock_list.market 可能标记为 bj。
	out := make([]map[string]any, 0, len(list))
	for _, r := range list {
		if stockcode.IsBeijingMarket(dbval.AsString(r["market"])) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// PickPerfCostGap 返回净收益列的回填缺口统计。
func (s *Store) PickPerfCostGap(ctx context.Context) (map[string]int, error) {
	var total, bad, done, noFlag sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		 SUM(CASE WHEN status='done' AND COALESCE(untradable,0)=0 AND n_oo IS NULL THEN 1 ELSE 0 END),
		 SUM(CASE WHEN status='done' THEN 1 ELSE 0 END),
		 SUM(CASE WHEN untradable IS NULL THEN 1 ELSE 0 END)
		FROM strategy_pick_perf`).Scan(&total, &bad, &done, &noFlag)
	if err != nil {
		return nil, err
	}
	return map[string]int{
		"cost_backfill_pending":   int(bad.Int64),
		"cost_backfill_done":      int(done.Int64),
		"cost_backfill_total":     int(total.Int64),
		"untradable_flag_missing": int(noFlag.Int64),
	}, nil
}
