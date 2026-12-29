package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/dataadmin"
	"github.com/fireinrain/oneday-go/backend/internal/modules/fundflow"
	"github.com/fireinrain/oneday-go/backend/internal/modules/live"
	"github.com/fireinrain/oneday-go/backend/internal/modules/marketamount"
	"github.com/fireinrain/oneday-go/backend/internal/modules/portfolio"
	strategymod "github.com/fireinrain/oneday-go/backend/internal/modules/strategy"
	"github.com/fireinrain/oneday-go/backend/internal/modules/track"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/klinefill"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// dailyDeps 是日更任务需要的依赖。
type dailyDeps struct {
	in             *infra
	poolFetch      func(ctx context.Context, date string) (map[string]any, error)
	snapshotSource func(ctx context.Context) ([]map[string]any, error)
	ma             *marketamount.Service
	fundflowSvc    *fundflow.Service
	trackSvc       *track.Service
	portfolioSvc   *portfolio.Service
	liveSvc        *live.Service
	klineMgr       *dataadmin.KlineJobManager
	factorSync     *klinefill.FactorSyncer
}

// newDailySteps 构建日更步骤（对齐 Python scheduler._run_light_steps / _job）：
//
// 轻量组（lightOnly=true 时只跑这一组，失败可在当天重试）：
//   - pool：当日三池；
//   - pool_catchup：近 10 日缺失涨停池补抓（尽力而为，不计失败）；
//   - market_amount：当日两市成交额（status=failed 也计失败）；
//   - market_amount_backfill：近 10 日成交额回补（尽力而为）；
//   - snapshot：全市场强势快照；
//   - sector_flow：板块资金流；
//   - rank_boards：资金趋势榜单落库（创业板权重 TOP12、成交额 TOP20）；
//   - track_catchup：涨停跟踪入池补跑（近 20 个有池交易日）；
//   - yesterday_zt：昨涨停表现落库。
//
// 重活组（仅 full 模式）：
//   - related_klines：当日池/快照/跟踪/组合相关标的日 K 增量；
//   - market_klines：全市场日 K 增量；
//   - adjust_factors：全市场复权因子刷新（通达信 GBBQ）；
//   - portfolio_refresh：组合持仓刷新 + 当日净值快照；
//   - track_refresh：涨停跟踪状态流转；
//   - track_purge：废票硬删除（meta `track_purge` 当日幂等）；
//   - pick_perf：选股次日收益统计；
//   - reconcile_orphans：孤儿 pending 兜底；
//   - kline_year_stat：按年汇总重算；
//   - wal_checkpoint：SQLite WAL checkpoint（不记失败）；
//   - health：数据体检（不记失败）。
//
// 返回失败步骤名列表（空表示全部成功）。
func newDailySteps(d *dailyDeps) func(ctx context.Context, lightOnly bool) []string {
	return func(ctx context.Context, lightOnly bool) []string {
		today := time.Now().In(timeutil.CN).Format(timeutil.DateLayout)
		log := d.in.log
		failed := make([]string, 0, 16)
		step := func(name string, fn func() error) {
			started := time.Now()
			err := fn()
			dur := time.Since(started).Milliseconds()
			if err != nil {
				if log != nil {
					log.Warn("日更步骤失败", "step", name, "duration_ms", dur, "error", err)
				}
				failed = append(failed, name)
				return
			}
			if log != nil {
				log.Info("日更步骤完成", "step", name, "duration_ms", dur)
			}
		}

		// 1. 当日三池。
		step("pool", func() error {
			_, err := d.poolFetch(ctx, today)
			return err
		})

		// 2. 近 10 日涨停池补抓（尽力而为，失败不阻断也不计入 failed，与 Python 一致）。
		d.catchUpRecentPools(ctx, today, 10, log)

		// 3. 当日两市成交额（status=failed 计入失败，触发当天重试）。
		step("market_amount", func() error {
			status, err := d.ma.Ensure(ctx, today)
			if err != nil {
				return err
			}
			if status == "failed" {
				return errors.New("成交额抓取失败")
			}
			return nil
		})

		// 4. 近 10 日成交额回补（尽力而为）。
		if filled, failedDates, err := d.ma.Backfill(ctx, 10); err != nil {
			if log != nil {
				log.Warn("成交额回补失败", "error", err)
			}
		} else if len(filled) > 0 || len(failedDates) > 0 {
			if log != nil {
				log.Info("成交额回补", "filled", len(filled), "failed", len(failedDates))
			}
		}

		// 5. 全市场强势快照。
		step("snapshot", func() error {
			_, err := dataadmin.NewService(d.in.store).WithSnapshotSource(d.snapshotSource).EnsureSnapshot(ctx, today)
			return err
		})

		// 6. 板块资金流。
		step("sector_flow", func() error {
			_, err := d.fundflowSvc.EnsureSectorFlow(ctx)
			return err
		})

		// 7. 资金趋势榜单落库（创业板权重 TOP12、成交额 TOP20）。
		step("rank_boards", func() error {
			cyb, err := d.fundflowSvc.CybWeightTop(ctx, 12, "")
			if err != nil {
				return err
			}
			amt, err := d.fundflowSvc.MarketAmountTop(ctx, 20)
			if err != nil {
				return err
			}
			if log != nil {
				log.Info("资金趋势榜单落库", "cyb", len(rowsOf(cyb)), "amount", len(rowsOf(amt)))
			}
			return nil
		})

		// 8. 涨停跟踪入池补跑（近 20 个有池交易日）。
		step("track_catchup", func() error {
			_, err := d.trackSvc.CatchUpPool(ctx, "", today, track.CatchUpLookback)
			return err
		})

		// 9. 昨涨停表现落库。
		step("yesterday_zt", func() error {
			n, err := d.liveSvc.CaptureYesterdayZT(ctx, today)
			if err == nil && n > 0 && log != nil {
				log.Info("昨涨停表现落库", "date", today, "rows", n)
			}
			return err
		})

		if lightOnly {
			return failed
		}

		spanStart := shiftDateStr(today, -400)

		// 10. 相关标的日 K 增量（当日池/快照/跟踪/组合）。
		step("related_klines", func() error {
			codes := d.relatedCodes(ctx, today)
			if len(codes) == 0 {
				return nil
			}
			done, bad, err := d.klineMgr.RefreshIncremental(ctx, codes, spanStart, today)
			if log != nil {
				log.Info("相关标的日线更新", "codes", len(codes), "done", done, "failed", bad)
			}
			return err
		})

		// 11. 全市场日 K 增量。
		step("market_klines", func() error {
			codes, err := d.in.store.StockCodes(ctx)
			if err != nil {
				return err
			}
			if len(codes) == 0 {
				return nil
			}
			done, bad, err := d.klineMgr.RefreshIncremental(ctx, codes, spanStart, today)
			if log != nil {
				log.Info("全市场日线增量更新", "codes", len(codes), "done", done, "failed", bad)
			}
			return err
		})

		// 12. 全市场复权因子刷新（必须在日线更新之后；一次下载覆盖全市场）。
		step("adjust_factors", func() error {
			if d.factorSync == nil {
				return nil
			}
			n, err := d.factorSync.SyncAll(ctx)
			if err == nil && log != nil {
				log.Info("复权因子更新", "events", n)
			}
			return err
		})

		// 13. 组合持仓刷新 + 当日净值快照。
		step("portfolio_refresh", func() error {
			n, err := d.portfolioSvc.RefreshAll(ctx, today)
			if err == nil && log != nil {
				log.Info("组合持仓与净值刷新", "count", n)
			}
			return err
		})

		// 14. 涨停跟踪状态流转。
		step("track_refresh", func() error {
			_, err := d.trackSvc.RefreshAll(ctx, track.CatchUpLookback)
			return err
		})

		// 15. 废票清理（必须排在 refresh_all 之后；meta 当日幂等）。
		step("track_purge", func() error {
			v, ok, err := d.in.store.GetFetchMeta(ctx, today, "track_purge")
			if err != nil {
				return err
			}
			if ok && v != "" {
				return nil
			}
			res, err := d.trackSvc.Purge(ctx, false, track.MaxTrackDays)
			if err != nil {
				return err
			}
			if err := d.in.store.SetFetchMeta(ctx, today, "track_purge"); err != nil {
				return err
			}
			if log != nil {
				log.Info("涨停跟踪废票清理", "result", res)
			}
			return nil
		})

		// 16. 策略选股次日收益统计。
		step("pick_perf", func() error {
			_, err := strategymod.NewService(d.in.store).RunRecent(ctx, "", 12, nil, false, nil)
			return err
		})

		// 17. 孤儿 pending 兜底。
		step("reconcile_orphans", func() error {
			_, err := strategymod.NewService(d.in.store).ReconcileOrphans(ctx, today, 5)
			return err
		})

		// 18. 按年汇总重算（必须在 WAL checkpoint 与数据体检之前）。
		step("kline_year_stat", func() error {
			_, _, err := d.in.store.RefreshKlineYearStat(ctx)
			return err
		})

		// 19. WAL checkpoint（不记失败，异常只记日志）。
		if info, err := d.in.store.Checkpoint(ctx); err != nil {
			if log != nil {
				log.Warn("WAL checkpoint 失败", "error", err)
			}
		} else if info != nil && log != nil {
			log.Info("WAL checkpoint", "busy", info.Busy, "log", info.Log, "checkpointed", info.Checkpointed)
		}

		// 20. 数据体检（不记失败，只记录摘要）。
		if health, err := dataadmin.NewService(d.in.store).Health(ctx); err != nil {
			if log != nil {
				log.Warn("数据体检失败", "error", err)
			}
		} else if log != nil {
			log.Info("数据体检", "ref_trading_day", health["ref_trading_day"],
				"stale_tables", health["stale_tables"])
		}

		return failed
	}
}

// catchUpRecentPools 补抓最近 days 个交易日（不含今天）中缺失的涨停池。
// 只补 pool_exists=false 的日期，逐日隔离；失败只记日志，不返回给调用方计入重试。
func (d *dailyDeps) catchUpRecentPools(ctx context.Context, today string, days int, log *slog.Logger) {
	if d.poolFetch == nil {
		return
	}
	dates, err := d.in.store.RecentTradingDays(ctx, today, days+1)
	if err != nil {
		return
	}
	for _, day := range dates {
		if day >= today {
			continue
		}
		exists, err := d.in.store.PoolExists(ctx, store.PoolLimitUp, day)
		if err != nil || exists {
			continue
		}
		if _, err := d.poolFetch(ctx, day); err != nil {
			if log != nil {
				log.Warn("涨停池补抓失败", "date", day, "error", err)
			}
		} else if log != nil {
			log.Info("涨停池已补抓", "date", day)
		}
	}
}

// relatedCodes 收集当日池、全市场快照、跟踪池与组合持仓涉及的代码。
func (d *dailyDeps) relatedCodes(ctx context.Context, today string) []string {
	seen := make(map[string]bool)
	add := func(code string) {
		if code != "" && !stockcode.IsExcludedCode(code) {
			seen[code] = true
		}
	}
	for _, kind := range []store.PoolKind{store.PoolLimitUp, store.PoolBreak, store.PoolLimitDown} {
		if rows, err := d.in.store.GetPool(ctx, kind, today, today); err == nil {
			for _, r := range rows {
				add(dbval.String(r, "code"))
			}
		}
	}
	if rows, err := d.in.store.MarketSnapshot(ctx, today); err == nil {
		for _, r := range rows {
			add(dbval.String(r, "code"))
		}
	}
	if rows, err := d.in.store.TrackPool(ctx, store.TrackFilter{SortBy: "entry_score", SortDir: "desc", View: "todo"}); err == nil {
		for _, r := range rows {
			add(dbval.String(r, "code"))
		}
	}
	if pfs, err := d.in.store.ListPortfolios(ctx, 0, 0); err == nil {
		for _, p := range pfs {
			if rows, err := d.in.store.PortfolioPositions(ctx, int64(dbval.Int(p, "id"))); err == nil {
				for _, r := range rows {
					add(dbval.String(r, "code"))
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func rowsOf(m map[string]any) []any {
	if m == nil {
		return nil
	}
	rows, _ := m["rows"].([]map[string]any)
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = r
	}
	return out
}

func shiftDateStr(date string, days int) string {
	t, err := timeutil.ParseDate(date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format(timeutil.DateLayout)
}
