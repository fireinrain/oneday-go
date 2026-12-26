package nationaltm

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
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

// RunAnalysis 运行完整分析引擎 v2。
func (s *Service) RunAnalysis(ctx context.Context) (map[string]any, error) {
	latestPrices, err := s.store.NTLatestPrices(ctx)
	if err != nil {
		latestPrices = map[string]float64{}
	}

	histCosts := make(map[string]float64)
	histConf := make(map[string]string)
	firstDates := make(map[string]*string)
	histRows, err := s.store.NTHistoryCostRows(ctx)
	if err != nil {
		slog.Default().Warn("国家队: 读取历史成本失败，降级为无回溯成本", "error", err)
	}
	for _, r := range histRows {
		key := dbval.String(r, "ts_code") + "|" + dbval.String(r, "holder_name")
		if v := dbval.AsFloat(r["hist_cost"]); v != nil && *v > 0 {
			histCosts[key] = *v
			histConf[key] = "B" // nt_history_cost 无 confidence 列，原实现取默认 B
		}
		if d := dbval.AsString(r["first_buy_date"]); d != "" {
			dd := d
			firstDates[key] = &dd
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
	for code := range codeSet {
		basicRows = append(basicRows, map[string]any{"ts_code": code, "name": nameMap[code]})
	}
	if err := s.store.UpsertNTStockBasics(ctx, basicRows); err != nil {
		return nil, err
	}

	// 同一 (ts_code, end_date) 会被多个股东共享，VWAP 按该键记忆化，避免重复查库。
	vwapMemo := make(map[string]map[int]float64)
	results := make([]map[string]any, 0, len(rows))
	updateTime := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)

	for _, key := range groupOrder {
		groupRows := grouped[key]
		sort.SliceStable(groupRows, func(i, j int) bool {
			return dbval.String(groupRows[i], "end_date") < dbval.String(groupRows[j], "end_date")
		})
		tsCode, holder := splitKey(key)

		consecutive := 0
		for i := range groupRows {
			if i == 0 {
				continue
			}
			prev, err1 := timeutil.ParseDate(dbval.String(groupRows[i-1], "end_date"))
			cur, err2 := timeutil.ParseDate(dbval.String(groupRows[i], "end_date"))
			if err1 != nil || err2 != nil {
				consecutive = 0
				continue
			}
			if cur.Sub(prev).Hours()/24 <= 200 {
				consecutive++
			} else {
				consecutive = 0
			}
		}

		var prevRow map[string]any
		for idx, row := range groupRows {
			endDate := dbval.String(row, "end_date")
			isLatest := idx == len(groupRows)-1

			windowVwap := s.multiWindowVWAPMemo(ctx, vwapMemo, tsCode, endDate)
			w30, w60, w90 := windowVwap[30], windowVwap[60], windowVwap[90]
			hasAllWindows := w30 > 0 && w60 > 0 && w90 > 0

			histCost := histCosts[key]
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
				confidence = histConf[key]
				if confidence == "" {
					confidence = "B"
				}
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
			calcProfit := func(cost float64) float64 {
				if cost > 0 && currPrice > 0 {
					return (currPrice - cost) / cost
				}
				return 0
			}
			profitOpt := calcProfit(estOpt)
			profitBas := calcProfit(estBas)
			profitCon := calcProfit(estCon)
			status := classifyStatus(profitBas)

			firstBuy := firstDates[key]
			changeText := generateChangeAnalysis(row, prevRow, histCost, currPrice, firstBuy, windowVwap)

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

			// 每处理完一行就保留为下一行的对比基准，使变动分析能正确识别增持/减持/未变
			// （原 Python 实现只在最新一行更新 prev_row，导致恒为首见；2026-12-27 经确认修正，见 D-023）。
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

// RepairAnalysis 修复现有分析结果的成本区间字段。
func (s *Service) RepairAnalysis(ctx context.Context) (map[string]any, error) {
	rows, err := s.store.NTLatestPositions(ctx)
	if err != nil {
		return map[string]any{"updated": 0, "error": truncate(err.Error(), 200)}, nil
	}
	vwapMemo := make(map[string]map[int]float64)
	updates := make([]store.NTPositionCostUpdate, 0, len(rows))
	for _, r := range rows {
		tsCode := dbval.String(r, "ts_code")
		endDate := dbval.String(r, "period_end")
		currPrice := dbval.OrZero(dbval.AsFloat(r["curr_price"]))

		windowVwap := s.multiWindowVWAPMemo(ctx, vwapMemo, tsCode, endDate)
		w60 := windowVwap[60]
		if w60 <= 0 {
			continue
		}
		optCost := numutil.Round(w60*costOptFactor, 2)
		conCost := numutil.Round(w60*costConFactor, 2)
		var po, pc *float64
		if optCost > 0 && currPrice > 0 {
			v := numutil.Round((currPrice-optCost)/optCost, 4)
			if v != 0 {
				po = &v
			}
		}
		if conCost > 0 && currPrice > 0 {
			v := numutil.Round((currPrice-conCost)/conCost, 4)
			if v != 0 {
				pc = &v
			}
		}
		updates = append(updates, store.NTPositionCostUpdate{
			ID: int64(dbval.Int(r, "id")), OptCost: optCost, ConCost: conCost,
			ProfitOpt: po, ProfitCon: pc,
		})
	}
	if err := s.store.UpdateNTPositionCostsBatch(ctx, updates); err != nil {
		return map[string]any{"updated": 0, "error": truncate(err.Error(), 200)}, nil
	}
	return map[string]any{"updated": len(updates)}, nil
}

// multiWindowVWAPMemo 按 (ts_code, end_date) 记忆化 VWAP 结果。
func (s *Service) multiWindowVWAPMemo(ctx context.Context, memo map[string]map[int]float64, tsCode, endDate string) map[int]float64 {
	key := tsCode + "|" + endDate
	if v, ok := memo[key]; ok {
		return v
	}
	v := s.multiWindowVWAP(ctx, tsCode, endDate)
	memo[key] = v
	return v
}

// multiWindowVWAP 计算 30/60/90 日 VWAP（元/股）。
func (s *Service) multiWindowVWAP(ctx context.Context, tsCode, endDate string) map[int]float64 {
	out := map[int]float64{30: 0, 60: 0, 90: 0}
	t, err := timeutil.ParseDate(endDate)
	if err != nil {
		return out
	}
	for _, w := range vwapWindows {
		start := t.AddDate(0, 0, -w).Format(timeutil.DateLayout)
		amount, volume, err := s.store.NTVWAP(ctx, tsCode, start, endDate)
		if err == nil && volume.Valid && volume.Float64 > 0 {
			out[w] = amount.Float64 / (volume.Float64 * 100)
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
func generateChangeAnalysis(row, prevRow map[string]any, histCost, currPrice float64,
	firstBuyDate *string, windowVwap map[int]float64) string {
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

	holdNow := dbval.OrZero(dbval.AsFloat(row["hold_amount"]))
	holdPrev := dbval.OrZero(dbval.AsFloat(prevRow["hold_amount"]))
	if holdNow == holdPrev {
		return "🔹 披露持仓未变（" + dbval.String(prevRow, "end_date") + "）"
	}

	diff := holdNow - holdPrev
	pctChg := 0.0
	if holdPrev > 0 {
		pctChg = diff / holdPrev * 100
	}
	tag := "🔺 披露增持"
	if diff < 0 {
		tag = "🔻 披露减持"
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
	return fmt.Sprintf("(%s) %s%.1f%% | 60日VWAP≈%s%s%s", endDate, tag, math.Abs(pctChg), w60Str, vsFirst, vsCurr)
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
