package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// adjustInsertChunk 是复权因子批量写入的单批行数（10 列 × 400 = 4000 占位符）。
const adjustInsertChunk = 400

// ReplaceAdjustEvents 原子替换单只股票的全部除权除息事件，并记录同步状态。
func (s *Store) ReplaceAdjustEvents(ctx context.Context, code string, events []klineadjust.Event,
	source, syncedAt string) (int, error) {
	if stockcode.IsExcludedCode(code) {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)
	if _, err := tx.ExecContext(ctx, `DELETE FROM adjust_factor WHERE code = ?`, code); err != nil {
		return 0, err
	}
	rows, err := adjustEventRows(code, events, source, syncedAt)
	if err != nil {
		return 0, err
	}
	if err := insertAdjustRows(ctx, tx, rows); err != nil {
		return 0, err
	}
	if err := upsertAdjustSync(ctx, s, tx, code, source, syncedAt, len(events)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(events), nil
}

// ReplaceAllAdjustEvents 原子替换全市场复权事件，并写入 code='*' 的全量同步状态。
// 调用方应先确认 events 非空，避免异常空响应清空已有因子。
func (s *Store) ReplaceAllAdjustEvents(ctx context.Context, events []klineadjust.Event,
	source, syncedAt string) (int, error) {
	cleanEvents := make([]klineadjust.Event, 0, len(events))
	for _, ev := range events {
		if !stockcode.IsExcludedCode(ev.Code) {
			cleanEvents = append(cleanEvents, ev)
		}
	}
	events = cleanEvents
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)
	if _, err := tx.ExecContext(ctx, `DELETE FROM adjust_factor`); err != nil {
		return 0, err
	}
	rows, err := adjustEventRows("", events, source, syncedAt)
	if err != nil {
		return 0, err
	}
	if err := insertAdjustRows(ctx, tx, rows); err != nil {
		return 0, err
	}
	if err := upsertAdjustSync(ctx, s, tx, "*", source, syncedAt, len(events)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(events), nil
}

// AdjustEvents 读取单只股票的全部除权除息事件（按日期升序）。
func (s *Store) AdjustEvents(ctx context.Context, code string) ([]klineadjust.Event, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT date, fenhong, peigujia, songzhuangu, peigu
		 FROM adjust_factor WHERE code = ? ORDER BY date`, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]klineadjust.Event, 0, 8)
	for rows.Next() {
		var e klineadjust.Event
		if err := rows.Scan(&e.Date, &e.Fenhong, &e.Peigujia, &e.Songzhuangu, &e.Peigu); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AdjustEventsMany 批量读取多只股票的除权除息事件，返回 code -> 按日期升序的事件。
func (s *Store) AdjustEventsMany(ctx context.Context, codes []string) (map[string][]klineadjust.Event, error) {
	out := make(map[string][]klineadjust.Event, len(codes))
	if len(codes) == 0 {
		return out, nil
	}
	seen := make(map[string]bool, len(codes))
	unique := make([]string, 0, len(codes))
	for _, c := range codes {
		if c != "" && !stockcode.IsExcludedCode(c) && !seen[c] {
			seen[c] = true
			unique = append(unique, c)
		}
	}
	for start := 0; start < len(unique); start += klineBatchChunk {
		end := start + klineBatchChunk
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		ph := placeholders(len(chunk))
		args := make([]any, len(chunk))
		for i, c := range chunk {
			args[i] = c
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT code, date, fenhong, peigujia, songzhuangu, peigu
			 FROM adjust_factor WHERE code IN (`+ph+`) ORDER BY code, date`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var code string
			var e klineadjust.Event
			if err := rows.Scan(&code, &e.Date, &e.Fenhong, &e.Peigujia, &e.Songzhuangu, &e.Peigu); err != nil {
				rows.Close()
				return nil, err
			}
			out[code] = append(out[code], e)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// AdjustFactorSyncedAt 返回某只股票最近一次因子同步时间；
// 单只同步与全市场同步（code='*'）都会计入，用于避免重复抓取。
func (s *Store) AdjustFactorSyncedAt(ctx context.Context, code string) (time.Time, bool, error) {
	var raw sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT synced_at FROM adjust_factor_sync WHERE code IN (?, '*') ORDER BY synced_at DESC LIMIT 1`, code).Scan(&raw)
	if err == sql.ErrNoRows {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return time.Time{}, false, nil
	}
	t, err := time.Parse(time.RFC3339, raw.String)
	if err != nil {
		return time.Time{}, false, err
	}
	return t, true, nil
}

func adjustEventRows(code string, events []klineadjust.Event,
	source, updatedAt string) ([]map[string]any, error) {
	rows := make([]map[string]any, 0, len(events))
	for _, e := range events {
		c := klineadjust.CoeffOf(e)
		rowCode := strings.TrimSpace(code)
		if rowCode == "" {
			rowCode = strings.TrimSpace(e.Code)
		}
		if e.Date == "" || rowCode == "" {
			continue
		}
		rows = append(rows, map[string]any{
			"code": rowCode, "date": e.Date,
			"fenhong": e.Fenhong, "peigujia": e.Peigujia,
			"songzhuangu": e.Songzhuangu, "peigu": e.Peigu,
			"qfq_mul": c.Mul, "qfq_add": c.Add,
			"source": source, "updated_at": updatedAt,
		})
	}
	return rows, nil
}

func insertAdjustRows(ctx context.Context, tx *sql.Tx, rows []map[string]any) error {
	if len(rows) == 0 {
		return nil
	}
	const cols = "code, date, fenhong, peigujia, songzhuangu, peigu, qfq_mul, qfq_add, source, updated_at"
	ph := "(" + strings.TrimSuffix(strings.Repeat("?,", 10), ",") + ")"
	for start := 0; start < len(rows); start += adjustInsertChunk {
		end := start + adjustInsertChunk
		if end > len(rows) {
			end = len(rows)
		}
		batch := rows[start:end]
		values := make([]string, 0, len(batch))
		args := make([]any, 0, len(batch)*10)
		for _, r := range batch {
			values = append(values, ph)
			args = append(args,
				r["code"], r["date"], r["fenhong"], r["peigujia"],
				r["songzhuangu"], r["peigu"], r["qfq_mul"], r["qfq_add"],
				r["source"], r["updated_at"])
		}
		query := `INSERT INTO adjust_factor (` + cols + `) VALUES ` + strings.Join(values, ",")
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return nil
}

func upsertAdjustSync(ctx context.Context, s *Store, tx *sql.Tx, code, source, syncedAt string, count int) error {
	suffix := s.Dialect().UpsertSuffix([]string{"code"}, []string{"source", "synced_at", "event_count"})
	_, err := tx.ExecContext(ctx,
		`INSERT INTO adjust_factor_sync (code, source, synced_at, event_count) VALUES (?, ?, ?, ?) `+suffix,
		code, source, syncedAt, count)
	return err
}
