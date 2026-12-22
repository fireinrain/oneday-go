// Package store 提供跨模块共享的数据访问能力。
//
// 它是原 Python 项目 app/data/store.py 的 Go 对应物：按业务域拆成多个文件，
// 只承载查询与写入，不含 HTTP 或业务流程。模块自己的 Repository
// 在需要时独立定义，不强制使用本包。
package store

import (
	"database/sql"
	"time"
)

// Store 持有数据库连接。
type Store struct {
	db     *sql.DB
	now    func() time.Time
	dbPath string
}

// New 创建 Store。
func New(db *sql.DB) *Store {
	return &Store{db: db, now: time.Now}
}
