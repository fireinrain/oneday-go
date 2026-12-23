package database

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	mysql "github.com/go-sql-driver/mysql"
)

// Target 是解析后的数据库连接目标。
type Target struct {
	Dialect Dialect
	Driver  string // sqlite | postgres | mysql
	DSN     string
}

// ParseURL 把原项目的 DATABASE_URL 解析为驱动与 DSN。
//
// 支持：
//   - sqlite:///rel.db、sqlite:////abs.db、sqlite:path、普通路径
//   - postgresql://user:pass@host:port/db 与 postgresql+psycopg2://…
//   - mysql://user:pass@host:port/db 与 mysql+pymysql://…
func ParseURL(raw string) (Target, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Target{}, fmt.Errorf("数据库连接串为空")
	}

	if !strings.Contains(raw, "://") {
		return Target{Dialect: SQLiteDialect(), Driver: "sqlite", DSN: raw}, nil
	}

	scheme := raw[:strings.Index(raw, "://")]
	base := strings.ToLower(strings.SplitN(scheme, "+", 2)[0])
	switch base {
	case "sqlite":
		// sqlite:///rel.db  → 相对路径；sqlite:////abs.db → 绝对路径。
		p := raw[len("sqlite://"):]
		if strings.HasPrefix(p, "//") {
			p = p[1:]
		} else {
			p = strings.TrimPrefix(p, "/")
		}
		if p == ":memory:" {
			return Target{Dialect: SQLiteDialect(), Driver: "sqlite", DSN: p}, nil
		}
		return Target{Dialect: SQLiteDialect(), Driver: "sqlite", DSN: p}, nil

	case "postgres", "postgresql":
		u, err := url.Parse(raw)
		if err != nil {
			return Target{}, fmt.Errorf("解析 PostgreSQL 连接串: %w", err)
		}
		u.Scheme = "postgres"
		return Target{Dialect: PostgresDialect(), Driver: "postgres", DSN: u.String()}, nil

	case "mysql":
		u, err := url.Parse(raw)
		if err != nil {
			return Target{}, fmt.Errorf("解析 MySQL 连接串: %w", err)
		}
		user := ""
		pass := ""
		if u.User != nil {
			user = u.User.Username()
			pass, _ = u.User.Password()
		}
		q := u.Query()
		if q.Get("parseTime") == "" {
			q.Set("parseTime", "true")
		}
		if q.Get("charset") == "" {
			q.Set("charset", "utf8mb4")
		}
		dsn := fmt.Sprintf("%s:%s@tcp(%s)%s?%s", user, pass, u.Host, u.Path, q.Encode())
		return Target{Dialect: MySQLDialect(), Driver: "mysql", DSN: dsn}, nil

	default:
		return Target{}, fmt.Errorf("未知数据库方言 %q", base)
	}
}

var (
	registerPG    sync.Once
	registerMySQL sync.Once
)

// OpenTarget 按连接串打开数据库并返回对应方言。
// 当前已实现 SQLite 与 PostgreSQL 运行时；MySQL 运行时在后续阶段启用。
func OpenTarget(ctx context.Context, raw string, maxOpen, maxIdle int, lifetime time.Duration) (*sql.DB, Dialect, error) {
	target, err := ParseURL(raw)
	if err != nil {
		return nil, nil, err
	}
	switch target.Driver {
	case "sqlite":
		db, err := Open(target.DSN)
		return db, target.Dialect, err
	case "postgres":
		registerPG.Do(func() {
			sql.Register("pgx-rebind", rewriteDriver{inner: pgxDefaultDriver(), fn: rebindDollar})
		})
		db, err := sql.Open("pgx-rebind", target.DSN)
		if err != nil {
			return nil, nil, err
		}
		if maxOpen > 0 {
			db.SetMaxOpenConns(maxOpen)
		}
		if maxIdle > 0 {
			db.SetMaxIdleConns(maxIdle)
		}
		if lifetime > 0 {
			db.SetConnMaxLifetime(lifetime)
		}
		if err := db.PingContext(ctx); err != nil {
			_ = db.Close()
			return nil, nil, fmt.Errorf("连接 PostgreSQL: %w", err)
		}
		return db, target.Dialect, nil
	case "mysql":
		registerMySQL.Do(func() {
			sql.Register("mysql-rewrite", rewriteDriver{inner: &mysql.MySQLDriver{}, fn: mysqlRewrite})
		})
		db, err := sql.Open("mysql-rewrite", target.DSN)
		if err != nil {
			return nil, nil, err
		}
		if maxOpen > 0 {
			db.SetMaxOpenConns(maxOpen)
		}
		if maxIdle > 0 {
			db.SetMaxIdleConns(maxIdle)
		}
		if lifetime > 0 {
			db.SetConnMaxLifetime(lifetime)
		}
		if err := db.PingContext(ctx); err != nil {
			_ = db.Close()
			return nil, nil, fmt.Errorf("连接 MySQL: %w", err)
		}
		return db, target.Dialect, nil
	default:
		return nil, nil, fmt.Errorf("未知数据库驱动 %q", target.Driver)
	}
}
