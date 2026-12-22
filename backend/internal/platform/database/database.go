// Package database 管理数据库连接。
//
// 当前只实现 SQLite（纯 Go 驱动 modernc.org/sqlite，不依赖 cgo），
// 与迁移前 Python 项目的默认数据库保持一致。连接以 *sql.DB 暴露，
// 上层 Repository 只依赖标准库 database/sql，便于后续切换方言。
package database

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	// 使用纯 Go 的 SQLite 驱动。注意：首选数据源 injoyai/tdx 内部也链接了
	// glebarez/go-sqlite（注册驱动名 "sqlite"），复用同一驱动可避免
	// "sql: Register called twice for driver sqlite" 的启动 panic。
	_ "github.com/glebarez/go-sqlite"
)

// Open 打开 SQLite 数据库并完成基础检查。
func Open(path string) (*sql.DB, error) {
	dsn := dsnFor(path)
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("创建数据库目录: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库: %w", err)
	}

	// SQLite 是单写者模型：连接数过多只会增加锁竞争与页缓存内存。
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(0)
	if path == ":memory:" {
		// 内存库每个连接各自独立，必须固定单连接，否则迁移与查询会看到不同数据库。
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("连接数据库 %s: %w", path, err)
	}
	return db, nil
}

func dsnFor(path string) string {
	if path == ":memory:" {
		return ":memory:"
	}
	// modernc.org/sqlite 通过 _pragma 参数在每条连接上设置 PRAGMA。
	// 与原 Python 项目保持一致：WAL、synchronous=NORMAL、busy_timeout=30s。
	// 刻意不开启 foreign_keys：原系统未启用，改语义会导致共库时行为不一致。
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(30000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	return "file:" + path + "?" + q.Encode()
}
