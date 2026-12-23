// Package bootstrap 负责组装应用依赖并管理生命周期。
//
// 依赖方向：bootstrap → transport/http → modules → platform/shared。
// 不在包级变量保存可变状态，便于测试与并行运行。
package bootstrap

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/config"
	"github.com/fireinrain/fight-for-stock/backend/internal/jobs"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/auth"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/logger"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/tdx"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/tasks"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	httptransport "github.com/fireinrain/fight-for-stock/backend/internal/transport/http"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

// App 是组装完成的应用。
type App struct {
	Config *config.Config
	Log    *slog.Logger
	DB     *sql.DB
	Market *tdx.Provider
	Cache  *cache.Cache
	Tasks  *tasks.Manager
	Jobs   *jobs.CronScheduler
	Server *httptransport.Server
}

// New 加载配置并组装全部依赖。
func New(ctx context.Context) (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}

	log := logger.NewFromEnv()

	// 数据库：默认 SQLite；配置 PostgreSQL 时切换驱动与迁移集。
	rawDBURL := strings.TrimSpace(cfg.Database.URL)
	var (
		db           *sql.DB
		dialect      database.Dialect
		migrationsFS fs.FS
		dbPath       string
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
		return nil, err
	}

	authRepo := auth.NewSQLRepository(db)
	authRepo.SetDialect(dialect)
	authSvc := auth.NewService(authRepo, auth.Config{
		AdminEmail:    cfg.Admin.Email,
		AdminPassword: cfg.Admin.Password,
	})
	if err := authSvc.Init(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}

	// 首选通达信数据源；地址可由 TDX_ADDR 指定，为空时自动选择。
	market := tdx.New(os.Getenv("TDX_ADDR"))

	dataStore := store.New(db)
	if dbPath != "" {
		dataStore.SetDatabasePath(dbPath)
	}
	dataStore.SetDialect(dialect)

	taskManager := tasks.NewManager(2 * time.Hour)

	cacheClient := cache.New(cache.Config{
		Enabled:       cfg.Cache.Enabled,
		Addr:          cfg.Cache.Addr,
		DB:            cfg.Cache.DB,
		Password:      cfg.Cache.Password,
		DialTimeout:   time.Duration(cfg.Cache.DialTimeoutSec) * time.Second,
		ReadTimeout:   time.Duration(cfg.Cache.DialTimeoutSec) * time.Second,
		ProbeCooldown: time.Duration(cfg.Cache.ProbeCooldownSec) * time.Second,
	}, log)

	var scheduler *jobs.CronScheduler
	if cfg.Scheduler.Enabled {
		scheduler = jobs.NewCron(log, timeutil.CN)
	}

	router := httptransport.NewRouter(httptransport.RouterDeps{
		Config:      cfg,
		Log:         log,
		DB:          db,
		Auth:        authSvc,
		Cache:       cacheClient,
		Store:       dataStore,
		Tasks:       taskManager,
		Scheduler:   scheduler,
		IndexAmount: market,
		KlineRange:  market,
	})
	server := httptransport.NewServer(cfg.Server, router, log)

	if scheduler != nil {
		scheduler.Start()
		log.Info("后台调度已启动", "jobs", scheduler.Len())
	}
	dbLabel := dbPath
	if dbLabel == "" {
		dbLabel = dialect.Name()
	}
	log.Info("应用初始化完成", "addr", cfg.Server.Addr, "db", dbLabel, "dialect", dialect.Name())
	return &App{Config: cfg, Log: log, DB: db, Market: market, Cache: cacheClient,
		Tasks: taskManager, Jobs: scheduler, Server: server}, nil
}

// Close 按依赖逆序释放资源，可重复调用。
func (a *App) Close() error {
	var errs []error
	if a.Jobs != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := a.Jobs.Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("停止调度: %w", err))
		}
		cancel()
	}
	if a.Tasks != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_ = a.Tasks.Wait(ctx)
		cancel()
	}
	if a.Cache != nil {
		if err := a.Cache.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭缓存: %w", err))
		}
	}
	if a.Market != nil {
		if err := a.Market.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭行情数据源: %w", err))
		}
	}
	if a.DB != nil {
		if err := a.DB.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭数据库: %w", err))
		}
	}
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}
