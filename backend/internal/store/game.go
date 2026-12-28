package store

import (
	"context"
	"strings"
)

var gameSessionColumns = map[string]bool{
	"mode": true, "style": true, "blind": true, "warm_start": true, "code": true,
	"name": true, "capital": true, "days": true, "day_index": true, "position": true,
	"cash": true, "cost_basis": true, "status": true, "start_date": true, "end_date": true,
	"final_assets": true, "final_ret_pct": true, "metrics_json": true,
	"created_at": true, "finished_at": true,
}

// CreateGameSession 新建训练会话。
func (s *Store) CreateGameSession(ctx context.Context, capital float64, days int) (int64, error) {
	return s.insertID(ctx, s.db,
		`INSERT INTO game_session(code, name, capital, days, day_index, position, cash, cost_basis, status, created_at)
		 VALUES('', '', ?, ?, 0, 0, ?, 0, 'active', ?)`,
		capital, days, capital, s.now().Format("2006-01-02T15:04:05"))
}

// UpdateGameSession 按白名单更新会话字段。
func (s *Store) UpdateGameSession(ctx context.Context, id int64, fields map[string]any) error {
	sets := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields)+1)
	for k, v := range fields {
		if gameSessionColumns[k] {
			sets = append(sets, k+" = ?")
			args = append(args, v)
		}
	}
	if len(sets) == 0 {
		return nil
	}
	args = append(args, id)
	_, err := s.db.ExecContext(ctx,
		`UPDATE game_session SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	return err
}

// GetGameSession 返回会话；不存在返回 nil。
func (s *Store) GetGameSession(ctx context.Context, id int64) (map[string]any, error) {
	return s.oneRow(ctx,
		`SELECT * FROM game_session WHERE id = ? AND (`+notExcludedSQL("code")+` OR code = '')`, id)
}

// ListGameSessions 按 id 倒序分页。
func (s *Store) ListGameSessions(ctx context.Context, limit, offset int) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM game_session WHERE `+notExcludedSQL("code")+` ORDER BY id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// CountGameSessions 返回会话总数。
func (s *Store) CountGameSessions(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM game_session WHERE `+notExcludedSQL("code")).Scan(&n)
	return n, err
}

var gameStepColumns = map[string]bool{
	"date": true, "close": true, "action": true, "position": true, "cash": true,
	"assets": true, "realized": true, "predict": true, "hit": true,
}

// AddGameStep 按 (session_id, day) 幂等写入步骤。
func (s *Store) AddGameStep(ctx context.Context, sid int64, day int, fields map[string]any) error {
	cols := []string{"session_id", "day"}
	ph := []string{"?", "?"}
	args := []any{sid, day}
	updates := make([]string, 0, len(fields))
	for k, v := range fields {
		if !gameStepColumns[k] {
			continue
		}
		cols = append(cols, k)
		ph = append(ph, "?")
		args = append(args, v)
		updates = append(updates, k+" = excluded."+k)
	}
	query := `INSERT INTO game_step(` + strings.Join(cols, ", ") + `) VALUES(` + strings.Join(ph, ", ") + `)`
	if len(updates) > 0 {
		query += ` ON CONFLICT(session_id, day) DO UPDATE SET ` + strings.Join(updates, ", ")
	}
	_, err := s.db.ExecContext(ctx, query, args...)
	return err
}

// GameSteps 返回会话步骤（按 day）。
func (s *Store) GameSteps(ctx context.Context, sid int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM game_step WHERE session_id = ? ORDER BY day`, sid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// AddGameTrade 写入一笔成交。
func (s *Store) AddGameTrade(ctx context.Context, sid int64, fields map[string]any) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO game_trade(session_id, buy_date, sell_date, buy_price, sell_price, shares, pnl, pnl_pct)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		sid, fields["buy_date"], fields["sell_date"], fields["buy_price"], fields["sell_price"],
		fields["shares"], fields["pnl"], fields["pnl_pct"])
	return err
}

// GameTrades 返回会话成交（按 id）。
func (s *Store) GameTrades(ctx context.Context, sid int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM game_trade WHERE session_id = ? ORDER BY id`, sid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// SaveGameBars 按 (session_id, day) 幂等写入盲 K。
func (s *Store) SaveGameBars(ctx context.Context, sid int64, bars []map[string]any) error {
	if len(bars) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTx(tx)
	for _, b := range bars {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO game_bar(session_id, day, date, open, high, low, close, volume, amount)
			 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(session_id, day) DO UPDATE SET
			   date = excluded.date, open = excluded.open, high = excluded.high,
			   low = excluded.low, close = excluded.close,
			   volume = excluded.volume, amount = excluded.amount`,
			sid, b["day"], b["date"], b["open"], b["high"], b["low"], b["close"], b["volume"], b["amount"]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GameBars 返回会话盲 K（按 day）。
func (s *Store) GameBars(ctx context.Context, sid int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM game_bar WHERE session_id = ? ORDER BY day`, sid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// DeleteGameSession 删除会话及其步骤/成交/盲 K，返回删除的会话行数。
func (s *Store) DeleteGameSession(ctx context.Context, sid int64) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)
	for _, q := range []string{
		`DELETE FROM game_step WHERE session_id = ?`,
		`DELETE FROM game_trade WHERE session_id = ?`,
		`DELETE FROM game_bar WHERE session_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, sid); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM game_session WHERE id = ?`, sid)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), tx.Commit()
}

func (s *Store) oneRow(ctx context.Context, query string, args ...any) (map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}
