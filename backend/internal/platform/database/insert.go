package database

import (
	"context"
	"database/sql"
)

// SQLExecutor 是 *sql.DB 与 *sql.Tx 的公共子集。
type SQLExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// InsertReturningID 执行插入并返回自增主键。
// PostgreSQL 用 RETURNING id；SQLite / MySQL 用 LastInsertId。
func InsertReturningID(ctx context.Context, ex SQLExecutor, d Dialect, query string, args ...any) (int64, error) {
	if d != nil && d.SupportsReturning() {
		var id int64
		if err := ex.QueryRowContext(ctx, query+" RETURNING id", args...).Scan(&id); err != nil {
			return 0, err
		}
		return id, nil
	}
	res, err := ex.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
