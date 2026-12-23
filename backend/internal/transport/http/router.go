package http

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"github.com/fireinrain/fight-for-stock/backend/internal/config"
	"github.com/fireinrain/fight-for-stock/backend/internal/jobs"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/auction"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/auth"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/backfill"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/backtest"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/calendar"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/cbvolume"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/crypto"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/dataadmin"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/diary"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/fundflow"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/game"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/hotrank"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/indices"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/live"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/marketamount"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/nationaltm"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/portfolio"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/report"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/review"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/sentiment"
	strategymod "github.com/fireinrain/fight-for-stock/backend/internal/modules/strategy"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/track"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/usmarket"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/watchlist"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/xuanxue"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/zengzt"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/cls"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/cnindex"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/coinlore"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/eastmoney"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/exchange"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/gate"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/hithink"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/klinefill"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/sina"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/tencent"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/thsweb"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/tasks"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/internal/transport/http/handler"
	appmw "github.com/fireinrain/fight-for-stock/backend/internal/transport/http/middleware"
	"github.com/fireinrain/fight-for-stock/backend/internal/webdist"
)

// RouterDeps 是路由层需要的依赖。模块通过构造函数注入，避免全局状态。
type RouterDeps struct {
	Config      *config.Config
	Log         *slog.Logger
	DB          *sql.DB
	Auth        *auth.Service
	Cache       *cache.Cache
	Store       *store.Store
	IndexAmount marketdata.IndexAmountProvider
	KlineRange  marketdata.KlineRangeProvider
	Tasks       *tasks.Manager
	Scheduler   *jobs.CronScheduler
}

// indexAmountFetcher 把 tdx 的指数成交额（元）适配为 marketamount 需要的亿元。
// provider 为 nil 时返回 nil，成交额链自然退化。
func indexAmountFetcher(provider marketdata.IndexAmountProvider) marketamount.IndexAmountFetcher {
	if provider == nil {
		return nil
	}
	return func(ctx context.Context, date, symbol string) (*float64, error) {
		v, err := provider.IndexAmount(ctx, symbol, date)
		if err != nil || v == nil {
			return v, err
		}
		yi := *v / 1e8
		return &yi, nil
	}
}

// NewRouter 组装 Echo 实例：错误处理、中间件顺序与路由注册。
//
// 中间件顺序（外层 → 内层）：
//  1. RequestID：最先执行，后续日志和错误响应都能带上请求 ID；
//  2. Recover：兜住 panic，交给统一错误处理器；
//  3. AccessLog：记录耗时与状态；
//  4. CORS：预检请求尽早返回；
//  5. BodyLimit：限制请求体大小。
func NewRouter(deps RouterDeps) *echo.Echo {
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{Log: deps.Log}).Handle

	e.Use(middleware.RequestID())
	e.Use(middleware.Recover())
	e.Use(appmw.AccessLog(deps.Log))
	// 默认同源部署，不挂 CORS；只有显式配置允许来源时才启用（且不允许凭证）。
	if len(deps.Config.CORS.AllowOrigins) > 0 {
		e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
			AllowOrigins: deps.Config.CORS.AllowOrigins,
			AllowMethods: []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowHeaders: []string{"Authorization", "Content-Type", "X-Request-Id"},
			MaxAge:       600,
		}))
	}
	if deps.Config.Server.BodyLimitBytes > 0 {
		e.Use(middleware.BodyLimit(deps.Config.Server.BodyLimitBytes))
	}
	// 全站默认需要登录：只有登录相关与健康检查放行。
	if deps.Auth != nil {
		e.Use(auth.RequireUser(deps.Auth, isPublicAPIPath))
	}

	api := e.Group("/api")

	health := &handler.Health{DB: deps.DB}
	api.GET("/health", health.Live)
	api.GET("/ready", health.Ready)

	// 业务模块在此注册。
	if deps.Auth != nil {
		auth.Register(api, deps.Auth)
	}
	var klineFill *klinefill.Ensurer
	if deps.Store != nil {
		klineFill = klinefill.New(deps.Store, deps.KlineRange)
	}
	if deps.Store != nil {
		timeout := time.Duration(deps.Config.Network.FetchTimeout) * time.Second
		sinaSource := sina.New(timeout)

		calendar.Register(api, calendar.NewHandler(deps.Store, deps.Cache).
			WithCalendarFetcher(sinaSource.TradeCalendar))
		txSource := tencent.New(timeout)
		emSource := eastmoney.New(timeout)

		exSource := exchange.New(timeout)
		ma := marketamount.NewService(deps.Store, txSource.MarketAmount, emSource.IndexAmount,
			indexAmountFetcher(deps.IndexAmount)).
			WithOfficialFetcher(func(ctx context.Context, date, market string) (*float64, error) {
				if market == "sh" {
					return exSource.SSEAmount(ctx, date)
				}
				return exSource.SZSEAmount(ctx, date)
			})
		reviewSvc := review.NewService(deps.Store, func(ctx context.Context, date string) error {
			_, err := ma.Ensure(ctx, date)
			return err
		})
		review.Register(api, review.NewHandler(reviewSvc, deps.Cache))

		diary.Register(api, diary.NewHandler(diary.NewService(deps.Store,
			func(ctx context.Context, date string) map[string]any {
				row := map[string]any{}
				if ov, err := reviewSvc.DailyOverview(ctx, date); err == nil {
					row["zt_count"] = ov.ZTCount
					row["dt_count"] = ov.DTCount
					row["seal_rate"] = ov.SealRate
					row["total_amount"] = ov.Amount
				}
				if amt, err := deps.Store.MarketAmountRange(ctx, date, date); err == nil {
					if a, ok := amt[date]; ok {
						row["total_amount"] = a.TotalAmount
					}
				}
				return row
			})))

		var ffWriteMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			ffWriteMW = append(ffWriteMW, auth.RequirePermission(deps.Auth, auth.PermDataWrite))
		}
		clSource := coinlore.New(timeout)
		gateSource := gate.New(timeout)
		usmarket.Register(api, usmarket.NewHandler(usmarket.NewService(deps.Cache).WithQuoteSource(
			func(ctx context.Context, tickers []string) (map[string][]string, error) {
				return txSource.USQuotes(ctx, tickers...)
			}), deps.Cache))
		crypto.Register(api, crypto.NewHandler(crypto.NewService(deps.Cache).WithSources(
			func(ctx context.Context) ([]map[string]any, error) { return clSource.Tickers(ctx, 60) },
			clSource.Global, gateSource.Tickers), deps.Cache))

		clsSource := cls.New(timeout)
		totalMarketAmount := func(ctx context.Context) (float64, error) {
			snaps, err := txSource.Snapshots(ctx, "sh000001", "sz399106")
			if err != nil {
				return 0, err
			}
			total := 0.0
			for _, sn := range snaps {
				if sn.Amount != nil {
					total += *sn.Amount
				}
			}
			return total, nil
		}
		fundflow.Register(api, fundflow.NewHandler(fundflow.NewService(deps.Store).
			WithSectorSources(emSource.SectorFlowSnapshot, clsSource.SectorFlow).
			WithAmountTopSources(emSource.AmountTop, sinaSource.AmountTop, totalMarketAmount).
			WithCybSources(
				func(ctx context.Context) ([]map[string]any, error) {
					return cnindex.New(timeout).Constituents(ctx, "399006")
				},
				func(ctx context.Context, codes []string) (map[string]fundflow.CybQuote, error) {
					snaps, err := txSource.Snapshots(ctx, codes...)
					if err != nil {
						return nil, err
					}
					out := make(map[string]fundflow.CybQuote, len(snaps))
					for code, sn := range snaps {
						out[code] = fundflow.CybQuote{
							Name: sn.Name, Price: sn.Price, Pct: sn.Pct, Amount: sn.Amount,
							TotalMV: sn.TotalMV, FloatMV: sn.FloatMV,
						}
					}
					return out, nil
				}).WithRealtimeSource(emSource.RealtimeCapitalFlow), deps.Cache), ffWriteMW...)
		var ntWriteMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			ntWriteMW = append(ntWriteMW, auth.RequirePermission(deps.Auth, auth.PermDataWrite))
		}
		ntKlines := func(ctx context.Context, code, start, end string) ([]nationaltm.KlineBar, error) {
			if deps.KlineRange == nil {
				return nil, nil
			}
			bars, err := deps.KlineRange.DailyKlineRange(ctx, code, start, end)
			if err != nil {
				return nil, err
			}
			out := make([]nationaltm.KlineBar, 0, len(bars))
			for _, b := range bars {
				out = append(out, nationaltm.KlineBar{
					Date: b.Time.In(timeutil.CN).Format(timeutil.DateLayout),
					Open: b.Open, High: b.High, Low: b.Low, Close: b.Close,
					Volume: float64(b.Volume), Amount: b.Amount,
				})
			}
			return out, nil
		}
		ntQuotes := func(ctx context.Context, codes []string) (map[string]nationaltm.SpotQuote, error) {
			snaps, err := txSource.Snapshots(ctx, codes...)
			if err != nil {
				return nil, err
			}
			out := make(map[string]nationaltm.SpotQuote, len(snaps))
			for code, sn := range snaps {
				out[code] = nationaltm.SpotQuote{
					Price: sn.Price, TotalMV: sn.TotalMV, FloatMV: sn.FloatMV,
				}
			}
			return out, nil
		}
		ntSvc := nationaltm.NewService(deps.Store).
			WithHolderFetcher(nationaltm.NewEastmoneyHolderFetcher(timeout)).
			WithKlineFetcher(ntKlines).WithSpotFetcher(ntQuotes)
		nationaltm.Register(api, nationaltm.NewHandler(ntSvc, nationaltm.NewNTJobManager()), ntWriteMW...)
		if deps.Scheduler != nil {
			_ = deps.Scheduler.AddJob(jobs.NTSyncJob(deps.Store, func(ctx context.Context) error {
				_, err := ntSvc.SyncIncremental(ctx)
				return err
			}, nil))
		}

		changesSource := live.NewChangesSource(timeout, deps.Config.Network.FetchRetry, deps.Log)
		telegraphSource := live.NewTelegraphSource(timeout, deps.Config.Network.FetchRetry)
		yesterdaySource := live.NewYesterdaySource(timeout, deps.Config.Network.FetchRetry,
			func(ctx context.Context, codes []string) (map[string]live.Quote, error) {
				snaps, err := txSource.Snapshots(ctx, codes...)
				if err != nil {
					return nil, err
				}
				out := make(map[string]live.Quote, len(snaps))
				for code, sn := range snaps {
					out[code] = live.Quote{Open: sn.Open, PrevClose: sn.PrevClose}
				}
				return out, nil
			})
		hithinkClient := hithink.New(deps.Config.Hithink.APIKey, timeout)
		liveSvc := live.NewService(deps.Store, changesSource).
			WithTelegraph(telegraphSource).
			WithYesterday(yesterdaySource).
			WithTHSSources(
				func(ctx context.Context) ([]hithink.Anomaly, error) {
					today := time.Now().In(timeutil.CN).Format("2006-01-02")
					items, _, err := hithinkClient.AnomalyAnalysis(ctx, today, today, "")
					return items, err
				},
				func(ctx context.Context, limit int) ([]hithink.HotStock, error) {
					items, _, err := hithinkClient.HotStockList(ctx, "day", limit)
					return items, err
				})
		live.Register(api, live.NewHandler(liveSvc))

		// 热榜：抓取三平台，行情补全复用腾讯源；分时腾讯优先、东财兜底。
		quoteProvider := func(ctx context.Context, codes []string) (map[string]hotrank.Quote, error) {
			snaps, err := txSource.Snapshots(ctx, codes...)
			if err != nil {
				return nil, err
			}
			out := make(map[string]hotrank.Quote, len(snaps))
			for code, sn := range snaps {
				out[code] = hotrank.Quote{Name: sn.Name, Price: sn.Price, Pct: sn.Pct}
			}
			return out, nil
		}
		hotFetcher := hotrank.NewFetcher(timeout, deps.Config.Network.FetchRetry, quoteProvider, deps.Log)
		hotSvc := hotrank.NewService(deps.Store, hotFetcher).WithIntraday(txSource.Intraday, emSource.Intraday)
		var captureMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			captureMW = append(captureMW, auth.RequirePermission(deps.Auth, auth.PermDataWrite))
		}
		hotrank.Register(api, hotrank.NewHandler(hotSvc), captureMW...)
		if deps.Scheduler != nil {
			_ = deps.Scheduler.AddJob(jobs.HotRankJob(deps.Store, func(ctx context.Context) error {
				_, err := hotSvc.Capture(ctx, 12)
				return err
			}, nil))
		}

		watchlistQuotes := func(ctx context.Context, codes []string) (map[string]watchlist.Quote, error) {
			snaps, err := txSource.Snapshots(ctx, codes...)
			if err != nil {
				return nil, err
			}
			out := make(map[string]watchlist.Quote, len(snaps))
			for code, sn := range snaps {
				out[code] = watchlist.Quote{
					Name: sn.Name, Price: sn.Price, Pct: sn.Pct, Change: sn.Change,
					YC: sn.PrevClose, Open: sn.Open, High: sn.High, Low: sn.Low,
					Time: sn.Time, Amount: sn.Amount, Turnover: sn.Turnover,
					FloatMV: sn.FloatMV, TotalMV: sn.TotalMV,
				}
			}
			return out, nil
		}
		watchlistRanges := func(ctx context.Context, code string) map[string]any {
			ma, pct, err := deps.Store.KlineRecentMAPct(ctx, code,
				[]int{5, 10, 20, 60}, []int{5, 10, 30, 60})
			if err != nil {
				return map[string]any{}
			}
			out := make(map[string]any, len(ma)+len(pct))
			for k, v := range pct {
				out[k] = v
			}
			for k, v := range ma {
				out[k] = v
			}
			return out
		}
		watchlist.Register(api, watchlist.NewHandler(
			watchlist.NewService(deps.Store, watchlistQuotes, watchlistRanges, deps.Cache).
				WithKlineEnsurer(klineFill.Ensure)))

		quoteName := func(ctx context.Context, code string) string {
			snaps, err := txSource.Snapshots(ctx, code)
			if err != nil {
				return ""
			}
			return snaps[code].Name
		}
		var portfolioMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			portfolioMW = append(portfolioMW, auth.RequirePermission(deps.Auth, auth.PermPortfolio))
		}
		portfolio.Register(api, portfolio.NewHandler(
			portfolio.NewService(deps.Store, quoteName, portfolio.NewSmartboxSource(timeout).Search).
				WithKlineEnsurer(klineFill.Ensure)), portfolioMW...)

		var watchlistMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			watchlistMW = append(watchlistMW, auth.RequirePermission(deps.Auth, auth.PermWatchlist))
		}
		zengzt.Register(api, zengzt.NewHandler(zengzt.NewService(deps.Store), deps.Cache), watchlistMW...)
		thsWebSource := thsweb.New(timeout)
		cbUniverse := func(ctx context.Context) ([]map[string]any, error) {
			rows, err := emSource.CBUniverse(ctx)
			if err == nil && len(rows) > 0 {
				return rows, nil
			}
			// 第三级：同花顺网页接口（非原生 SDK）。
			thsRows, thsErr := thsWebSource.CBUniverse(ctx)
			if thsErr != nil {
				if err != nil {
					return rows, err
				}
				return thsRows, thsErr
			}
			return thsRows, nil
		}
		cbSvc := cbvolume.NewService(deps.Store).WithSources(
			cbUniverse,
			func(ctx context.Context, symbol, beg string) ([]map[string]any, error) {
				return txSource.CBKline(ctx, symbol, beg)
			},
			func(ctx context.Context, codes []string) (map[string]cbvolume.CBQuote, error) {
				snaps, err := txSource.Snapshots(ctx, codes...)
				if err != nil {
					return nil, err
				}
				out := make(map[string]cbvolume.CBQuote, len(snaps))
				for code, sn := range snaps {
					out[code] = cbvolume.CBQuote{Name: sn.Name, Time: sn.Time}
				}
				return out, nil
			})
		cbvolume.Register(api, cbvolume.NewHandler(cbSvc, deps.Cache), watchlistMW...)
		if deps.Scheduler != nil {
			_ = deps.Scheduler.AddJob(jobs.CBRescanJob(deps.Store, func(ctx context.Context) error {
				_, err := cbSvc.Rescan(ctx, 45)
				return err
			}, nil))
		}

		var dataWriteMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			dataWriteMW = append(dataWriteMW, auth.RequirePermission(deps.Auth, auth.PermDataWrite))
		}
		track.Register(api, track.NewHandler(track.NewService(deps.Store), deps.Tasks), dataWriteMW...)

		var gameMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			gameMW = append(gameMW, auth.RequirePermission(deps.Auth, auth.PermGamePlay))
		}
		gameSvc := game.NewService(deps.Store).
			WithKlineEnsurer(klineFill.Ensure).
			WithIntradayFetcher(func(ctx context.Context, code string) (marketdata.IntradayTrend, error) {
				return txSource.Intraday(ctx, code)
			})
		game.Register(api, game.NewHandler(gameSvc, deps.Tasks), gameMW...)

		var adminMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			adminMW = append(adminMW, auth.RequirePermission(deps.Auth, auth.PermDataWrite))
		}
		bfHandler := backfill.NewHandler(backfill.NewService(deps.Store, deps.Cache), deps.Tasks)
		backfill.Register(api, bfHandler, adminMW...)

		var dataReadMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			dataReadMW = append(dataReadMW, auth.RequirePermission(deps.Auth, auth.PermDataRead))
		}
		var superMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			superMW = append(superMW, auth.RequirePermission(deps.Auth, auth.PermUserManage))
		}
		var dataTaskMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			dataTaskMW = append(dataTaskMW, auth.RequirePermission(deps.Auth, auth.PermDataWrite))
		}
		var klineFetch dataadmin.KlineFetcher
		if deps.KlineRange != nil {
			klineFetch = deps.KlineRange.DailyKlineRange
		}
		poolFetch := func(ctx context.Context, date string) (map[string]any, error) {
			lu, err := emSource.LimitUpPool(ctx, date)
			if err != nil {
				return nil, err
			}
			br, errBreak := emSource.BreakPool(ctx, date)
			dt, errDown := emSource.LimitDownPool(ctx, date)

			nLU, err := deps.Store.SavePool(ctx, store.PoolLimitUp, lu)
			if err != nil {
				return nil, err
			}
			nBR, nDT := 0, 0
			if errBreak == nil {
				nBR, _ = deps.Store.SavePool(ctx, store.PoolBreak, br)
			}
			if errDown == nil {
				nDT, _ = deps.Store.SavePool(ctx, store.PoolLimitDown, dt)
			}
			return map[string]any{"limit_up": nLU, "break": nBR, "limit_down": nDT}, nil
		}
		auctionSpot := auction.NewTencentSpotSource(
			func(ctx context.Context, syms []string) (map[string][]string, error) {
				return txSource.RawBatch(ctx, syms)
			},
			func(ctx context.Context) ([]string, error) {
				rows, err := deps.Store.StockListBasic(ctx)
				if err != nil {
					return nil, err
				}
				out := make([]string, 0, len(rows))
				for _, r := range rows {
					code := dbval.AsString(r["code"])
					if code == "" {
						continue
					}
					out = append(out, dbval.AsString(r["market"])+code)
				}
				return out, nil
			}, 8)
		auction.Register(api, auction.NewHandler(
			auction.NewService(deps.Store).WithCache(deps.Cache).WithSpotSource(auctionSpot).
				WithFreeFloatShares(emSource.FreeFloatShares)),
			dataReadMW, dataTaskMW)

		snapshotSource := func(ctx context.Context) ([]map[string]any, error) {
			rows, err := deps.Store.StockListBasic(ctx)
			if err != nil {
				return nil, err
			}
			symbols := make([]string, 0, len(rows))
			for _, r := range rows {
				code := dbval.AsString(r["code"])
				if code == "" {
					continue
				}
				symbols = append(symbols, dbval.AsString(r["market"])+code)
			}
			merged := make(map[string][]string)
			const chunk = 400
			for i := 0; i < len(symbols); i += chunk {
				end := i + chunk
				if end > len(symbols) {
					end = len(symbols)
				}
				raw, err := txSource.RawBatch(ctx, symbols[i:end])
				if err != nil {
					continue
				}
				for k, v := range raw {
					merged[k] = v
				}
			}
			return dataadmin.SpotRowsFromRaw(merged), nil
		}
		dataadmin.Register(api,
			dataadmin.NewHandler(dataadmin.NewService(deps.Store).WithPoolFetcher(poolFetch).
				WithSnapshotSource(snapshotSource).WithUpReasonSource(clsSource.UpReasons),
				dataadmin.NewBackupManager(deps.DB, deps.Store.DatabasePath()).SetDialect(deps.Store.Dialect()),
				dataadmin.NewKlineJobManager(deps.Store, klineFetch, time.Second).WithPoolFetcher(poolFetch)),
			dataReadMW, dataTaskMW, superMW)

		var reportsMW []echo.MiddlewareFunc
		if deps.Auth != nil {
			reportsMW = append(reportsMW, auth.RequirePermission(deps.Auth, auth.PermReportsRead))
		}
		report.Register(api, report.NewHandler(report.NewService(report.Config{
			Dir:    deps.Config.Reports.Dir,
			Repo:   deps.Config.Reports.GitHubRepo,
			Branch: deps.Config.Reports.GitHubBranch,
			Token:  deps.Config.Reports.GitHubToken,
		}, deps.Store)), reportsMW...)
		// 后台任务：日更与按年回补（调度器存在时）。
		if deps.Scheduler != nil {
			// dailySteps 执行日更步骤并返回失败步骤名；lightOnly 只跑秒级组。
			dailySteps := func(ctx context.Context, lightOnly bool) []string {
				today := time.Now().In(timeutil.CN).Format(timeutil.DateLayout)
				failed := make([]string, 0, 6)
				step := func(name string, fn func() error) {
					if err := fn(); err != nil {
						failed = append(failed, name)
					}
				}
				step("pool", func() error { _, err := poolFetch(ctx, today); return err })
				step("market_amount", func() error { _, err := ma.Ensure(ctx, today); return err })
				step("snapshot", func() error {
					_, err := dataadmin.NewService(deps.Store).WithSnapshotSource(snapshotSource).EnsureSnapshot(ctx, today)
					return err
				})
				step("sector_flow", func() error {
					_, err := fundflow.NewService(deps.Store).
						WithSectorSources(emSource.SectorFlowSnapshot, clsSource.SectorFlow).EnsureSectorFlow(ctx)
					return err
				})
				step("track_refresh", func() error {
					_, err := track.NewService(deps.Store).RefreshAll(ctx, track.CatchUpLookback)
					return err
				})
				if !lightOnly {
					step("pick_perf", func() error {
						_, err := strategymod.NewService(deps.Store).RunRecent(ctx, "", 12, nil, false, nil)
						return err
					})
					step("kline_year_stat", func() error {
						_, _, err := deps.Store.RefreshKlineYearStat(ctx)
						return err
					})
				}
				return failed
			}
			dailyRun := func(ctx context.Context) error {
				if failed := dailySteps(ctx, false); len(failed) > 0 {
					return fmt.Errorf("日更失败步骤: %s", strings.Join(failed, ", "))
				}
				return nil
			}
			_ = deps.Scheduler.AddJob(jobs.DailyJob(deps.Store, dailyRun, nil))
			bfHandler.SetDailyRunner(func(ctx context.Context, lightOnly bool) (any, error) {
				failed := dailySteps(ctx, lightOnly)
				if lightOnly {
					return failed, nil
				}
				if len(failed) > 0 {
					return "retry", nil
				}
				return "done", nil
			})

			runYear := func(ctx context.Context, year int) error {
				if deps.KlineRange == nil {
					return errors.New("日线数据源未配置")
				}
				codes, err := deps.Store.StockCodes(ctx)
				if err != nil {
					return err
				}
				start := fmt.Sprintf("%d0101", year)
				end := fmt.Sprintf("%d1231", year)
				for _, code := range codes {
					if err := ctx.Err(); err != nil {
						return err
					}
					bars, err := deps.KlineRange.DailyKlineRange(ctx, code, start, end)
					if err != nil || len(bars) == 0 {
						continue
					}
					if _, err := deps.Store.SaveDailyKline(ctx, klinefill.Rows(code, bars)); err != nil {
						continue
					}
				}
				return nil
			}
			_ = deps.Scheduler.AddJob(jobs.BackfillWorker(deps.Store, runYear, nil))
		}
	}

	var strategiesMW []echo.MiddlewareFunc
	if deps.Auth != nil {
		strategiesMW = append(strategiesMW, auth.RequirePermission(deps.Auth, auth.PermPickRun))
	}
	strategymod.Register(api, strategymod.NewHandler(strategymod.NewService(deps.Store).WithKlineEnsurer(klineFill.Ensure), deps.Tasks), strategiesMW...)
	backtest.Register(api, backtest.NewHandler(backtest.NewService(deps.Store).
		WithKlineEnsurer(func(ctx context.Context, code, start, end string, force bool) error {
			if force {
				return klineFill.Refetch(ctx, code, start, end)
			}
			return klineFill.Ensure(ctx, code, start, end)
		}), deps.Tasks), strategiesMW...)

	// 指数行情：腾讯数据源，失败重试；单个指数失败会跳过。
	idxSource := indices.NewTencentSource(
		time.Duration(deps.Config.Network.FetchTimeout)*time.Second,
		deps.Config.Network.FetchRetry,
	)
	indices.Register(api, indices.NewHandler(indices.NewService(idxSource), deps.Cache))

	xuanxue.Register(api, xuanxue.NewHandler(xuanxue.NewService(deps.Store)))

	// 市场情绪指数：AShareHub 公开页，失败回退旧缓存。
	sentFetcher := sentiment.NewHTTPFetcher(time.Duration(deps.Config.Network.FetchTimeout) * time.Second)
	sentiment.Register(api, sentiment.NewHandler(sentiment.NewService(sentFetcher.Fetch, deps.Cache)))

	// 前端由二进制内嵌托管；未匹配的非 API 路径回退 index.html。
	e.RouteNotFound("/*", serveSPA(webdist.FS()))

	return e
}

// isPublicAPIPath 返回无需登录的路径（登录流程与运维探活）。
func isPublicAPIPath(path string) bool {
	if !strings.HasPrefix(path, "/api/") {
		return true // 静态前端本身公开，由前端路由引导到登录页
	}
	switch path {
	case "/api/health", "/api/ready", "/api/auth/login", "/api/auth/logout", "/api/auth/me":
		return true
	}
	return false
}
