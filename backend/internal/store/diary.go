package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// diaryColumns 是可写入 diary 表的列白名单（禁止拼接外部输入）。
var diaryColumns = map[string]bool{
	"date": true, "mood": true, "rating": true, "market_note": true,
	"trade_note": true, "reflect": true, "plan": true, "tags": true,
	"zt_count": true, "dt_count": true, "seal_rate": true,
	"total_amount": true, "profit_pct": true, "created_at": true, "updated_at": true,
}

// SaveDiary 按 date 唯一键插入或更新日记，返回行 id。
// 只写入白名单列；已有记录时更新其余字段并刷新 updated_at。
func (s *Store) SaveDiary(ctx context.Context, row map[string]any) (int64, error) {
	date, _ := row["date"].(string)
	if date == "" {
		return 0, fmt.Errorf("日记缺少 date")
	}
	now := s.now().In(timeutil.CN).Format("2006-01-02T15:04:05")

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM diary WHERE date = ?`, date).Scan(&existingID)
	switch {
	case err == nil:
		sets := make([]string, 0, len(row))
		args := make([]any, 0, len(row)+1)
		for k, v := range row {
			if k == "date" || !diaryColumns[k] {
				continue
			}
			sets = append(sets, k+" = ?")
			args = append(args, v)
		}
		sets = append(sets, "updated_at = ?")
		args = append(args, now, existingID)
		if _, err := tx.ExecContext(ctx,
			`UPDATE diary SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
			return 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		return existingID, nil
	case isNotFound(err):
		// 继续插入
	default:
		return 0, err
	}

	cols := make([]string, 0, len(row)+2)
	placeholders := make([]string, 0, len(row)+2)
	args := make([]any, 0, len(row)+2)
	for k, v := range row {
		if !diaryColumns[k] {
			continue
		}
		cols = append(cols, k)
		placeholders = append(placeholders, "?")
		args = append(args, v)
	}
	cols = append(cols, "created_at", "updated_at")
	placeholders = append(placeholders, "?", "?")
	args = append(args, now, now)

	id, err := s.insertID(ctx, tx,
		`INSERT INTO diary(`+strings.Join(cols, ", ")+`) VALUES(`+strings.Join(placeholders, ", ")+`)`, args...)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// GetDiary 返回某日日记；不存在返回 nil。
func (s *Store) GetDiary(ctx context.Context, date string) (map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM diary WHERE date = ?`, date)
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

// DiaryFilter 是列表筛选条件。
type DiaryFilter struct {
	Start string
	End   string
	Mood  string
	Tag   string
}

func (f DiaryFilter) where(d database.Dialect) (string, []any) {
	clauses := make([]string, 0, 4)
	args := make([]any, 0, 4)
	if f.Start != "" {
		clauses = append(clauses, "date >= ?")
		args = append(args, f.Start)
	}
	if f.End != "" {
		clauses = append(clauses, "date <= ?")
		args = append(args, f.End)
	}
	if f.Mood != "" {
		clauses = append(clauses, "mood = ?")
		args = append(args, f.Mood)
	}
	if f.Tag != "" {
		clauses = append(clauses, d.ILike("tags", "?"))
		args = append(args, "%"+f.Tag+"%")
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// ListDiaries 返回按日期倒序的分页列表。
func (s *Store) ListDiaries(ctx context.Context, f DiaryFilter, limit, offset int) ([]map[string]any, error) {
	where, args := f.where(s.Dialect())
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM diary`+where+` ORDER BY date DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// CountDiaries 返回满足条件的总数。
func (s *Store) CountDiaries(ctx context.Context, f DiaryFilter) (int, error) {
	where, args := f.where(s.Dialect())
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM diary`+where, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// DeleteDiary 删除某日日记；返回是否删除了行。
func (s *Store) DeleteDiary(ctx context.Context, date string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM diary WHERE date = ?`, date)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ClearDiaries 清空日记并返回删除数量。
func (s *Store) ClearDiaries(ctx context.Context) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM diary`).Scan(&n); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM diary`); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// ProfitSeries 返回有盈利记录的日记（日期升序）。
func (s *Store) ProfitSeries(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT date, profit_pct FROM diary WHERE profit_pct IS NOT NULL ORDER BY date ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// ExportAllDiaries 返回全部日记（日期倒序）。
func (s *Store) ExportAllDiaries(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM diary ORDER BY date DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// ImportDiaries 逐条按 date upsert，返回成功条数。
func (s *Store) ImportDiaries(ctx context.Context, rows []map[string]any) (int, error) {
	n := 0
	for _, r := range rows {
		if _, ok := r["date"]; !ok {
			continue
		}
		id, err := s.SaveDiary(ctx, r)
		if err != nil {
			return n, err
		}
		if id > 0 {
			n++
		}
	}
	return n, nil
}
