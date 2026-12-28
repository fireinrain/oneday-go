package nationaltm

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// 成本估算系数与多窗口时长（与原实现一致）。
const (
	costOptFactor = 0.95
	costBasFactor = 1.00
	costConFactor = 1.05
)

var vwapWindows = []int{30, 60, 90}

// historyCostRecord 是内存中的 nt_history_cost 行。
type historyCostRecord struct {
	Cost        float64
	TotalInvest float64
	TotalShares float64
	FirstBuy    string
	BasisDate   string
	Version     int
}

// RunAnalysis 运行完整分析引擎 v2。
func (s *Service) RunAnalysis(ctx context.Context) (map[string]any, error) {
	latestPrices, err := s.store.NTLatestPrices(ctx)
	if err != nil {
		latestPrices = map[string]float64{}
	}
	latestDates, err := s.store.NTLatestDates(ctx)
	if err != nil {
		latestDates = map[string]string{}
	}

	histMap := make(map[string]historyCostRecord)
	histRows, err := s.store.NTHistoryCostRows(ctx)
	if err != nil {
		slog.Default().Warn("国家队: 读取历史成本失败，降级为披露序列/近期估算", "error", err)
	}
	for _, r := range histRows {
		key := dbval.String(r, "ts_code") + "|" + dbval.String(r, "holder_name")
		histMap[key] = historyCostRecord{
			Cost:        dbval.OrZero(dbval.AsFloat(r["hist_cost"])),
			TotalInvest: dbval.OrZero(dbval.AsFloat(r["total_invest"])),
			TotalShares: dbval.OrZero(dbval.AsFloat(r["total_shares"])),
			FirstBuy:    dbval.String(r, "first_buy_date"),
			BasisDate:   dbval.String(r, "basis_date"),
			Version:     dbval.Int(r, "calc_version"),
		}
	}

	rows, err := s.store.NTShareholdersWithName(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return map[string]any{"status": "empty", "rows": 0}, nil
	}

	grouped := make(map[string][]map[string]any)
	groupOrder := make([]string, 0)
	for _, r := range rows {
		if stockcode.IsExcludedCode(dbval.String(r, "ts_code")) {
			continue
		}
		key := dbval.String(r, "ts_code") + "|" + dbval.String(r, "holder_name")
		if _, ok := grouped[key]; !ok {
			groupOrder = append(groupOrder, key)
		}
		grouped[key] = append(grouped[key], r)
	}

	// 更新股票基础信息（名称来自股票池）。
	codeSet := make(map[string]bool)
	for _, r := range rows {
		codeSet[dbval.String(r, "ts_code")] = true
	}
	nameMap, err := s.store.StockNames(ctx)
	if err != nil {
		slog.Default().Warn("国家队: 读取股票名称失败，基础信息名称留空", "error", err)
	}
	basicRows := make([]map[string]any, 0, len(codeSet))
	codeList := make([]string, 0, len(codeSet))
	for code := range codeSet {
		codeList = append(codeList, code)
		basicRows = append(basicRows, map[string]any{"ts_code": code, "name": nameMap[code]})
	}
	adjustEvents, err := s.store.AdjustEventsMany(ctx, codeList)
	if err != nil {
		slog.Default().Warn("国家队: 读取除权除息事件失败，降级为原始价口径", "error", err)
		adjustEvents = map[string][]klineadjust.Event{}
	}
	if err := s.store.UpsertNTStockBasics(ctx, basicRows); err != nil {
		return nil, err
	}

	// 同一 (ts_code, end_date) 会被多个股东共享，VWAP 按该键记忆化，避免重复查库。
	vwapMemo := make(map[string]map[int]float64)
	results := make([]map[string]any, 0, len(rows))
	updateTime := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)

	for _, key := range groupOrder {
		// 同一报告期可能同时存在 TOP10 / TOP10_FLOAT，先按总持股口径去重。
		groupRows := normalizeHolderRows(grouped[key])
		if len(groupRows) == 0 {
			continue
		}
		tsCode, holder := splitKey(key)
		evs := klineadjust.SortEvents(adjustEvents[tsCode])

		vwap90At := func(date string) float64 {
			return s.multiWindowVWAPMemo(ctx, vwapMemo, tsCode, date, evs)[90]
		}
		series := CalcSingleHolderSeries(groupRows, vwap90At, evs, holder)
		statesByDate := make(map[string]HolderPeriodState, len(series.States))
		for _, st := range series.States {
			statesByDate[st.EndDate] = st
		}
		holderEvs := holderEventsFor(evs, holder, series.RightsParticipation)

		// 自动回填/升级 nt_history_cost：旧版(calc_version<2)或缺失/落后于最新披露时，
		// 直接用本地披露序列重建，无需人工全量 RunHistoryTrace(full)。
		if latest, ok := latestEffectiveState(series.States); ok && latest.FirstBuyDate != nil && latest.EstCost > 0 {
			rec, exists := histMap[key]
			needsBackfill := !exists || rec.Cost <= 0 || rec.Version < historyCostVersion ||
				rec.BasisDate == "" || rec.FirstBuy == "" || latest.EndDate > rec.BasisDate
			if needsBackfill {
				newRec := historyCostRecord{
					Cost:        numutil.Round(latest.EstCost, 2),
					TotalInvest: numutil.Round(latest.TotalInvest, 2),
					TotalShares: numutil.Round(latest.ActualShares, 2),
					FirstBuy:    *latest.FirstBuyDate,
					BasisDate:   latest.EndDate,
					Version:     historyCostVersion,
				}
				err := s.store.UpsertNTHistoryCost(ctx, tsCode, holder, store.NTHistoryCostRecord{
					HistCost: newRec.Cost, TotalInvest: newRec.TotalInvest, TotalShares: newRec.TotalShares,
					FirstBuy: newRec.FirstBuy, BasisDate: newRec.BasisDate,
					CalcDate: updateTime, CalcVersion: newRec.Version,
				})
				if err != nil {
					slog.Default().Warn("国家队: 自动回填历史成本失败", "code", tsCode, "holder", holder, "error", err)
				} else {
					histMap[key] = newRec
				}
			}
		}
		rec := histMap[key]

		consecutive := 0
		for i := 1; i < len(groupRows); i++ {
			prev, err1 := timeutil.ParseDate(dbval.String(groupRows[i-1], "end_date"))
			cur, err2 := timeutil.ParseDate(dbval.String(groupRows[i], "end_date"))
			if err1 == nil && err2 == nil && cur.Sub(prev).Hours()/24 <= 200 {
				consecutive++
			} else {
				consecutive = 0
			}
		}

		var prevRow map[string]any
		for idx, row := range groupRows {
			endDate := dbval.String(row, "end_date")
			isLatest := idx == len(groupRows)-1
			state, hasState := statesByDate[endDate]

			windowVwap := s.multiWindowVWAPMemo(ctx, vwapMemo, tsCode, endDate, evs)
			w30, w60, w90 := windowVwap[30], windowVwap[60], windowVwap[90]
			hasAllWindows := w30 > 0 && w60 > 0 && w90 > 0

			// 1) 优先使用当前报告期的披露重建成本（自动覆盖旧分析结果）；
			// 2) 若披露序列无法给出成本，再回退到 nt_history_cost（含全量考古结果）。
			histCost := 0.0
			switch {
			case rec.Cost > 0 && rec.Version >= historyCostVersion && rec.BasisDate == endDate:
				// 全量考古结果恰好落在该报告期时优先采用（其历史披露更完整）。
				histCost = rec.Cost
			case hasState && state.EstCost > 0:
				histCost = state.EstCost
			case rec.Cost > 0:
				switch {
				case rec.Version >= historyCostVersion && rec.BasisDate != "":
					histCost = klineadjust.PriceToBasis(rec.Cost, endDate, rec.BasisDate, holderEvs)
				case rec.FirstBuy != "":
					// 旧版 first_buy_date 复权基准口径。
					histCost = klineadjust.PriceToBasis(rec.Cost, endDate, rec.FirstBuy, evs)
				default:
					histCost = rec.Cost
				}
			}
			if histCost < 0 {
				histCost = 0
			}
			var firstBuy *string
			if hasState && state.FirstBuyDate != nil {
				firstBuy = state.FirstBuyDate
			} else if rec.FirstBuy != "" {
				fb := rec.FirstBuy
				firstBuy = &fb
			}

			var (
				estOpt, estBas, estCon float64
				costSource             string
				confidence             string
			)
			switch {
			case histCost > 0:
				estOpt = histCost * costOptFactor
				estBas = histCost
				estCon = histCost * costConFactor
				costSource = "⏳ 历史回溯"
				confidence = "B"
			case w60 > 0:
				estOpt = numutil.Round(w60*costOptFactor, 2)
				estBas = numutil.Round(w60, 2)
				estCon = numutil.Round(w60*costConFactor, 2)
				costSource = "⚡️ 近期估算"
				confidence = assignConfidence(false, consecutive, hasAllWindows)
			default:
				estOpt, estBas, estCon = 0, 0, 0
				costSource = "未知"
				confidence = "D"
			}

			currPrice := latestPrices[tsCode]
			currPeriod := currPrice
			if currPrice > 0 {
				// 持有人视角换算：现金分红按红利税率税后、配股按推定参与比例缩放，
				// 避免未参与配股的机构被错误按足额配股口径调整价格。
				currPeriod = klineadjust.PriceToBasis(currPrice, endDate, latestDates[tsCode], holderEvs)
			}
			calcProfit := func(cost float64) float64 {
				if cost > 0 && currPeriod > 0 {
					return (currPeriod - cost) / cost
				}
				return 0
			}
			profitOpt := calcProfit(estOpt)
			profitBas := calcProfit(estBas)
			profitCon := calcProfit(estCon)
			status := classifyStatus(profitBas)

			changeText := generateChangeAnalysis(row, prevRow, state, hasState, histCost, currPeriod, firstBuy, windowVwap)

			var optAny, conAny, poAny, pcAny any
			if estOpt > 0 {
				optAny = numutil.Round(estOpt, 2)
			}
			if estCon > 0 {
				conAny = numutil.Round(estCon, 2)
			}
			if profitOpt != 0 {
				poAny = numutil.Round(profitOpt, 4)
			}
			if profitCon != 0 {
				pcAny = numutil.Round(profitCon, 4)
			}

			results = append(results, map[string]any{
				"ts_code":         tsCode,
				"holder_name":     holder,
				"period_end":      endDate,
				"hold_amount":     dbval.OrZero(dbval.AsFloat(row["hold_amount"])),
				"est_cost":        numutil.Round(estBas, 2),
				"est_cost_opt":    optAny,
				"est_cost_con":    conAny,
				"curr_price":      numutil.Round(currPrice, 2),
				"profit_rate":     numutil.Round(profitBas, 4),
				"profit_rate_opt": poAny,
				"profit_rate_con": pcAny,
				"status":          status,
				"cost_source":     costSource,
				"confidence":      confidence,
				"first_buy_date":  firstBuy,
				"change_analysis": changeText,
				"is_latest":       boolInt(isLatest),
				"update_time":     updateTime,
			})
			prevRow = row
		}
	}

	if len(results) == 0 {
		return map[string]any{
			"status": "error", "reason": "analysis_produced_no_results",
			"total_rows": len(rows), "analysis_rows": 0,
		}, nil
	}
	if err := s.store.ReplaceNTPositions(ctx, results); err != nil {
		return nil, err
	}

	latestCount := 0
	dist := make(map[string]int)
	for _, r := range results {
		if dbval.Int(r, "is_latest") == 1 {
			latestCount++
		}
		dist[dbval.String(r, "confidence")]++
	}
	return map[string]any{
		"status": "ok", "total_rows": len(rows), "analysis_rows": len(results),
		"latest_count": latestCount, "confidence_dist": dist,
	}, nil
}

// RepairAnalysis 修复历史遗留分析结果。
//
// K-051 后不再只修 est_cost_opt/est_cost_con：直接全量重建 nt_positions_analysis，
// 并按新口径自动回填/升级 nt_history_cost（无需人工先跑 RunHistoryTrace(full)）。
func (s *Service) RepairAnalysis(ctx context.Context) (map[string]any, error) {
	res, err := s.RunAnalysis(ctx)
	if err != nil {
		slog.Default().Error("国家队持仓分析修复失败", "error", err)
		return map[string]any{"updated": 0, "error": "持仓分析修复失败，请稍后重试"}, nil
	}
	updated := dbval.Int(res, "analysis_rows")
	return map[string]any{
		"updated": updated, "recomputed": true, "status": res["status"],
	}, nil
}

// multiWindowVWAPMemo 按 (ts_code, end_date) 记忆化 VWAP 结果。
func (s *Service) multiWindowVWAPMemo(ctx context.Context, memo map[string]map[int]float64, tsCode, endDate string, events []klineadjust.Event) map[int]float64 {
	key := tsCode + "|" + endDate
	if v, ok := memo[key]; ok {
		return v
	}
	v := s.multiWindowVWAP(ctx, tsCode, endDate, events)
	memo[key] = v
	return v
}

// multiWindowVWAP 计算 30/60/90 日 VWAP（元/股），统一折算到 endDate 的复权口径。
func (s *Service) multiWindowVWAP(ctx context.Context, tsCode, endDate string, events []klineadjust.Event) map[int]float64 {
	out := map[int]float64{30: 0, 60: 0, 90: 0}
	t, err := timeutil.ParseDate(endDate)
	if err != nil {
		return out
	}
	for _, w := range vwapWindows {
		start := t.AddDate(0, 0, -w).Format(timeutil.DateLayout)
		rows, err := s.store.NTMarketRowsRange(ctx, tsCode, start, endDate)
		if err == nil && len(rows) > 0 {
			out[w] = windowVWAPInBasis(rows, start, endDate, endDate, events)
		}
	}
	return out
}

// classifyStatus 按盈亏率划分状态。
func classifyStatus(profitRate float64) string {
	switch {
	case profitRate > 0.20:
		return "高利"
	case profitRate > 0:
		return "盈利"
	case profitRate > -0.10:
		return "被套"
	default:
		return "深套"
	}
}

// assignConfidence 分配置信等级 A/B/C/D。
func assignConfidence(hasHistCost bool, consecutivePeriods int, hasAllWindows bool) string {
	if hasHistCost && consecutivePeriods >= 3 && hasAllWindows {
		return "A"
	}
	if hasHistCost || (consecutivePeriods >= 2 && hasAllWindows) {
		return "B"
	}
	if hasAllWindows {
		return "C"
	}
	return "D"
}

// generateChangeAnalysis 生成披露持仓变化文案。
//
// 传入 HolderPeriodState 后，会先剥离送转/配股导致的被动股数变化，再展示主动增减；
// 纯被动变化不再误报为“披露增持/减持”。无公司行动时保持原格式，兼容既有展示。
func generateChangeAnalysis(row, prevRow map[string]any, state HolderPeriodState, hasState bool,
	histCost, currPrice float64, firstBuyDate *string, windowVwap map[int]float64) string {
	endDate := dbval.String(row, "end_date")

	if prevRow == nil {
		if firstBuyDate != nil {
			fb, err1 := timeutil.ParseDate(*firstBuyDate)
			ed, err2 := timeutil.ParseDate(endDate)
			if err1 == nil && err2 == nil && ed.Sub(fb).Hours()/24 > 180 {
				year := endDate
				if len(endDate) >= 4 {
					year = endDate[:4]
				}
				return "🔹 披露持仓稳定（" + year + "Q 起首次观察）"
			}
		}
		return "🆕 首次观察持仓"
	}

	w60 := windowVwap[60]
	w60Str := "未知"
	if w60 > 0 {
		w60Str = fmt.Sprintf("%.2f", w60)
	}
	vsFirst := ""
	if histCost > 0 && w60 > 0 {
		vsFirst = fmt.Sprintf(" (较回溯%+.1f%%)", (w60-histCost)/histCost*100)
	}
	vsCurr := ""
	if currPrice > 0 && w60 > 0 {
		vsCurr = fmt.Sprintf(", 现价较其%+.1f%%", (currPrice-w60)/w60*100)
	}
	suffix := fmt.Sprintf(" | 60日VWAP≈%s%s%s", w60Str, vsFirst, vsCurr)

	holdNow := dbval.OrZero(dbval.AsFloat(row["hold_amount"]))
	holdPrev := dbval.OrZero(dbval.AsFloat(prevRow["hold_amount"]))
	rawDiff := holdNow - holdPrev
	activeDelta := rawDiff
	passiveDelta := 0.0
	if hasState {
		activeDelta = state.ActiveDelta
		passiveDelta = state.PassiveDelta
	}

	if math.Abs(activeDelta) <= shareTolerance && math.Abs(passiveDelta) <= shareTolerance {
		return "🔹 披露持仓未变（" + dbval.String(prevRow, "end_date") + "）"
	}

	// 送转/配股增加被同期主动减持抵消：披露净额不变，但内部结构已变化。
	if math.Abs(rawDiff) <= shareTolerance && math.Abs(passiveDelta) > shareTolerance {
		return fmt.Sprintf("(%s) 🎁 送转/配股被动%+.2f万股（送转%.2f/配股%.2f），主动%+.2f万股，披露净额未变%s",
			endDate, passiveDelta, state.BonusShares, state.RightsShares, activeDelta, suffix)
	}

	if hasState && math.Abs(passiveDelta) > shareTolerance {
		if math.Abs(activeDelta) <= shareTolerance {
			return fmt.Sprintf("(%s) 🎁 送转/配股被动%+.2f万股（送转%.2f/配股%.2f）%s",
				endDate, passiveDelta, state.BonusShares, state.RightsShares, suffix)
		}
		pctChg := 0.0
		if holdPrev > 0 {
			pctChg = activeDelta / holdPrev * 100
		}
		tag := "🔺 主动增持"
		if activeDelta < 0 {
			tag = "🔻 主动减持"
		}
		return fmt.Sprintf("(%s) %s%.1f%%（含送转/配股被动%+.2f万股）%s",
			endDate, tag, math.Abs(pctChg), passiveDelta, suffix)
	}

	diff := activeDelta
	if !hasState {
		diff = rawDiff
	}
	pctChg := 0.0
	if holdPrev > 0 {
		pctChg = diff / holdPrev * 100
	}
	tag := "🔺 披露增持"
	if diff < 0 {
		tag = "🔻 披露减持"
	}
	return fmt.Sprintf("(%s) %s%.1f%%%s", endDate, tag, math.Abs(pctChg), suffix)
}

func splitKey(key string) (string, string) {
	parts := strings.SplitN(key, "|", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return key, ""
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
