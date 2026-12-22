package store

import "context"

// GetYesterdayZTPerf 读取某表现日的昨涨停明细（按 code 排序）。
func (s *Store) GetYesterdayZTPerf(ctx context.Context, date string) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM yesterday_zt_perf WHERE date = ? ORDER BY code`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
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
		FROM yesterday_zt_perf GROUP BY date ORDER BY date DESC LIMIT ?`, days)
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
