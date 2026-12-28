package bootstrap

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/config"
	"github.com/fireinrain/oneday-go/backend/internal/jobs"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/cls"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/cnindex"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/coinlore"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/eastmoney"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/exchange"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/gate"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/hithink"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/klinefill"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/proxypool"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/sina"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/tdx"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/tencent"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/thsweb"
	"github.com/fireinrain/oneday-go/backend/internal/platform/tasks"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	libwencai "github.com/fireinrain/wencai-go/wencai"
)

// infra 是基础设施与外部行情源的装配结果。
// 所有具体客户端只在这里创建，供业务模块装配（wire_modules）与调度（wire_jobs）使用。
// backgroundStopper 是需要接入应用关闭流程的后台任务管理器。
type backgroundStopper interface {
	Shutdown(ctx context.Context) error
}

type infra struct {
	root  context.Context
	cfg   *config.Config
	log   *slog.Logger
	db    *sql.DB
	store *store.Store
	auth  *auth.Service
	// indexAmount / klineRange 由通达信数据源提供。
	indexAmount marketdata.IndexAmountProvider
	klineRange  marketdata.KlineRangeProvider

	cache     *cache.Cache
	tasks     *tasks.Manager
	scheduler *jobs.CronScheduler
	market    *tdx.Provider
	// backgrounds 是模块自建的后台 goroutine 管理器，App.Shutdown 时取消并等待。
	backgrounds []backgroundStopper
	klineFill   *klinefill.Ensurer
	factorSync  *klinefill.FactorSyncer
	proxyPool   *proxypool.Pool

	sinaSource     *sina.Source
	txSource       *tencent.Source
	emSource       *eastmoney.Source
	exSource       *exchange.Source
	clsSource      *cls.Source
	cnindexSource  *cnindex.Source
	coinloreSource *coinlore.Source
	gateSource     *gate.Source
	hithinkClient  *hithink.Client
	thsWebSource   *thsweb.Source
	// wencaiClient 为 nil 表示初始化失败（配置非法），问财接口会返回 503。
	wencaiClient *libwencai.Client
}

// wireInfra 创建缓存、任务池、调度器、行情源与补线器。
func wireInfra(cfg *config.Config, log *slog.Logger, db *sql.DB, dataStore *store.Store, authSvc *auth.Service) *infra {
	in := &infra{cfg: cfg, log: log, db: db, store: dataStore, auth: authSvc}
	in.cache = cache.New(cache.Config{
		Enabled:       cfg.Cache.Enabled,
		Addr:          cfg.Cache.Addr,
		DB:            cfg.Cache.DB,
		Password:      cfg.Cache.Password,
		DialTimeout:   time.Duration(cfg.Cache.DialTimeoutSec) * time.Second,
		ReadTimeout:   time.Duration(cfg.Cache.DialTimeoutSec) * time.Second,
		ProbeCooldown: time.Duration(cfg.Cache.ProbeCooldownSec) * time.Second,
		LoaderTimeout: time.Duration(cfg.Cache.LoaderTimeoutSec) * time.Second,
	}, log)
	in.tasks = tasks.NewManager(tasks.Config{
		Workers:             cfg.Tasks.Workers,
		QueueSize:           cfg.Tasks.QueueSize,
		TaskTimeout:         time.Duration(cfg.Tasks.TaskTimeoutSec) * time.Second,
		ShutdownGracePeriod: time.Duration(cfg.Tasks.ShutdownGraceSec) * time.Second,
		ResultTTL:           time.Duration(cfg.Tasks.ResultTTLSec) * time.Second,
		MaxRetainedTasks:    cfg.Tasks.MaxRetainedTasks,
	}).WithLogger(log)
	if cfg.Scheduler.Enabled {
		in.scheduler = jobs.NewCron(log, timeutil.CN)
		in.scheduler.SetJobTimeout(time.Duration(cfg.Scheduler.JobTimeoutSec) * time.Second)
	}

	// 首选通达信数据源；地址可由 TDX_ADDR 指定，为空时自动选择。
	in.market = tdx.New(os.Getenv("TDX_ADDR"))
	in.factorSync = klinefill.NewFactorSyncer(dataStore, in.market)
	in.klineFill = klinefill.New(dataStore, in.market).WithFactors(in.factorSync)
	in.indexAmount = in.market
	in.klineRange = in.market

	timeout := time.Duration(cfg.Network.FetchTimeout) * time.Second
	in.proxyPool = proxypool.New(proxypool.Options{Cache: in.cache, Log: log})
	in.sinaSource = sina.New(timeout)
	in.txSource = tencent.New(timeout)
	in.emSource = eastmoney.New(timeout).WithProxyPool(in.proxyPool)
	in.exSource = exchange.New(timeout)
	in.clsSource = cls.New(timeout)
	in.cnindexSource = cnindex.New(timeout)
	in.coinloreSource = coinlore.New(timeout)
	in.gateSource = gate.New(timeout)
	in.hithinkClient = hithink.New(cfg.Hithink.APIKey, timeout)
	in.thsWebSource = thsweb.New(timeout)

	// 问财网页查询客户端：Cookie 仅来自配置/环境变量，不写日志。
	wcOpts := libwencai.Options{
		Cookie:             cfg.Wencai.Cookie,
		ProxyURL:           cfg.Wencai.ProxyURL,
		Timeout:            time.Duration(cfg.Wencai.TimeoutSec) * time.Second,
		MinRequestInterval: time.Duration(cfg.Wencai.MinIntervalMS) * time.Millisecond,
		MaxRetries:         cfg.Wencai.MaxRetries,
		DisableRetries:     cfg.Wencai.MaxRetries == 0,
		WarmupTTL:          10 * time.Minute,
	}
	if wc, err := libwencai.NewClient(wcOpts); err != nil {
		in.log.Warn("问财客户端初始化失败，问财选股功能将不可用", "error", err)
	} else {
		in.wencaiClient = wc
	}
	return in
}
