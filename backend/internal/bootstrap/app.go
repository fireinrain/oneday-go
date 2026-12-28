// Package bootstrap 是应用唯一的 Composition Root：
// 负责创建数据库、缓存、任务池、行情源、业务 Service、HTTP 服务与调度任务，
// 并管理它们的生命周期。
//
// 依赖方向：bootstrap → transport/http → modules → platform/shared。
// 不在包级变量保存可变状态，便于测试与并行运行。
package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/config"
	"github.com/fireinrain/oneday-go/backend/internal/jobs"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/platform/logger"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/tdx"
	"github.com/fireinrain/oneday-go/backend/internal/platform/tasks"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	httptransport "github.com/fireinrain/oneday-go/backend/internal/transport/http"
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

	// logCloser 关闭日志文件句柄；为 nil 表示只写 stdout。
	logCloser io.Closer

	rootCtx    context.Context
	rootCancel context.CancelFunc
	// backgrounds 是模块自建的后台任务管理器（日线/备份/国家队），Shutdown 时取消并等待。
	backgrounds []backgroundStopper

	shutdownOnce sync.Once
	shutdownErr  error
}

// closeCloser 关闭可能为 nil 的 Closer，供启动失败时回收资源。
func closeCloser(c io.Closer) {
	if c != nil {
		_ = c.Close()
	}
}

// closeCloserErr 关闭可能为 nil 的 Closer，并把错误交给调用方汇总。
func closeCloserErr(c io.Closer) error {
	if c == nil {
		return nil
	}
	return c.Close()
}

// New 加载配置并组装全部依赖。
// ctx 是应用级 root Context：取消它会中断正在运行的调度任务与后台任务。
func New(ctx context.Context) (*App, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rootCtx, rootCancel := context.WithCancel(ctx)
	cfg, err := config.Load()
	if err != nil {
		rootCancel()
		return nil, err
	}
	log, logCloser := logger.New(logger.Config{
		Level:       cfg.Log.Level,
		Format:      cfg.Log.Format,
		FileEnabled: cfg.Log.FileEnabled,
		Dir:         cfg.Log.Dir,
		Filename:    cfg.Log.Filename,
		MaxSizeMB:   cfg.Log.MaxSizeMB,
		MaxBackups:  cfg.Log.MaxBackups,
	})
	// 让各处 slog.Default() 兜底（cron/proxypool/hotrank/live/auth）也走同一日志器。
	slog.SetDefault(log)

	dbh, err := openDatabase(ctx, cfg)
	if err != nil {
		closeCloser(logCloser)
		rootCancel()
		return nil, err
	}

	authRepo := auth.NewSQLRepository(dbh.DB)
	authRepo.SetDialect(dbh.Dialect)
	authSvc := auth.NewService(authRepo, auth.Config{
		AdminEmail:       cfg.Admin.Email,
		AdminPassword:    cfg.Admin.Password,
		AllowLegacyToken: cfg.Auth.AllowLegacyToken,
		LoginMaxFails:    cfg.Auth.LoginMaxFails,
		LoginIPMaxFails:  cfg.Auth.LoginIPMaxFails,
		LoginWindow:      time.Duration(cfg.Auth.LoginWindowSec) * time.Second,
		CookieSecure:     cfg.Auth.CookieSecure,
	})
	if err := authSvc.Init(ctx); err != nil {
		_ = dbh.DB.Close()
		closeCloser(logCloser)
		rootCancel()
		return nil, err
	}
	warnDefaultAdminPassword(ctx, authSvc, log)

	dataStore := store.New(dbh.DB)
	if dbh.SQLitePath != "" {
		dataStore.SetDatabasePath(dbh.SQLitePath)
	}
	dataStore.SetDialect(dbh.Dialect)

	in := wireInfra(cfg, log, dbh.DB, dataStore, authSvc)
	in.root = rootCtx
	wiring := wireModules(in)
	wireJobs(in, wiring)

	server := wireHTTP(cfg, log, dbh.DB, authSvc, wiring.routes)

	if in.scheduler != nil {
		in.scheduler.SetRootContext(rootCtx)
		in.scheduler.Start()
		log.Info("后台调度已启动", "jobs", in.scheduler.Len())
	}
	dbLabel := dbh.SQLitePath
	if dbLabel == "" {
		dbLabel = dbh.Dialect.Name()
	}
	log.Info("应用初始化完成", "addr", cfg.Server.Addr, "db", dbLabel, "dialect", dbh.Dialect.Name())
	return &App{
		Config: cfg, Log: log, DB: dbh.DB, Market: in.market,
		Cache: in.cache, Tasks: in.tasks, Jobs: in.scheduler, Server: server,
		logCloser:   logCloser,
		rootCtx:     rootCtx,
		rootCancel:  rootCancel,
		backgrounds: in.backgrounds,
	}, nil
}

// Shutdown 按依赖逆序优雅关闭，可重复调用并返回全部关闭错误。
//
// 顺序：HTTP 停止接收新请求 → 停止调度 → 取消应用 root Context →
// 任务池停止接纳并排空/取消 → 关闭缓存/行情源 → 关闭数据库。
func (a *App) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	a.shutdownOnce.Do(func() {
		var errs []error

		if a.Server != nil {
			if err := a.Server.Shutdown(ctx); err != nil {
				errs = append(errs, fmt.Errorf("停止 HTTP 服务: %w", err))
			}
		}
		if a.Jobs != nil {
			if err := a.Jobs.Stop(ctx); err != nil {
				// ctx 到期：取消应用 root Context 中断正在运行的 Job，再等待一次。
				if a.rootCancel != nil {
					a.rootCancel()
				}
				grace := 5 * time.Second
				if a.Config != nil && a.Config.Tasks.ShutdownGraceSec > 0 {
					grace = time.Duration(a.Config.Tasks.ShutdownGraceSec) * time.Second
				}
				stopCtx, cancel := context.WithTimeout(context.Background(), grace)
				if err2 := a.Jobs.Stop(stopCtx); err2 != nil {
					errs = append(errs, fmt.Errorf("停止调度: %w", err2))
				}
				cancel()
			}
		}
		if a.rootCancel != nil {
			a.rootCancel()
		}
		if a.Tasks != nil {
			if err := a.Tasks.Shutdown(ctx); err != nil {
				// 仍会继续关闭后续资源（进程需要退出），但把风险明确上报。
				if a.Log != nil {
					a.Log.Warn("任务池未在期限内完全退出，继续关闭后续资源", "error", err)
				}
				errs = append(errs, fmt.Errorf("关闭任务池: %w", err))
			}
		}
		// 等待模块自建的后台任务（日线补全/备份/国家队）退出后再关闭缓存与数据库。
		for _, bg := range a.backgrounds {
			if bg == nil {
				continue
			}
			if err := bg.Shutdown(ctx); err != nil {
				errs = append(errs, fmt.Errorf("停止后台任务: %w", err))
			}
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
		// 日志必须最后关闭：上面各步的告警还要写文件。
		if err := closeCloserErr(a.logCloser); err != nil {
			errs = append(errs, fmt.Errorf("关闭日志文件: %w", err))
		}
		a.shutdownErr = errors.Join(errs...)
	})
	return a.shutdownErr
}

// Close 是 Shutdown 的兼容包装（30 秒总超时），可重复调用。
func (a *App) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return a.Shutdown(ctx)
}

// warnDefaultAdminPassword 在启动时检查超级管理员是否仍在使用默认密码，仅记录告警，不阻断启动。
func warnDefaultAdminPassword(ctx context.Context, svc *auth.Service, log *slog.Logger) {
	inUse, err := svc.DefaultAdminPasswordInUse(ctx)
	if err != nil {
		log.Warn("检查默认管理员密码状态失败", "error", err)
		return
	}
	if inUse {
		log.Warn("检测到超级管理员仍在使用默认密码，请立即修改默认管理员账号密码")
	}
}
