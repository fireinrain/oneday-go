package store

import "context"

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
	return scanRows(rows)
}

// CBVolumeDates 返回最近 limit 个有放量记录的日期（新 → 旧）。
func (s *Store) CBVolumeDates(ctx context.Context, limit int) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT DISTINCT date FROM cb_volume_pool ORDER BY date DESC LIMIT ?`, limit)
}
