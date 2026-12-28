package wencai

import (
	"context"
	"log/slog"
	"sort"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// enrichPicks 根据最新日线计算每只入选股票「从入选到最新收盘」的涨跌幅。
// 若最新日线日期早于入选日（或没有日线），ReturnPct 留空，前端显示「—」。
func enrichPicks(picks []store.WencaiSubscriptionPick, latest map[string]map[string]any,
	events map[string][]klineadjust.Event) ([]Pick, RunStats) {
	out := make([]Pick, 0, len(picks))
	var returns []float64
	latestDate := ""
	for _, sp := range picks {
		if stockcode.IsExcludedCode(sp.Code) {
			continue
		}
		pv := Pick{Code: sp.Code, Name: sp.Name, PickPrice: sp.PickPrice, ChangePct: sp.ChangePct}
		if sp.PickPrice != nil && *sp.PickPrice > 0 {
			if k := latest[sp.Code]; k != nil {
				closeVal := dbval.Float(k, "close")
				kdate := dbval.String(k, "date")
				if closeVal != nil && *closeVal > 0 && kdate != "" && kdate >= sp.TradeDate {
					lp := *closeVal
					pv.LatestPrice = &lp
					pv.LatestDate = kdate
					// pick_price 是入选日原始价；把入选价按区间内除权事件换算到最新基准，
					// 再与最新原始收盘比较，避免除权日造成假亏损/假盈利。
					basis := adjustedPickPrice(*sp.PickPrice, sp.TradeDate, kdate, events[sp.Code])
					ret := roundTo((lp-basis)/basis*100, 4)
					pv.ReturnPct = &ret
					returns = append(returns, ret)
					if kdate > latestDate {
						latestDate = kdate
					}
				}
			}
		}
		out = append(out, pv)
	}
	return out, summarizeReturns(returns, latestDate)
}

func adjustedPickPrice(price float64, fromDate, toDate string, events []klineadjust.Event) float64 {
	if price <= 0 || fromDate == "" || toDate == "" || toDate <= fromDate || len(events) == 0 {
		return price
	}
	return klineadjust.QFQ(price, fromDate, klineadjust.SortEvents(events), toDate)
}

func summarizeReturns(returns []float64, latestDate string) RunStats {
	st := RunStats{PricedCount: len(returns), LatestDate: latestDate}
	if len(returns) == 0 {
		return st
	}
	sum := 0.0
	wins := 0
	best, worst := returns[0], returns[0]
	for _, r := range returns {
		sum += r
		if r > 0 {
			wins++
		}
		if r > best {
			best = r
		}
		if r < worst {
			worst = r
		}
	}
	avg := roundTo(sum/float64(len(returns)), 4)
	winRate := roundTo(float64(wins)/float64(len(returns))*100, 2)
	best = roundTo(best, 4)
	worst = roundTo(worst, 4)
	st.AvgReturn = &avg
	st.WinRate = &winRate
	st.BestReturn = &best
	st.WorstReturn = &worst
	return st
}

// buildRunViews 为运行记录补充「至今表现」汇总，并返回每个 run 的入选明细。
func (s *Service) buildRunViews(ctx context.Context, runs []store.WencaiSubscriptionRun, picks []store.WencaiSubscriptionPick) ([]Run, map[int64][]Pick, SubscriptionStats) {
	byRun := make(map[int64][]store.WencaiSubscriptionPick, len(runs))
	codeSet := make(map[string]struct{})
	for _, p := range picks {
		if stockcode.IsExcludedCode(p.Code) {
			continue
		}
		byRun[p.RunID] = append(byRun[p.RunID], p)
		codeSet[p.Code] = struct{}{}
	}
	latest := map[string]map[string]any{}
	events := map[string][]klineadjust.Event{}
	if s.store != nil && len(codeSet) > 0 {
		codes := make([]string, 0, len(codeSet))
		for c := range codeSet {
			codes = append(codes, c)
		}
		sort.Strings(codes)
		got, err := s.store.LatestKlineMany(ctx, codes)
		if err != nil {
			slog.Default().Warn("问财订阅: 读取最新日线失败", "codes", len(codes), "error", err)
		} else if got != nil {
			latest = got
		}
		if ev, err := s.store.AdjustEventsMany(ctx, codes); err != nil {
			slog.Default().Warn("问财订阅: 读取复权因子失败，收益按不复权计算", "codes", len(codes), "error", err)
		} else if ev != nil {
			events = ev
		}
	}
	pickViews := make(map[int64][]Pick, len(runs))
	out := make([]Run, 0, len(runs))
	var allReturns []float64
	totalPicks := 0
	for _, r := range runs {
		rv := runView(r)
		pv, st := enrichPicks(byRun[r.ID], latest, events)
		rv.Stats = st
		pickViews[r.ID] = pv
		out = append(out, rv)
		totalPicks += len(pv)
		for _, p := range pv {
			if p.ReturnPct != nil {
				allReturns = append(allReturns, *p.ReturnPct)
			}
		}
	}
	overall := SubscriptionStats{Runs: len(runs), PickCount: totalPicks, PricedCount: len(allReturns)}
	if len(allReturns) > 0 {
		sum := 0.0
		wins := 0
		best, worst := allReturns[0], allReturns[0]
		for _, ret := range allReturns {
			sum += ret
			if ret > 0 {
				wins++
			}
			if ret > best {
				best = ret
			}
			if ret < worst {
				worst = ret
			}
		}
		avg := roundTo(sum/float64(len(allReturns)), 4)
		wr := roundTo(float64(wins)/float64(len(allReturns))*100, 2)
		best = roundTo(best, 4)
		worst = roundTo(worst, 4)
		overall.AvgReturn = &avg
		overall.WinRate = &wr
		overall.BestReturn = &best
		overall.WorstReturn = &worst
	}
	return out, pickViews, overall
}

// SubscriptionDetail 返回订阅详情：最近 60 次运行及每次「至今表现」汇总。
func (s *Service) SubscriptionDetail(ctx context.Context, userID, id int64) (SubscriptionDetail, error) {
	sub, err := s.ownedSubscription(ctx, userID, id)
	if err != nil {
		return SubscriptionDetail{}, err
	}
	runs, err := s.store.ListWencaiSubscriptionRuns(ctx, sub.ID, 60)
	if err != nil {
		return SubscriptionDetail{}, apperr.Internal(err)
	}
	runIDs := make([]int64, 0, len(runs))
	for _, r := range runs {
		if r.PickedCount > 0 {
			runIDs = append(runIDs, r.ID)
		}
	}
	picks, err := s.store.ListWencaiSubscriptionPicksForRuns(ctx, runIDs)
	if err != nil {
		return SubscriptionDetail{}, apperr.Internal(err)
	}
	runViews, _, stats := s.buildRunViews(ctx, runs, picks)
	return SubscriptionDetail{Subscription: subscriptionView(*sub), Runs: runViews, Stats: stats}, nil
}

// SubscriptionRunDetail 返回某次运行的入选明细与「至今表现」。
func (s *Service) SubscriptionRunDetail(ctx context.Context, userID, subscriptionID, runID int64) (RunDetail, error) {
	sub, err := s.ownedSubscription(ctx, userID, subscriptionID)
	if err != nil {
		return RunDetail{}, err
	}
	run, err := s.store.GetWencaiSubscriptionRun(ctx, sub.ID, runID)
	if err != nil {
		return RunDetail{}, apperr.Internal(err)
	}
	if run == nil {
		return RunDetail{}, apperr.NotFound("运行记录不存在")
	}
	picks, err := s.store.ListWencaiSubscriptionPicks(ctx, run.ID)
	if err != nil {
		return RunDetail{}, apperr.Internal(err)
	}
	runViews, pickViews, _ := s.buildRunViews(ctx, []store.WencaiSubscriptionRun{*run}, picks)
	out := RunDetail{Picks: []Pick{}}
	if len(runViews) > 0 {
		out.Run = runViews[0]
		out.Picks = pickViews[run.ID]
		if out.Picks == nil {
			out.Picks = []Pick{}
		}
	}
	return out, nil
}
