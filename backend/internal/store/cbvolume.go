package store

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// CBVolumeExists 表示可转债放量池是否有数据。
func (s *Store) CBVolumeExists(ctx context.Context) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cb_volume_pool`).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// CBVolumeRows 返回区间内的放量记录（按 date, code）。
func (s *Store) CBVolumeRows(ctx context.Context, start, end string) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM cb_volume_pool WHERE date BETWEEN ? AND ? ORDER BY date, code`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	return filterCBExcludedRows(list), nil
}

func filterCBExcludedRows(rows []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		stock := dbval.AsString(r["stock_code"])
		if stockcode.IsExcludedCode(stock) || stockcode.IsBeijingMarket(dbval.AsString(r["stock_market"])) ||
			stockcode.ContainsBeijingText(dbval.AsString(r["stock_name"])) ||
			stockcode.ContainsBeijingText(dbval.AsString(r["name"])) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// CBVolumeDates 返回最近 limit 个有放量记录的日期（新 → 旧）。
func (s *Store) CBVolumeDates(ctx context.Context, limit int) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT DISTINCT date FROM cb_volume_pool ORDER BY date DESC LIMIT ?`, limit)
}

// SaveCBVolumePool 按 (date,code) 幂等写入放量池，返回行数。
func (s *Store) SaveCBVolumePool(ctx context.Context, rows []map[string]any) (int, error) {
	rows = filterCBExcludedRows(rows)
	if len(rows) == 0 {
		return 0, nil
	}
	allowed := map[string]bool{
		"date": true, "code": true, "name": true, "market": true,
		"stock_code": true, "stock_name": true, "stock_market": true,
		"price": true, "pct": true, "amount": true, "volume": true, "ratio": true,
	}
	if err := s.upsertGrouped(ctx, "cb_volume_pool", []string{"date", "code"}, allowed, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// PruneCBVolume 删除 cutoff 之前的放量记录，返回删除行数。
// cutoff 由调用方按业务时钟计算（YYYYMMDD）。
func (s *Store) PruneCBVolume(ctx context.Context, cutoff string) (int, error) {
	if cutoff == "" {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM cb_volume_pool WHERE date < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
