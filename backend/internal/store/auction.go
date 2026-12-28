package store

import (
	"context"
	"strings"
)

// CallAuctionDates 返回有竞价快照的日期（升序）。
func (s *Store) CallAuctionDates(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT DISTINCT date FROM call_auction_snapshot WHERE `+notExcludedSQL("code")+` ORDER BY date`)
}

// CallAuctionRows 返回某日快照明细（按代码）。
func (s *Store) CallAuctionRows(ctx context.Context, date string) ([]map[string]any, error) {
	return s.queryMaps(ctx,
		`SELECT * FROM call_auction_snapshot WHERE date = ? AND `+notExcludedSQL("code")+` ORDER BY code`, date)
}

// CallAuctionRowsForDates 返回多日快照（按日期、代码）。
func (s *Store) CallAuctionRowsForDates(ctx context.Context, dates []string) ([]map[string]any, error) {
	if len(dates) == 0 {
		return nil, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(dates)), ",")
	args := make([]any, 0, len(dates))
	for _, d := range dates {
		args = append(args, d)
	}
	return s.queryMaps(ctx,
		`SELECT * FROM call_auction_snapshot WHERE date IN (`+ph+`) AND `+notExcludedSQL("code")+` ORDER BY date, code`, args...)
}

// CallAuctionDailyStatDates 返回已有按日汇总的日期。
func (s *Store) CallAuctionDailyStatDates(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx, `SELECT DISTINCT d.date FROM call_auction_daily_stat d
		WHERE EXISTS (SELECT 1 FROM call_auction_snapshot s WHERE s.date = d.date AND `+notExcludedSQL("s.code")+`)
		ORDER BY d.date`)
}

// CallAuctionDailyStats 返回最近 limit 天按日汇总（时间正序）。
func (s *Store) CallAuctionDailyStats(ctx context.Context, limit int) ([]map[string]any, error) {
	rows, err := s.queryMaps(ctx,
		`SELECT d.* FROM call_auction_daily_stat d
		 WHERE EXISTS (SELECT 1 FROM call_auction_snapshot s WHERE s.date = d.date AND `+notExcludedSQL("s.code")+`)
		 ORDER BY d.date DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, nil
}

// RebuildCallAuctionDailyStats 用明细重算指定日期的按日汇总，返回写入天数。
func (s *Store) RebuildCallAuctionDailyStats(ctx context.Context, dates []string) (int, error) {
	if len(dates) == 0 {
		return 0, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(dates)), ",")
	args := make([]any, 0, len(dates))
	for _, d := range dates {
		args = append(args, d)
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO call_auction_daily_stat(date, count, avg_gap, gap_up, gap_down, total_amount, total_vol)
		SELECT date, COUNT(*), ROUND(CAST(AVG(gap_pct) AS DECIMAL(20,4)), 2),
		       SUM(CASE WHEN gap_pct > 0 THEN 1 ELSE 0 END),
		       SUM(CASE WHEN gap_pct < 0 THEN 1 ELSE 0 END),
		       SUM(amount), SUM(vol)
		FROM call_auction_snapshot WHERE date IN (`+ph+`) AND `+notExcludedSQL("code")+` GROUP BY date
		ON CONFLICT(date) DO UPDATE SET
		  count = excluded.count, avg_gap = excluded.avg_gap,
		  gap_up = excluded.gap_up, gap_down = excluded.gap_down,
		  total_amount = excluded.total_amount, total_vol = excluded.total_vol`, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// UpsertCallAuctionSnapshot 按 (date,code) 幂等写入竞价快照，返回行数。
func (s *Store) UpsertCallAuctionSnapshot(ctx context.Context, rows []map[string]any) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	rows = filterExcludedStockRows(rows, "code")
	if len(rows) == 0 {
		return 0, nil
	}
	allowed := map[string]bool{
		"date": true, "code": true, "name": true, "price": true, "pre_close": true,
		"gap_pct": true, "vol": true, "amount": true, "float_mv": true,
		"free_float_mv": true, "turnover": true, "volume_ratio": true, "captured_at": true,
	}
	if err := s.upsertGrouped(ctx, "call_auction_snapshot",
		[]string{"date", "code"}, allowed, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}
