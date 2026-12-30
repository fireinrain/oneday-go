package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auction"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/modules/backfill"
	"github.com/fireinrain/oneday-go/backend/internal/modules/backtest"
	"github.com/fireinrain/oneday-go/backend/internal/modules/cbvolume"
	"github.com/fireinrain/oneday-go/backend/internal/modules/crypto"
	"github.com/fireinrain/oneday-go/backend/internal/modules/dataadmin"
	"github.com/fireinrain/oneday-go/backend/internal/modules/diary"
	"github.com/fireinrain/oneday-go/backend/internal/modules/fundflow"
	"github.com/fireinrain/oneday-go/backend/internal/modules/game"
	"github.com/fireinrain/oneday-go/backend/internal/modules/hotrank"
	"github.com/fireinrain/oneday-go/backend/internal/modules/indices"
	"github.com/fireinrain/oneday-go/backend/internal/modules/live"
	"github.com/fireinrain/oneday-go/backend/internal/modules/marketamount"
	"github.com/fireinrain/oneday-go/backend/internal/modules/nationaltm"
	"github.com/fireinrain/oneday-go/backend/internal/modules/portfolio"
	"github.com/fireinrain/oneday-go/backend/internal/modules/report"
	"github.com/fireinrain/oneday-go/backend/internal/modules/review"
	"github.com/fireinrain/oneday-go/backend/internal/modules/review/storeadapter"
	"github.com/fireinrain/oneday-go/backend/internal/modules/sentiment"
	strategymod "github.com/fireinrain/oneday-go/backend/internal/modules/strategy"
	"github.com/fireinrain/oneday-go/backend/internal/modules/track"
	"github.com/fireinrain/oneday-go/backend/internal/modules/usmarket"
	"github.com/fireinrain/oneday-go/backend/internal/modules/watchlist"
	wencaimod "github.com/fireinrain/oneday-go/backend/internal/modules/wencai"
	"github.com/fireinrain/oneday-go/backend/internal/modules/xuanxue"
	"github.com/fireinrain/oneday-go/backend/internal/modules/zengzt"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/klinefill"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	httptransport "github.com/fireinrain/oneday-go/backend/internal/transport/http"
	auctionh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/auction"
	authh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/auth"
	backfillh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/backfill"
	backtesth "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/backtest"
	calendarh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/calendar"
	cbvolumeh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/cbvolume"
	cryptoh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/crypto"
	dataadminh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/dataadmin"
	diaryh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/diary"
	fundflowh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/fundflow"
	gameh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/game"
	hotrankh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/hotrank"
	indicesh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/indices"
	liveh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/live"
	nationaltmh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/nationaltm"
	portfolioh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/portfolio"
	reporth "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/report"
	reviewh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/review"
	sentimenth "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/sentiment"
	strategyh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/strategy"
	trackh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/track"
	usmarketh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/usmarket"
	watchlisth "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/watchlist"
	wencaih "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/wencai"
	xuanxueh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/xuanxue"
	zengzth "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/zengzt"
)

// moduleWiring 是所有业务模块的装配结果：路由挂载 + 调度/日更需要的依赖。
type moduleWiring struct {
	routes         []httptransport.RouteMount
	poolFetch      func(ctx context.Context, date string) (map[string]any, error)
	snapshotSource func(ctx context.Context) ([]map[string]any, error)
	bfHandler      *backfillh.Handler
	ntSvc          *nationaltm.Service
	hotSvc         *hotrank.Service
	cbSvc          *cbvolume.Service
	auctionSvc     *auction.Service
	dailySteps     func(ctx context.Context, lightOnly bool) []string
	runYear        func(ctx context.Context, year int) error
	wencaiSvc      *wencaimod.Service
}

func (w *moduleWiring) mount(fn func(api *echo.Group)) {
	w.routes = append(w.routes, httptransport.RouteMount(fn))
}

// wireModules 立即创建全部业务 Service / Handler 与回调（供 wireJobs 注册调度），
// 并把各模块的路由注册保存为 RouteMount 供 Router 挂载。
// 本文件是唯一的业务模块组装点；Router 只负责 HTTP 协议。
func wireModules(in *infra) *moduleWiring {
	w := &moduleWiring{}
	klineFill := in.klineFill

	// 只读分析页面的统一权限点：data:read。放在最前面，供所有只读模块复用。
	var dataReadMW []echo.MiddlewareFunc
	if in.auth != nil {
		dataReadMW = append(dataReadMW, authh.RequirePermission(in.auth, auth.PermDataRead))
	}

	if in.store != nil {
		timeout := time.Duration(in.cfg.Network.FetchTimeout) * time.Second
		sinaSource := in.sinaSource

		w.mount(func(api *echo.Group) {
			calendarh.Register(api, calendarh.NewHandler(in.store, in.cache).
				WithCalendarFetcher(sinaSource.TradeCalendar))
		})
		txSource := in.txSource
		emSource := in.emSource

		exSource := in.exSource
		ma := marketamount.NewService(in.store, txSource.MarketAmount, emSource.IndexAmount,
			indexAmountFetcher(in.indexAmount)).
			WithOfficialFetcher(func(ctx context.Context, date, market string) (*float64, error) {
				if market == "sh" {
					return exSource.SSEAmount(ctx, date)
				}
				return exSource.SZSEAmount(ctx, date)
			})
		reviewSvc := review.NewService(storeadapter.New(in.store), func(ctx context.Context, date string) error {
			_, err := ma.Ensure(ctx, date)
			return err
		})
		w.mount(func(api *echo.Group) {
			reviewh.Register(api, reviewh.NewHandler(reviewSvc, in.cache), dataReadMW...)
		})

		var diaryMW []echo.MiddlewareFunc
		if in.auth != nil {
			diaryMW = append(diaryMW, authh.RequirePermission(in.auth, auth.PermDiary))
		}
		w.mount(func(api *echo.Group) {
			diaryh.Register(api, diaryh.NewHandler(diary.NewService(in.store,
				func(ctx context.Context, date string) map[string]any {
					row := map[string]any{}
					if ov, err := reviewSvc.DailyOverview(ctx, date); err == nil {
						row["zt_count"] = ov.ZTCount
						row["dt_count"] = ov.DTCount
						row["seal_rate"] = ov.SealRate
						row["total_amount"] = ov.Amount
					}
					if amt, err := in.store.MarketAmountRange(ctx, date, date); err == nil {
						if a, ok := amt[date]; ok {
							row["total_amount"] = a.TotalAmount
						}
					}
					return row
				})), diaryMW...)
		})

		var ffWriteMW []echo.MiddlewareFunc
		if in.auth != nil {
			ffWriteMW = append(ffWriteMW, authh.RequirePermission(in.auth, auth.PermDataWrite))
		}
		clSource := in.coinloreSource
		gateSource := in.gateSource
		w.mount(func(api *echo.Group) {
			usmarketh.Register(api, usmarketh.NewHandler(usmarket.NewService(in.cache).WithQuoteSource(
				func(ctx context.Context, tickers []string) (map[string][]string, error) {
					return txSource.USQuotes(ctx, tickers...)
				}), in.cache), dataReadMW...)
		})
		w.mount(func(api *echo.Group) {
			cryptoh.Register(api, cryptoh.NewHandler(crypto.NewService(in.cache).WithSources(
				func(ctx context.Context) ([]map[string]any, error) { return clSource.Tickers(ctx, 60) },
				clSource.Global, gateSource.Tickers), in.cache), dataReadMW...)
		})

		clsSource := in.clsSource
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
		ffSvc := fundflow.NewService(in.store).
			WithSectorSources(emSource.SectorFlowSnapshot, clsSource.SectorFlow).
			WithAmountTopSources(emSource.AmountTop, sinaSource.AmountTop, totalMarketAmount).
			WithCybSources(
				func(ctx context.Context) ([]map[string]any, error) {
					return in.cnindexSource.Constituents(ctx, "399006")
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
				}).WithRealtimeSource(emSource.RealtimeCapitalFlow)
		w.mount(func(api *echo.Group) {
			fundflowh.Register(api, fundflowh.NewHandler(ffSvc, in.cache), dataReadMW, ffWriteMW...)
		})
		var ntWriteMW []echo.MiddlewareFunc
		if in.auth != nil {
			ntWriteMW = append(ntWriteMW, authh.RequirePermission(in.auth, auth.PermDataWrite))
		}
		ntKlines := func(ctx context.Context, code, start, end string) ([]nationaltm.KlineBar, error) {
			if in.klineRange == nil {
				return nil, nil
			}
			bars, err := in.klineRange.DailyKlineRange(ctx, code, start, end)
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
					PE: sn.PE, PB: sn.PB,
				}
			}
			return out, nil
		}
		ntSvc := nationaltm.NewService(in.store).
			WithHolderFetcher(nationaltm.NewEastmoneyHolderFetcher(timeout)).
			WithKlineFetcher(ntKlines).WithSpotFetcher(ntQuotes)
		w.ntSvc = ntSvc
		ntJobs := nationaltm.NewNTJobManager().SetRootContext(in.root)
		in.backgrounds = append(in.backgrounds, ntJobs)
		w.mount(func(api *echo.Group) {
			nationaltmh.Register(api, nationaltmh.NewHandler(ntSvc, ntJobs, in.cache), dataReadMW, ntWriteMW...)
		})

		changesSource := live.NewChangesSource(timeout, in.cfg.Network.FetchRetry, in.log)
		telegraphSource := live.NewTelegraphSource(timeout, in.cfg.Network.FetchRetry)
		yesterdaySource := live.NewYesterdaySource(timeout, in.cfg.Network.FetchRetry,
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
		hithinkClient := in.hithinkClient
		liveSvc := live.NewService(in.store, changesSource).
			WithCache(in.cache).
			WithTelegraph(telegraphSource).
			WithYesterday(yesterdaySource).
			WithTHSSources(
				func(ctx context.Context) ([]live.THSAnomaly, error) {
					today := time.Now().In(timeutil.CN).Format("2006-01-02")
					items, _, err := hithinkClient.AnomalyAnalysis(ctx, today, today, "")
					if err != nil {
						return nil, err
					}
					out := make([]live.THSAnomaly, 0, len(items))
					for _, it := range items {
						out = append(out, live.THSAnomaly{
							AnalysisID: it.AnalysisID, Domain: it.Domain, AnalysisContent: it.AnalysisContent,
							KeyWordList: it.KeyWordList, AnomalyType: it.AnomalyType,
							TagCode: it.TagCode, TagName: it.TagName, LinkURL: it.LinkURL,
							CreateTime: it.CreateTime, LastAnomalyTime: it.LastAnomalyTime,
							FirstPublishTime: it.FirstPublishTime,
						})
					}
					return out, nil
				},
				func(ctx context.Context, limit int) ([]live.THSHotStock, error) {
					items, _, err := hithinkClient.HotStockList(ctx, "day", limit)
					if err != nil {
						return nil, err
					}
					out := make([]live.THSHotStock, 0, len(items))
					for _, it := range items {
						out = append(out, live.THSHotStock{
							THSCode: it.THSCode, Ticker: it.Ticker, Name: it.Name, Rank: it.Rank,
							Heat: it.Heat, RankChange: it.RankChange, RankTrend: it.RankTrend,
						})
					}
					return out, nil
				})
		w.mount(func(api *echo.Group) {
			liveh.Register(api, liveh.NewHandler(liveSvc), dataReadMW...)
		})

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
		hotFetcher := hotrank.NewFetcher(timeout, in.cfg.Network.FetchRetry, quoteProvider, in.log)
		hotSvc := hotrank.NewService(in.store, hotFetcher).WithCache(in.cache).WithIntradayCoordinator(
			marketdata.NewIntradayCoordinator(in.log,
				marketdata.NamedIntradaySource{Name: "tencent", Fetch: txSource.Intraday},
				marketdata.NamedIntradaySource{Name: "eastmoney", Fetch: emSource.Intraday},
			))
		w.hotSvc = hotSvc
		var captureMW []echo.MiddlewareFunc
		if in.auth != nil {
			captureMW = append(captureMW, authh.RequirePermission(in.auth, auth.PermDataWrite))
		}
		w.mount(func(api *echo.Group) {
			hotrankh.Register(api, hotrankh.NewHandler(hotSvc), dataReadMW, captureMW...)
			// 原第三方全网热度列表代理已停用（仅保留 410 墓碑路由，且不再免登录）。
			hotrankh.RegisterHeatListProxy(api, hotrankh.NewHeatListProxy(nil))
		})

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
			ma, pct, err := in.store.KlineRecentMAPct(ctx, code,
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
		var watchlistMW []echo.MiddlewareFunc
		if in.auth != nil {
			watchlistMW = append(watchlistMW, authh.RequirePermission(in.auth, auth.PermWatchlist))
		}
		w.mount(func(api *echo.Group) {
			watchlisth.Register(api, watchlisth.NewHandler(
				watchlist.NewService(in.store, watchlistQuotes, watchlistRanges, in.cache).
					WithKlineEnsurer(klineFill.Ensure)), watchlistMW...)
		})

		quoteName := func(ctx context.Context, code string) string {
			snaps, err := txSource.Snapshots(ctx, code)
			if err != nil {
				return ""
			}
			return snaps[code].Name
		}
		var portfolioMW []echo.MiddlewareFunc
		if in.auth != nil {
			portfolioMW = append(portfolioMW, authh.RequirePermission(in.auth, auth.PermPortfolio))
		}
		portfolioSvc := portfolio.NewService(in.store, quoteName, portfolio.NewSmartboxSource(timeout).Search).
			WithKlineEnsurer(klineFill.Ensure)
		w.mount(func(api *echo.Group) {
			portfolioh.Register(api, portfolioh.NewHandler(portfolioSvc), portfolioMW...)
		})

		w.mount(func(api *echo.Group) {
			zengzth.Register(api, zengzth.NewHandler(zengzt.NewService(in.store), in.cache), watchlistMW...)
		})
		thsWebSource := in.thsWebSource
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
		cbSvc := cbvolume.NewService(in.store).WithSources(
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
		w.cbSvc = cbSvc
		w.mount(func(api *echo.Group) {
			cbvolumeh.Register(api, cbvolumeh.NewHandler(cbSvc, in.cache), watchlistMW...)
		})

		var dataWriteMW []echo.MiddlewareFunc
		if in.auth != nil {
			dataWriteMW = append(dataWriteMW, authh.RequirePermission(in.auth, auth.PermDataWrite))
		}
		trackSvc := track.NewService(in.store)
		w.mount(func(api *echo.Group) {
			trackh.Register(api, trackh.NewHandler(trackSvc, in.tasks), dataReadMW, dataWriteMW...)
		})

		var gameMW []echo.MiddlewareFunc
		if in.auth != nil {
			gameMW = append(gameMW, authh.RequirePermission(in.auth, auth.PermGamePlay))
		}
		gameSvc := game.NewService(in.store).
			WithKlineEnsurer(klineFill.Ensure).
			WithIntradayFetcher(func(ctx context.Context, code string) (marketdata.IntradayTrend, error) {
				return txSource.Intraday(ctx, code)
			})
		w.mount(func(api *echo.Group) {
			gameh.Register(api, gameh.NewHandler(gameSvc, in.tasks), gameMW...)
		})

		var adminMW []echo.MiddlewareFunc
		if in.auth != nil {
			adminMW = append(adminMW, authh.RequirePermission(in.auth, auth.PermDataWrite))
		}
		bfHandler := backfillh.NewHandler(backfill.NewService(in.store, in.cache), in.tasks)
		w.bfHandler = bfHandler
		w.mount(func(api *echo.Group) {
			backfillh.Register(api, bfHandler, adminMW...)
		})

		var superMW []echo.MiddlewareFunc
		if in.auth != nil {
			superMW = append(superMW, authh.RequirePermission(in.auth, auth.PermUserManage))
		}
		var dataTaskMW []echo.MiddlewareFunc
		if in.auth != nil {
			dataTaskMW = append(dataTaskMW, authh.RequirePermission(in.auth, auth.PermDataWrite))
		}
		var klineFetch dataadmin.KlineFetcher
		if in.klineRange != nil {
			klineFetch = in.klineRange.DailyKlineRange
		}
		poolFetch := func(ctx context.Context, date string) (map[string]any, error) {
			lu, err := emSource.LimitUpPool(ctx, date)
			if err != nil {
				return nil, err
			}
			br, errBreak := emSource.BreakPool(ctx, date)
			dt, errDown := emSource.LimitDownPool(ctx, date)

			nLU, err := in.store.SavePool(ctx, store.PoolLimitUp, lu)
			if err != nil {
				return nil, err
			}
			nBR, nDT := 0, 0
			if errBreak == nil {
				nBR, err = in.store.SavePool(ctx, store.PoolBreak, br)
				if err != nil {
					return nil, fmt.Errorf("保存炸板池失败: %w", err)
				}
			}
			if errDown == nil {
				nDT, err = in.store.SavePool(ctx, store.PoolLimitDown, dt)
				if err != nil {
					return nil, fmt.Errorf("保存跌停池失败: %w", err)
				}
			}
			return map[string]any{"limit_up": nLU, "break": nBR, "limit_down": nDT}, nil
		}
		w.poolFetch = poolFetch
		auctionSpot := auction.NewTencentSpotSource(
			func(ctx context.Context, syms []string) (map[string][]string, error) {
				return txSource.RawBatch(ctx, syms)
			},
			func(ctx context.Context) ([]string, error) {
				rows, err := in.store.StockListBasic(ctx)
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
		auctionSvc := auction.NewService(in.store).WithCache(in.cache).
			WithSpotSource(auctionSpot).WithFreeFloatShares(emSource.FreeFloatShares)
		w.auctionSvc = auctionSvc
		w.mount(func(api *echo.Group) {
			auctionh.Register(api, auctionh.NewHandler(auctionSvc, in.tasks),
				dataReadMW, dataTaskMW)
		})

		snapshotSource := func(ctx context.Context) ([]map[string]any, error) {
			rows, err := in.store.StockListBasic(ctx)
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
		w.snapshotSource = snapshotSource
		klineMgr := dataadmin.NewKlineJobManager(in.store, klineFetch, time.Second).
			WithPoolFetcher(poolFetch).SetRootContext(in.root)
		backupMgr := dataadmin.NewBackupManager(in.db, in.store.DatabasePath()).
			SetDialect(in.store.Dialect()).SetRootContext(in.root)
		purgeMgr := dataadmin.NewPurgeManager(in.store).WithCache(in.cache).SetRootContext(in.root)
		in.backgrounds = append(in.backgrounds, klineMgr, backupMgr, purgeMgr)
		w.mount(func(api *echo.Group) {
			dataadminh.Register(api,
				dataadminh.NewHandler(dataadmin.NewService(in.store).WithPoolFetcher(poolFetch).
					WithSnapshotSource(snapshotSource).WithUpReasonSource(clsSource.UpReasons).WithCache(in.cache),
					backupMgr,
					klineMgr,
					purgeMgr),
				dataReadMW, dataTaskMW, superMW)
		})

		var reportsMW []echo.MiddlewareFunc
		if in.auth != nil {
			reportsMW = append(reportsMW, authh.RequirePermission(in.auth, auth.PermReportsRead))
		}
		w.mount(func(api *echo.Group) {
			reporth.Register(api, reporth.NewHandler(report.NewService(report.Config{
				Dir:    in.cfg.Reports.Dir,
				Repo:   in.cfg.Reports.GitHubRepo,
				Branch: in.cfg.Reports.GitHubBranch,
				Token:  in.cfg.Reports.GitHubToken,
			}, in.store)), reportsMW...)
		})
		// 后台任务：日更与按年回补（调度器存在时）。
		if in.scheduler != nil {
			// dailySteps 执行日更步骤并返回失败步骤名；lightOnly 只跑秒级组。
			dailySteps := newDailySteps(&dailyDeps{
				in: in, poolFetch: poolFetch, snapshotSource: snapshotSource,
				ma: ma, fundflowSvc: ffSvc, trackSvc: trackSvc,
				portfolioSvc: portfolioSvc, liveSvc: liveSvc, klineMgr: klineMgr,
				factorSync: in.factorSync,
			})
			w.dailySteps = dailySteps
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
				if in.klineRange == nil {
					return errors.New("日线数据源未配置")
				}
				codes, err := in.store.StockCodes(ctx)
				if err != nil {
					return err
				}
				start := fmt.Sprintf("%d0101", year)
				end := fmt.Sprintf("%d1231", year)
				for _, code := range codes {
					if err := ctx.Err(); err != nil {
						return err
					}
					bars, err := in.klineRange.DailyKlineRange(ctx, code, start, end)
					if err != nil || len(bars) == 0 {
						continue
					}
					if _, err := in.store.SaveDailyKline(ctx, klinefill.Rows(code, bars)); err != nil {
						continue
					}
				}
				return nil
			}
			w.runYear = runYear
		}
	}

	var strategiesMW []echo.MiddlewareFunc
	if in.auth != nil {
		strategiesMW = append(strategiesMW, authh.RequirePermission(in.auth, auth.PermPickRun))
	}
	w.mount(func(api *echo.Group) {
		strategyh.Register(api, strategyh.NewHandler(strategymod.NewService(in.store).WithKlineEnsurer(klineFill.Ensure), in.tasks), strategiesMW...)
	})
	// 问财选股：wencai-go 客户端；未初始化时服务返回 503。
	var wencaiQ wencaimod.Querier
	if in.wencaiClient != nil {
		wencaiQ = in.wencaiClient
	}
	wencaiSvc := wencaimod.NewService(wencaiQ, in.cache)
	if in.store != nil {
		wencaiSvc.WithStore(in.store)
	}
	w.wencaiSvc = wencaiSvc
	w.mount(func(api *echo.Group) {
		wencaih.Register(api, wencaih.NewHandler(wencaiSvc), strategiesMW...)
	})
	w.mount(func(api *echo.Group) {
		backtesth.Register(api, backtesth.NewHandler(backtest.NewService(in.store).
			WithKlineEnsurer(func(ctx context.Context, code, start, end string, force bool) error {
				if force {
					return klineFill.Refetch(ctx, code, start, end)
				}
				return klineFill.Ensure(ctx, code, start, end)
			}), in.tasks), strategiesMW...)
	})

	// 指数行情：腾讯数据源，失败重试；单个指数失败会跳过。
	idxSource := indices.NewTencentSource(
		time.Duration(in.cfg.Network.FetchTimeout)*time.Second,
		in.cfg.Network.FetchRetry,
	)
	w.mount(func(api *echo.Group) {
		indicesh.Register(api, indicesh.NewHandler(indices.NewService(idxSource), in.cache), dataReadMW...)
	})

	w.mount(func(api *echo.Group) {
		xuanxueh.Register(api, xuanxueh.NewHandler(xuanxue.NewService(in.store)), dataReadMW...)
	})

	// 市场情绪指数：AShareHub 公开页，失败回退旧缓存。
	sentFetcher := sentiment.NewHTTPFetcher(time.Duration(in.cfg.Network.FetchTimeout) * time.Second)
	w.mount(func(api *echo.Group) {
		sentimenth.Register(api, sentimenth.NewHandler(sentiment.NewService(sentFetcher.Fetch, in.cache)), dataReadMW...)
	})
	return w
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
