package store

import "context"

// HotRankSnapshotTimes 返回全部热榜快照小时（倒序，最新在前）。
func (s *Store) HotRankSnapshotTimes(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT DISTINCT snap_ts FROM hot_rank_snapshot ORDER BY snap_ts DESC`)
}

// HotRankSnapshot 返回某小时的各平台快照（按 source, rank 排序）。
func (s *Store) HotRankSnapshot(ctx context.Context, ts string) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM hot_rank_snapshot WHERE snap_ts = ? ORDER BY source, rank`, ts)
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

// HotRankPrevTS 返回比 ts 更早的最近一个快照小时；没有则返回空串。
func (s *Store) HotRankPrevTS(ctx context.Context, ts string) (string, error) {
	var v *string
	if err := s.db.QueryRowContext(ctx,
		`SELECT MAX(snap_ts) FROM hot_rank_snapshot WHERE snap_ts < ?`, ts).Scan(&v); err != nil {
		return "", err
	}
	if v == nil {
		return "", nil
	}
	return *v, nil
}

// HotRankRange 返回区间内快照（source 为空表示全部平台），按 ts/source/rank 排序。
func (s *Store) HotRankRange(ctx context.Context, start, end, source string) ([]map[string]any, error) {
	query := `SELECT * FROM hot_rank_snapshot WHERE snap_ts BETWEEN ? AND ?`
	args := []any{start, end}
	if source != "" {
		query += ` AND source = ?`
		args = append(args, source)
	}
	query += ` ORDER BY snap_ts, source, rank`

	rows, err := s.db.QueryContext(ctx, query, args...)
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

// HotRankTrend 返回某票在区间内的热度轨迹（按 snap_ts 升序）。
func (s *Store) HotRankTrend(ctx context.Context, code, source, start, end string) ([]map[string]any, error) {
	if isExcludedCodeValue(code) {
		return []map[string]any{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM hot_rank_snapshot WHERE code = ? AND source = ?
		 AND snap_ts BETWEEN ? AND ? ORDER BY snap_ts`, code, source, start, end)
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

// HotRankRow 是待落库的热榜快照行。
type HotRankRow struct {
	SnapTS     string
	Source     string
	Code       string
	Rank       *int
	Name       string
	Rate       *string
	Price      *float64
	Pct        *float64
	RankChg    int
	HotRankChg *int
}

// SaveHotRankSnapshot 按主键 (snap_ts, source, code) 幂等写入，返回写入行数。
func (s *Store) SaveHotRankSnapshot(ctx context.Context, rows []HotRankRow) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)

	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO hot_rank_snapshot(snap_ts, source, code, rank, name, rate, price, pct, rank_chg, hot_rank_chg)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(snap_ts, source, code) DO UPDATE SET
		   rank = excluded.rank, name = excluded.name, rate = excluded.rate,
		   price = excluded.price, pct = excluded.pct,
		   rank_chg = excluded.rank_chg, hot_rank_chg = excluded.hot_rank_chg`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for _, r := range rows {
		if _, err := stmt.ExecContext(ctx,
			r.SnapTS, r.Source, r.Code, r.Rank, r.Name, r.Rate, r.Price, r.Pct, r.RankChg, r.HotRankChg); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// StockNameMap 返回 stock_list 的 code → name。
func (s *Store) StockNameMap(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, name FROM stock_list WHERE `+notExcludedSQL("code"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var (
			code string
			name *string
		)
		if err := rows.Scan(&code, &name); err != nil {
			return nil, err
		}
		if name != nil {
			out[code] = *name
		}
	}
	return out, rows.Err()
}
