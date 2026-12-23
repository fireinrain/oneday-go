// Package store 提供跨模块共享的数据访问能力。
//
// 它是原 Python 项目 app/data/store.py 的 Go 对应物：按业务域拆成多个文件，
// 只承载查询与写入，不含 HTTP 或业务流程。模块自己的 Repository
// 在需要时独立定义，不强制使用本包。
package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
)

// Store 持有数据库连接。
type Store struct {
	db      *sql.DB
	now     func() time.Time
	dbPath  string
	dialect database.Dialect
}

// New 创建 Store（默认 SQLite 方言）。

// SetDialect 设置 SQL 方言（由启动装配层注入）。
func (s *Store) SetDialect(d database.Dialect) {
	if d != nil {
		s.dialect = d
	}
}

// Dialect 返回当前方言。
func (s *Store) Dialect() database.Dialect {
	if s.dialect == nil {
		return database.SQLiteDialect()
	}
	return s.dialect
}

// insertID 执行插入并返回主键（PostgreSQL 用 RETURNING id，其它用 LastInsertId）。
func (s *Store) insertID(ctx context.Context, ex database.SQLExecutor, query string, args ...any) (int64, error) {
	return database.InsertReturningID(ctx, ex, s.Dialect(), query, args...)
}

// New 创建 Store。
func New(db *sql.DB) *Store {
	return &Store{db: db, now: time.Now, dialect: database.SQLiteDialect()}
}
