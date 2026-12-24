package bootstrap

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/config"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

// databaseHandle 是已打开并完成迁移的数据库。
type databaseHandle struct {
	DB         *sql.DB
	Dialect    database.Dialect
	SQLitePath string
}

// openDatabase 按配置打开数据库（默认 SQLite；配置 PostgreSQL / MySQL 时切换驱动与迁移集）
// 并执行迁移。
func openDatabase(ctx context.Context, cfg *config.Config) (*databaseHandle, error) {
	rawDBURL := strings.TrimSpace(cfg.Database.URL)
	var (
		db           *sql.DB
		dialect      database.Dialect
		migrationsFS fs.FS
		dbPath       string
		err          error
	)
	switch lower := strings.ToLower(rawDBURL); {
	case strings.HasPrefix(lower, "postgres"):
		db, dialect, err = database.OpenTarget(ctx, rawDBURL, 10, 5, 0)
		migrationsFS = migrations.Postgres
	case strings.HasPrefix(lower, "mysql"):
		db, dialect, err = database.OpenTarget(ctx, rawDBURL, 10, 5, 0)
		migrationsFS = migrations.MySQL
	default:
		dbPath, err = cfg.SQLitePath()
		if err != nil {
			return nil, err
		}
		db, err = database.Open(dbPath)
		dialect = database.SQLiteDialect()
		migrationsFS = migrations.FS
	}
	if err != nil {
		return nil, err
	}
	if err := database.MigrateDialect(ctx, db, migrationsFS, dialect); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("数据库迁移: %w", err)
	}
	return &databaseHandle{DB: db, Dialect: dialect, SQLitePath: dbPath}, nil
}
