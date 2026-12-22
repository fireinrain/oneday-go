package store

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// SaveBacktestRun 写入一次回测记录，返回 id。
func (s *Store) SaveBacktestRun(ctx context.Context, strategy, from, to string,
	params, metrics map[string]any) (int64, error) {

	paramsJSON, err := marshalNoEscape(params)
	if err != nil {
		return 0, err
	}
	metricsJSON, err := marshalNoEscape(metrics)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO backtest_runs(strategy, date_from, date_to, params_json, metrics_json, created_at)
		 VALUES(?, ?, ?, ?, ?, ?)`,
		strategy, from, to, paramsJSON, metricsJSON,
		s.now().In(timeutil.CN).Format("2006-01-02T15:04:05"))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// RecentBacktestRuns 返回最近的回测记录（id 倒序）。
func (s *Store) RecentBacktestRuns(ctx context.Context, limit int) ([]map[string]any, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM backtest_runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

func marshalNoEscape(v any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return string(bytes.TrimRight(b.Bytes(), "\n")), nil
}
