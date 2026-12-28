package nationaltm

import (
	"math"
	"sort"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

const (
	// gapResetDays：两次披露间隔超过该天数时，视为已退出后重新建仓。
	gapResetDays = 180
	// shareTolerance：披露股数单位为万股，0.001 万股 = 10 股，用于吸收披露四舍五入。
	shareTolerance = 0.001
	// historyCostVersion：K-051 新口径版本号（实际披露股数/名义现金成本/公司行动拆分）。
	historyCostVersion = 2
)

// windowVWAPInBasis 计算 [startDate, endDate] 区间成交量加权均价，
// 并换算到 baseDate 的价格/股本基准。events 为空时退化为原始
// SUM(amount)/(SUM(volume)*100)，与改造前完全一致。
func windowVWAPInBasis(rows []map[string]any, startDate, endDate, baseDate string, events []klineadjust.Event) float64 {
	if len(rows) == 0 {
		return 0
	}
	totalAmt, totalVol := 0.0, 0.0
	totalPxVol, totalAdjVol := 0.0, 0.0
	for _, m := range rows {
		td := dbval.AsString(m["trade_date"])
		if td < startDate || td > endDate {
			continue
		}
		amt := dbval.OrZero(dbval.AsFloat(m["amount"]))
		vol := dbval.OrZero(dbval.AsFloat(m["volume"]))
		if vol <= 0 {
			continue
		}
		totalAmt += amt
		totalVol += vol
		if len(events) > 0 {
			rawVwap := amt / (vol * 100)
			px := klineadjust.PriceToBasis(rawVwap, baseDate, td, events)
			v := klineadjust.VolumeToBasis(vol, baseDate, td, events)
			totalPxVol += px * v
			totalAdjVol += v
		}
	}
	if len(events) == 0 {
		if totalVol <= 0 {
			return 0
		}
		return totalAmt / (totalVol * 100)
	}
	if totalAdjVol <= 0 {
		return 0
	}
	return totalPxVol / totalAdjVol
}

// HolderPeriodState 是某一披露报告期重建出的持仓状态。
//
// 单位约定与 nt_shareholders / nt_history_cost 一致：
//   - ActualShares / PassiveDelta / ActiveDelta / BonusShares / RightsShares 为万股；
//   - TotalInvest 为万元（名义净成本口径：买入与配股缴款 - 现金分红(税后) - 减持结转）；
//   - EstCost 为元/股（报告期原始价格轴上的净成本）。
type HolderPeriodState struct {
	EndDate      string
	ActualShares float64 // 当期实际披露股数（万股）
	TotalInvest  float64 // 当前持仓对应的名义净成本（万元）
	EstCost      float64 // 当前持仓每股市价轴净成本（元/股）
	FirstBuyDate *string // 连续持有段首个观察日
	PassiveDelta float64 // 送转/配股导致的被动股数变化（万股）
	ActiveDelta  float64 // 剔除被动变化后的主动净增减（万股）
	BonusShares  float64 // 本期送转新增股数（万股）
	RightsShares float64 // 本期推定参与配股新增股数（万股）
	DividendNet  float64 // 本期税后现金分红（万元），已冲减成本
	CostKnown    bool    // 首期缺少行情时成本未知，后续不伪造历史成本
	ResetSegment bool    // 是否因间隔过长重置持有段
}

// HolderSeries 是单个机构在一只股票上的披露期重建结果。
type HolderSeries struct {
	States              []HolderPeriodState
	RightsParticipation map[string]float64 // 配股除权日 -> 推定参与比例 [0,1]
}

// CalcSingleHolder 计算单个机构的加权平均成本（保留旧签名）。
func CalcSingleHolder(holderRows, marketRows []map[string]any) (float64, *string, float64, float64) {
	return CalcSingleHolderAdjusted(holderRows, marketRows, nil)
}

// CalcSingleHolderAdjusted 按实际披露股数/名义现金口径计算单个机构的历史成本。
//
// 返回值：最新净成本（元/股）、连续持有段首个观察日、最新实际披露股数（万股）、
// 最新持仓对应的名义净成本投入（万元）。与旧实现不同，totalShares 不再折算到
// first_buy_date 基准，而是与披露值一致；totalInvest 为名义万元口径。
func CalcSingleHolderAdjusted(holderRows, marketRows []map[string]any, events []klineadjust.Event) (float64, *string, float64, float64) {
	if len(marketRows) == 0 {
		return 0, nil, 0, 0
	}
	sortedEvents := klineadjust.SortEvents(events)
	vwapAt := func(date string) float64 {
		t, err := timeutil.ParseDate(date)
		if err != nil {
			return 0
		}
		start := t.AddDate(0, 0, -90).Format(timeutil.DateLayout)
		return windowVWAPInBasis(marketRows, start, date, date, sortedEvents)
	}
	series := CalcSingleHolderSeries(holderRows, vwapAt, sortedEvents, holderNameFromRows(holderRows))
	state, ok := latestEffectiveState(series.States)
	if !ok {
		return 0, nil, 0, 0
	}
	return state.EstCost, state.FirstBuyDate, state.ActualShares, state.TotalInvest
}

// CalcSingleHolderSeries 按披露报告期重建持仓与净成本。
//
// 关键规则：
//  1. 相邻披露之间的送转自动增加股数、不增加成本；
//  2. 配股按“披露股数增量优先归因配股参与”推定参与比例：
//     p = clamp((本期披露股数 - 仅送转股数) / (足额配股后股数 - 仅送转股数), 0, 1)。
//     超过足额配股的部分才归因为主动增持，低于仅送转的部分归因为主动减持；
//  3. 现金分红按机构类型适用简化红利税率后冲减净成本（社保/汇金/证金等长期国家队默认 0%，
//     其他机构默认 10%，见 dividendTaxRate）；
//  4. 主动增持按报告期 90 日 VWAP × 0.95 估算买入价；主动减持按移动平均净成本结转；
//  5. 披露间隔超过 180 天重置持有段；首个观察期整笔视为首次建仓估计。
//
// vwap90At(date) 需返回该报告期原始价格轴上的 90 日 VWAP。
func CalcSingleHolderSeries(holderRows []map[string]any, vwap90At func(string) float64,
	events []klineadjust.Event, holder string) HolderSeries {
	out := HolderSeries{RightsParticipation: map[string]float64{}}
	rows := normalizeHolderRows(holderRows)
	if len(rows) == 0 {
		return out
	}
	if vwap90At == nil {
		vwap90At = func(string) float64 { return 0 }
	}
	sortedEvents := klineadjust.SortEvents(events)
	taxRate := dividendTaxRate(holder)

	var (
		firstBuy    *string
		prevDate    string
		prevShares  float64
		prevCost    float64
		costKnown   bool
		hasPosition bool
	)
	for _, row := range rows {
		date := dbval.AsString(row["end_date"])
		currShares := dbval.OrZero(dbval.AsFloat(row["hold_amount"]))
		if date == "" || currShares <= 0 {
			continue
		}

		reset := false
		if hasPosition {
			prevT, err1 := timeutil.ParseDate(prevDate)
			currT, err2 := timeutil.ParseDate(date)
			if err1 != nil || err2 != nil || int(currT.Sub(prevT).Hours()/24) > gapResetDays {
				reset = true
			}
		}
		if !hasPosition || reset {
			fb := date
			firstBuy = &fb
			price := vwap90At(date)
			known := price > 0
			cost := 0.0
			if known {
				cost = currShares * price * traceCostDiscount
			}
			out.States = append(out.States, HolderPeriodState{
				EndDate:      date,
				ActualShares: currShares,
				TotalInvest:  cost,
				EstCost:      safeAvgCost(cost, currShares),
				FirstBuyDate: firstBuy,
				CostKnown:    known,
				ResetSegment: reset,
			})
			prevDate, prevShares, prevCost = date, currShares, cost
			costKnown = known
			hasPosition = true
			continue
		}

		intervalEvents := eventsBetween(sortedEvents, prevDate, date)
		noRights := simulateCorporateEvents(prevShares, prevCost, intervalEvents, taxRate, 0)
		fullRights := simulateCorporateEvents(prevShares, prevCost, intervalEvents, taxRate, 1)

		participation := 0.0
		if hasRightsEvents(intervalEvents) {
			entitledGap := fullRights.shares - noRights.shares
			if entitledGap > shareTolerance {
				if currShares > noRights.shares {
					participation = (currShares - noRights.shares) / entitledGap
					if participation < 0 {
						participation = 0
					} else if participation > 1 {
						participation = 1
					}
				}
			}
			for _, e := range intervalEvents {
				if e.Peigu > 0 && e.Peigujia > 0 {
					out.RightsParticipation[e.Date] = participation
				}
			}
		}

		sim := simulateCorporateEvents(prevShares, prevCost, intervalEvents, taxRate, participation)
		if !costKnown {
			// 首期无行情导致成本未知时，保持成本未知，不用部分交易拼出失真均价。
			sim.cost = 0
			sim.dividendNet = 0
		}
		passiveShares := sim.shares
		active := currShares - passiveShares
		if math.Abs(active) <= shareTolerance {
			active = 0
		}
		if active > 0 {
			// 主动买入：90 日 VWAP 在报告期价格轴上估算（无行情时用当前均价兜底）。
			if costKnown {
				price := vwap90At(date)
				if price > 0 {
					sim.cost += active * price * traceCostDiscount
				} else if sim.shares > 0 && sim.cost > 0 {
					sim.cost += active * (sim.cost / sim.shares)
				}
			}
			sim.shares += active
		} else if active < 0 {
			sold := -active
			if sim.shares > 0 {
				if costKnown {
					fraction := sold / sim.shares
					if fraction > 1 {
						fraction = 1
					}
					sim.cost -= sim.cost * fraction
				}
				sim.shares -= sold
				if sim.shares < 0 {
					sim.shares = 0
				}
			}
		}
		if sim.cost < 0 {
			sim.cost = 0
		}
		// 用披露值作为期末实际股数，避免浮点误差累积。
		sim.shares = currShares

		estCost := 0.0
		if costKnown {
			estCost = safeAvgCost(sim.cost, currShares)
		}
		out.States = append(out.States, HolderPeriodState{
			EndDate:      date,
			ActualShares: currShares,
			TotalInvest:  sim.cost,
			EstCost:      estCost,
			FirstBuyDate: firstBuy,
			PassiveDelta: passiveShares - prevShares,
			ActiveDelta:  active,
			BonusShares:  sim.bonusShares,
			RightsShares: sim.rightsShares,
			DividendNet:  sim.dividendNet,
			CostKnown:    costKnown,
		})
		prevDate, prevShares, prevCost = date, currShares, sim.cost
	}
	return out
}

type corporateSimulation struct {
	shares       float64
	cost         float64
	bonusShares  float64
	rightsShares float64
	dividendNet  float64
}

func simulateCorporateEvents(prevShares, prevCost float64, events []klineadjust.Event,
	taxRate, rightsParticipation float64) corporateSimulation {
	sim := corporateSimulation{shares: prevShares, cost: prevCost}
	for _, e := range events {
		preShares := sim.shares
		if preShares <= 0 {
			break
		}
		if e.Fenhong > 0 && taxRate < 1 {
			div := preShares * e.Fenhong / 10 * (1 - taxRate)
			sim.cost -= div
			sim.dividendNet += div
		}
		if e.Songzhuangu > 0 {
			bonus := preShares * e.Songzhuangu / 10
			sim.shares += bonus
			sim.bonusShares += bonus
		}
		if e.Peigu > 0 && e.Peigujia > 0 && rightsParticipation > 0 {
			rightsEnt := preShares * e.Peigu / 10
			rights := rightsEnt * rightsParticipation
			sim.shares += rights
			sim.cost += rights * e.Peigujia
			sim.rightsShares += rights
		}
		if sim.cost < 0 {
			sim.cost = 0
		}
	}
	return sim
}

func hasRightsEvents(events []klineadjust.Event) bool {
	for _, e := range events {
		if e.Peigu > 0 && e.Peigujia > 0 {
			return true
		}
	}
	return false
}

func eventsBetween(events []klineadjust.Event, startExclusive, endInclusive string) []klineadjust.Event {
	out := make([]klineadjust.Event, 0)
	for _, e := range events {
		if e.Date > startExclusive && e.Date <= endInclusive {
			out = append(out, e)
		}
	}
	return out
}

func safeAvgCost(cost, shares float64) float64 {
	if shares <= 0 {
		return 0
	}
	return cost / shares
}

func latestEffectiveState(states []HolderPeriodState) (HolderPeriodState, bool) {
	for i := len(states) - 1; i >= 0; i-- {
		if states[i].ActualShares > 0 && states[i].EstCost > 0 {
			return states[i], true
		}
	}
	return HolderPeriodState{}, false
}

func holderNameFromRows(rows []map[string]any) string {
	for _, r := range rows {
		if s := strings.TrimSpace(dbval.AsString(r["holder_name"])); s != "" {
			return s
		}
		if s := strings.TrimSpace(dbval.AsString(r["HOLDER_NAME"])); s != "" {
			return s
		}
	}
	return ""
}

// dividendTaxRate 返回简化现金红利税率。
// 国家队长期机构（社保/汇金/证金/财政/国资等）按 0% 处理；其他机构按 10% 简化档处理。
// 该规则用于历史成本复原，不构成税务意见；实际税率与持股期限、股东性质相关。
func dividendTaxRate(holder string) float64 {
	name := NormalizeHolderName(holder)
	exempt := []string{
		"社保基金", "汇金", "证券金融", "财政", "国有资产", "国资",
		"国家", "政府", "养老金", "梧桐树", "国新投资",
	}
	for _, kw := range exempt {
		if strings.Contains(name, kw) {
			return 0
		}
	}
	return 0.10
}

// holderEventsFor 生成“持有人视角”的复权事件：
//   - 现金分红按持有人红利税率折算为税后；
//   - 配股按推定参与比例缩放 Peigu；未覆盖到的配股事件默认按足额参与（1.0）。
//
// 这样送转、参与配股、未参与配股、现金分红的成本/价格轴能够保持一致。
func holderEventsFor(events []klineadjust.Event, holder string, participation map[string]float64) []klineadjust.Event {
	taxRate := dividendTaxRate(holder)
	out := make([]klineadjust.Event, 0, len(events))
	for _, e := range klineadjust.SortEvents(events) {
		if e.Fenhong != 0 {
			e.Fenhong *= (1 - taxRate)
		}
		if e.Peigu != 0 {
			p, ok := participation[e.Date]
			if !ok {
				p = 1
			}
			e.Peigu *= p
		}
		out = append(out, e)
	}
	return out
}

// normalizeHolderRows 规范化并按报告期去重。
// 同一报告期存在 TOP10 与 TOP10_FLOAT 时优先 TOP10（总持股口径）。
func normalizeHolderRows(rows []map[string]any) []map[string]any {
	type candidate struct {
		row      map[string]any
		priority int
		order    int
	}
	byDate := make(map[string]candidate)
	for i, r := range rows {
		date := normalizeHolderDateKey(dbval.AsString(r["end_date"]))
		if date == "" {
			date = normalizeHolderDateKey(dbval.AsString(r["END_DATE"]))
		}
		if date == "" {
			continue
		}
		amountPtr := dbval.AsFloat(r["hold_amount"])
		if amountPtr == nil {
			if v := dbval.AsFloat(r["HOLD_NUM"]); v != nil {
				// 兼容东财原始股数（未经过 normalizeTraceHolders 时）。
				amt := *v / 10000.0
				amountPtr = &amt
			}
		}
		if amountPtr == nil || *amountPtr <= 0 {
			continue
		}
		rt := strings.TrimSpace(dbval.AsString(r["report_type"]))
		if rt == "" {
			rt = strings.TrimSpace(dbval.AsString(r["_report_type"]))
		}
		prio := reportTypePriority(rt)
		row := map[string]any{
			"end_date":    date,
			"hold_amount": *amountPtr,
			"report_type": rt,
		}
		// 保留原始字段，便于上层取用（但标准字段以规范值为准）。
		for k, v := range r {
			if _, exists := row[k]; !exists {
				row[k] = v
			}
		}
		c, exists := byDate[date]
		if !exists || prio > c.priority || (prio == c.priority && i < c.order) {
			byDate[date] = candidate{row: row, priority: prio, order: i}
		}
	}
	dates := make([]string, 0, len(byDate))
	for d := range byDate {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	out := make([]map[string]any, 0, len(dates))
	for _, d := range dates {
		out = append(out, byDate[d].row)
	}
	return out
}

func reportTypePriority(rt string) int {
	switch strings.ToUpper(strings.TrimSpace(rt)) {
	case "TOP10":
		return 3
	case "":
		return 2
	case "TOP10_FLOAT":
		return 1
	default:
		return 0
	}
}

func normalizeHolderDateKey(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) >= 10 && strings.Contains(s[:10], "-") {
		s = strings.ReplaceAll(s[:10], "-", "")
	}
	if len(s) > 8 {
		s = s[:8]
	}
	if len(s) != 8 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return ""
		}
	}
	return s
}
