package store

import "context"

// YesterdayZTPerfExists 表示某表现日是否已有昨涨停明细。
func (s *Store) YesterdayZTPerfExists(ctx context.Context, date string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM yesterday_zt_perf WHERE date = ?`, date).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// SaveYesterdayZTPerf 按 (date, code) upsert 昨涨停表现行。
func (s *Store) SaveYesterdayZTPerf(ctx context.Context, rows []map[string]any) (int, error) {
	rows = filterExcludedStockRows(rows, "code")
	if len(rows) == 0 {
		return 0, nil
	}
	allowed := map[string]bool{
		"date": true, "code": true, "name": true, "price": true, "zt_price": true,
		"change_pct": true, "amount": true, "turnover_rate": true, "amplitude": true,
		"open_ratio": true, "yesterday_cont": true, "sector": true,
		"zt_days": true, "zt_count": true,
	}
	if err := s.upsertGrouped(ctx, "yesterday_zt_perf", []string{"date", "code"}, allowed, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// GetYesterdayZTPerf 读取某表现日的昨涨停明细（按 code 排序）。
func (s *Store) GetYesterdayZTPerf(ctx context.Context, date string) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM yesterday_zt_perf WHERE date = ? ORDER BY code`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	return filterExcludedStockRows(out, "code"), nil
}

// YesterdayZTPerfStats 返回最近 days 天的昨涨停按日聚合（时间正序）。
//
// 每项：date, n, red_pct, promote_pct, gap_pct, avg_amp, avg_pct, big_loss。
func (s *Store) YesterdayZTPerfStats(ctx context.Context, days int) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT date, COUNT(*) AS n,
		 ROUND(AVG(CASE WHEN change_pct > 0 THEN 1.0 ELSE 0 END) * 100, 1) AS red_pct,
		 ROUND(AVG(CASE WHEN change_pct >= 9.8 THEN 1.0 ELSE 0 END) * 100, 1) AS promote_pct,
		 ROUND(AVG(CASE WHEN open_ratio > 0 THEN 1.0 ELSE 0 END) * 100, 1) AS gap_pct,
		 ROUND(AVG(amplitude), 2) AS avg_amp,
		 ROUND(AVG(change_pct), 2) AS avg_pct,
		 SUM(CASE WHEN change_pct <= -5 THEN 1 ELSE 0 END) AS big_loss
		FROM yesterday_zt_perf WHERE `+notExcludedSQL("code")+` GROUP BY date ORDER BY date DESC LIMIT ?`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
