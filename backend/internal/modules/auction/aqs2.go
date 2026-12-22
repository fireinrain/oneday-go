package auction

import (
	"math"
	"sort"
	"strconv"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
)

// LimitPctOf 板块涨跌停幅度（%）。
func LimitPctOf(code string) float64 {
	if b := boardOf(code); b == "gem" || b == "star" {
		return 20.0
	}
	return 10.0
}

// IsSTName 名称是否含 ST。
func IsSTName(name any) bool {
	return containsST(toString(name))
}

func containsST(s string) bool {
	upper := make([]rune, 0, len(s))
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		upper = append(upper, r)
	}
	for i := 0; i+1 < len(upper); i++ {
		if upper[i] == 'S' && upper[i+1] == 'T' {
			return true
		}
	}
	return false
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	default:
		return ""
	}
}

// LimitUpPriceOf 精确涨停价（分），缺昨收返回 nil。
func LimitUpPriceOf(preClose any, code string) *float64 {
	p := finite(preClose)
	if p == nil || *p <= 0 {
		return nil
	}
	raw := *p * (1 + LimitPctOf(code)/100)
	v := math.Floor(raw*100+0.5) / 100
	return &v
}

// ShrinkVolVs5 按真实样本数向先验收缩量比。
func ShrinkVolVs5(value, n, prior any, strength float64) *float64 {
	v := finite(value)
	if v == nil {
		return nil
	}
	pr := finite(prior)
	if pr == nil || *pr <= 0 {
		one := 1.0
		pr = &one
	}
	if n == nil {
		out := numutil.Round(*v, 4)
		return &out
	}
	nn := finite(n)
	if nn == nil || *nn <= 0 {
		out := numutil.Round(*pr, 4)
		return &out
	}
	w := *nn / (*nn + strength)
	out := numutil.Round(w**v+(1-w)**pr, 4)
	return &out
}

// BarPositionLimit 竞价开盘是否顶在涨停价。
func BarPositionLimit(code string, open, preClose any) (bool, *float64) {
	lp := LimitUpPriceOf(preClose, code)
	o := finite(open)
	if lp == nil || o == nil {
		return false, lp
	}
	return *o >= *lp-0.001, lp
}

// PriceFeatures 从严格早于 before 的日 K 计算历史特征。
func PriceFeatures(code string, rows []map[string]any, before any) map[string]any {
	beforeStr := ""
	if before != nil {
		beforeStr = toString(before)
	}
	out := map[string]any{
		"ret_1d": nil, "ret_3d": nil, "ret_5d": nil, "ret_10d": nil,
		"ret_20d": nil, "close_vs_ma5": nil, "dist_20d_high": nil,
		"limit_up_streak": nil, "volatility_10d": nil,
		"volatility_20d": nil, "kline_n": 0,
	}

	type krow struct {
		date  string
		close float64
		high  float64
	}
	data := make([]krow, 0, len(rows))
	for _, r := range rows {
		date := toString(r["date"])
		if date == "" || (beforeStr != "" && date >= beforeStr) {
			continue
		}
		c, ok := asPositive(r["close"])
		if !ok {
			continue
		}
		h, hok := asFinitePositive(r["high"])
		if !hok {
			h = c
		}
		data = append(data, krow{date: date, close: c, high: h})
	}
	sort.SliceStable(data, func(i, j int) bool { return data[i].date < data[j].date })

	closes := make([]float64, 0, len(data))
	highs := make([]float64, 0, len(data))
	for _, r := range data {
		closes = append(closes, r.close)
		highs = append(highs, r.high)
	}
	out["kline_n"] = len(closes)
	if len(closes) < 2 {
		return out
	}
	last := closes[len(closes)-1]

	ret := func(n int) any {
		if len(closes) <= n {
			return nil
		}
		base := closes[len(closes)-1-n]
		if base <= 0 {
			return nil
		}
		return numutil.Round(last/base-1, 4)
	}
	out["ret_1d"], out["ret_3d"] = ret(1), ret(3)
	out["ret_5d"], out["ret_10d"] = ret(5), ret(10)
	out["ret_20d"] = ret(20)
	if len(closes) >= 5 {
		out["close_vs_ma5"] = numutil.Round(last/(sumF(closes[len(closes)-5:])/5)-1, 4)
	}
	if len(highs) > 0 {
		start := len(highs) - 20
		if start < 0 {
			start = 0
		}
		h20 := 0.0
		for _, h := range highs[start:] {
			if h > h20 {
				h20 = h
			}
		}
		if h20 > 0 {
			out["dist_20d_high"] = numutil.Round(last/h20-1, 4)
		}
	}

	threshold := 0.098
	if b := boardOf(code); b == "gem" || b == "star" {
		threshold = 0.198
	}
	streak := 0
	for i := len(closes) - 1; i > 0; i-- {
		if closes[i]/closes[i-1]-1 >= threshold {
			streak++
		} else {
			break
		}
	}
	out["limit_up_streak"] = streak

	win := closes
	if len(closes) > 11 {
		win = closes[len(closes)-11:]
	}
	if len(win) >= 2 {
		swings := make([]float64, 0, len(win)-1)
		for i := 1; i < len(win); i++ {
			swings = append(swings, math.Abs(win[i]/win[i-1]-1))
		}
		out["volatility_10d"] = numutil.Round(sumF(swings)/float64(len(swings)), 4)
	}
	win20 := closes
	if len(closes) > 21 {
		win20 = closes[len(closes)-21:]
	}
	if len(win20) >= 2 {
		swings := make([]float64, 0, len(win20)-1)
		for i := 1; i < len(win20); i++ {
			swings = append(swings, math.Abs(win20[i]/win20[i-1]-1))
		}
		out["volatility_20d"] = numutil.Round(sumF(swings)/float64(len(swings)), 4)
	}
	return out
}

func asPositive(v any) (float64, bool) {
	f := finite(v)
	if f == nil || *f <= 0 {
		return 0, false
	}
	return *f, true
}

func asFinitePositive(v any) (float64, bool) {
	f := finite(v)
	if f == nil || *f <= 0 {
		return 0, false
	}
	return *f, true
}

func sumF(v []float64) float64 {
	total := 0.0
	for _, x := range v {
		total += x
	}
	return total
}

// ScoreBoardGap 板块竞价强度（10 分）。
func ScoreBoardGap(boardGapPct *float64) *float64 {
	return band(ptrAny(boardGapPct), []bandStep{
		{-1, 0}, {0, 3}, {0.5, 6}, {1.5, 9}, {inf, 10},
	})
}

// ScoreAmountLiq 绝对成交额（5 分）+ 200 万流动性门槛。
func ScoreAmountLiq(amount *float64) *float64 {
	if amount == nil || math.IsNaN(*amount) || math.IsInf(*amount, 0) {
		return nil
	}
	if *amount < 2e6 {
		zero := 0.0
		return &zero
	}
	return band(*amount, []bandStep{{5e6, 2}, {1e7, 3}, {3e7, 4}, {inf, 5}})
}

// ScoreTrend35 3 日 / 5 日趋势（15 分）。
func ScoreTrend35(ret3d, ret5d *float64) *float64 {
	a := band(ptrAny(ret3d), []bandStep{
		{-0.08, 0}, {-0.02, 2}, {0.02, 5}, {0.06, 7},
		{0.12, 6}, {0.25, 4}, {inf, 2},
	})
	b := band(ptrAny(ret5d), []bandStep{
		{-0.12, 0}, {-0.03, 2}, {0.03, 5}, {0.10, 7},
		{0.20, 6}, {0.40, 4}, {inf, 2},
	})
	if a == nil || b == nil {
		return nil
	}
	v := numutil.Round((*a+*b)/14*15, 2)
	return &v
}

// ScoreTrend10 10 日趋势（10 分）。
func ScoreTrend10(ret10d *float64) *float64 {
	v := band(ptrAny(ret10d), []bandStep{
		{-0.15, 0}, {-0.05, 2}, {0.03, 5}, {0.10, 8},
		{0.20, 7}, {0.40, 5}, {inf, 3},
	})
	if v == nil {
		return nil
	}
	out := numutil.Round(*v/8*10, 2)
	return &out
}

// ScoreExcess 相对同板强度（10 分）。
func ScoreExcess(excessRet5d *float64) *float64 {
	return band(ptrAny(excessRet5d), []bandStep{
		{-0.10, 0}, {-0.03, 2}, {0.02, 6}, {0.08, 10}, {inf, 8},
	})
}

// ScoreMAPos 均线位置 / 距 20 日高点（5 分）。
func ScoreMAPos(closeVsMA5, dist20dHigh *float64) *float64 {
	a := band(ptrAny(closeVsMA5), []bandStep{{-0.05, 0}, {0, 1.5}, {0.03, 2.5}, {inf, 2}})
	b := band(ptrAny(dist20dHigh), []bandStep{{-0.20, 0}, {-0.10, 1}, {-0.03, 2.5}, {0, 2}, {inf, 1}})
	if a == nil || b == nil {
		return nil
	}
	v := numutil.Round(*a+*b, 2)
	return &v
}

// RiskOverheat 短期/中期过热，组内封顶 15。
func RiskOverheat(ret5d, ret10d, ret20d any) float64 {
	p5 := pen(ret5d, []bandStep{
		{0.05, 0}, {0.10, 2}, {0.15, 5}, {0.20, 9}, {0.30, 12}, {inf, 15},
	})
	p10 := pen(ret10d, []bandStep{
		{0.08, 0}, {0.15, 2}, {0.25, 5}, {0.35, 8}, {0.50, 11}, {inf, 14},
	})
	p20 := pen(ret20d, []bandStep{
		{0.20, 0}, {0.30, 1}, {0.45, 3}, {0.65, 5}, {0.90, 7}, {inf, 8},
	})
	return math.Min(15, p5+p10+p20)
}

// RiskLimitUp 连续涨停/交易拥挤，封顶 10。
func RiskLimitUp(streak any) float64 {
	return pen(streak, []bandStep{{1, 0}, {2, 3}, {3, 6}, {4, 8}, {5, 10}, {inf, 10}})
}

// RiskVolatility 近期大幅震荡，封顶 10；两窗口取更差者。
func RiskVolatility(vol10d, vol20d any) float64 {
	bands := []bandStep{{0.03, 0}, {0.05, 3}, {0.07, 6}, {0.09, 8}, {inf, 10}}
	a := pen(vol10d, bands)
	if vol20d == nil {
		return a
	}
	return math.Max(a, pen(vol20d, bands))
}

// RiskWeakness 近期明显走弱，封顶 5。
func RiskWeakness(ret5d any) float64 {
	v := finite(ret5d)
	if v == nil {
		return 0
	}
	switch {
	case *v <= -0.15:
		return 5
	case *v <= -0.10:
		return 3
	case *v <= -0.05:
		return 1
	default:
		return 0
	}
}

const neutralFill = 0.5

var (
	dimKeysSignal  = []string{"gap", "vol_vs5", "amount_ffmv", "amount_liq", "gap_chg", "industry"}
	dimKeysHistory = []string{"trend_3_5", "trend_10", "excess_5d", "ma_pos"}
	signalWeights  = map[string]float64{
		"gap": 15, "vol_vs5": 10, "amount_ffmv": 15, "amount_liq": 5,
		"gap_chg": 5, "industry": 10,
	}
	historyWeights = map[string]float64{
		"trend_3_5": 15, "trend_10": 10, "excess_5d": 10, "ma_pos": 5,
	}
)

func frac(score *float64, maxScore float64) *float64 {
	if score == nil || maxScore <= 0 {
		return nil
	}
	v := *score / maxScore
	v = math.Max(0, math.Min(1, v))
	return &v
}

func usedVolVs5(item map[string]any) *float64 {
	if shr := item["vol_vs5_shrunk"]; shr != nil {
		return finite(shr)
	}
	prior := any(1.0)
	if p, ok := item["vol_vs5_prior"]; ok && p != nil {
		prior = p
	}
	return ShrinkVolVs5(item["vol_vs5"], item["vol_vs5_n"], prior, 2.0)
}

func dimFractions(item map[string]any) (map[string]*float64, map[string]*float64) {
	code := toString(item["code"])
	lp := 0.0
	if v := itemFloat(item, "limit_pct"); v != nil && *v != 0 {
		lp = *v
	} else {
		lp = LimitPctOf(code)
	}
	gapRaw := itemFloat(item, "gap_pct")
	var strengthGap *float64
	if v := itemFloat(item, "industry_gap_pct"); v != nil {
		strengthGap = v
	} else {
		strengthGap = itemFloat(item, "board_gap_pct")
	}

	sig := map[string]*float64{
		"gap":         frac(ScoreGap(gapRaw, &lp), 20),
		"vol_vs5":     frac(ScoreVolVs5(usedVolVs5(item)), 20),
		"amount_ffmv": frac(ScoreAmountFFMV(itemFloat(item, "amount_ffmv_pct")), 20),
		"amount_liq":  frac(ScoreAmountLiq(itemFloat(item, "amount")), 5),
		"gap_chg":     frac(ScoreGapChg(itemFloat(item, "gap_chg_pp")), 10),
		"industry":    frac(ScoreBoardGap(strengthGap), 10),
	}
	hist := map[string]*float64{
		"trend_3_5": frac(ScoreTrend35(itemFloat(item, "ret_3d"), itemFloat(item, "ret_5d")), 15),
		"trend_10":  frac(ScoreTrend10(itemFloat(item, "ret_10d")), 10),
		"excess_5d": frac(ScoreExcess(itemFloat(item, "excess_ret_5d")), 10),
		"ma_pos":    frac(ScoreMAPos(itemFloat(item, "close_vs_ma5"), itemFloat(item, "dist_20d_high")), 5),
	}
	return sig, hist
}

// ConsensusOverheat 「一致过热」标记。
func ConsensusOverheat(item map[string]any, overheatPen float64) (bool, []string) {
	code := toString(item["code"])
	lp := 0.0
	if v := itemFloat(item, "limit_pct"); v != nil && *v != 0 {
		lp = *v
	} else {
		lp = LimitPctOf(code)
	}
	gap := itemFloat(item, "gap_pct")
	var gapNorm *float64
	if gap != nil && lp != 0 {
		v := numutil.Round(*gap*10/lp, 2)
		gapNorm = &v
	}
	r5, r20 := itemFloat(item, "ret_5d"), itemFloat(item, "ret_20d")

	var streak *int
	if item["limit_up_streak"] != nil {
		if f := finite(item["limit_up_streak"]); f != nil {
			n := int(*f)
			streak = &n
		}
	}
	reasons := make([]string, 0)
	if r5 != nil && *r5 >= 0.15 {
		reasons = append(reasons, "5日涨幅≥15%")
	}
	if r20 != nil && *r20 >= 0.35 {
		reasons = append(reasons, "20日涨幅≥35%")
	}
	if streak != nil && *streak >= 3 {
		reasons = append(reasons, "连板≥3")
	}
	if overheatPen >= 9 {
		reasons = append(reasons, "过热扣分≥9")
	}
	flag := len(reasons) > 0 && gapNorm != nil && *gapNorm >= 2.0
	if !flag && r5 != nil && *r5 >= 0.25 && gapNorm != nil && *gapNorm >= 1.0 {
		flag = true
		reasons = append(reasons, "5日涨幅≥25%且高开≥1%")
	}
	if !flag && overheatPen >= 9 && gapNorm != nil && *gapNorm >= 1.5 {
		flag = true
		reasons = append(reasons, "过热且高开≥1.5%")
	}
	return flag, reasons
}

// AQSV2 计算单票 AQS v2。
func AQSV2(item map[string]any, priors map[string]float64, neutral float64) map[string]any {
	sig, hist := dimFractions(item)
	return AQSV2WithFractions(item, priors, neutral, sig, hist)
}

// AQSV2WithFractions 使用已算好的维度得分率，避免批量评分时重复计算。
func AQSV2WithFractions(item map[string]any, priors map[string]float64, neutral float64,
	sigFrac, histFrac map[string]*float64) map[string]any {
	if priors == nil {
		priors = map[string]float64{}
	}
	code := toString(item["code"])
	lp := 0.0
	if v := itemFloat(item, "limit_pct"); v != nil && *v != 0 {
		lp = *v
	} else {
		lp = LimitPctOf(code)
	}

	signalObs, signalFill, sObsMax := 0.0, 0.0, 0.0
	missing := make([]string, 0)
	for _, key := range dimKeysSignal {
		weight := signalWeights[key]
		fv := sigFrac[key]
		if fv == nil {
			prior := neutral
			if p, ok := priors[key]; ok {
				prior = p
			}
			signalFill += weight * prior
			missing = append(missing, key)
		} else {
			signalObs += *fv * weight
			sObsMax += weight
		}
	}

	historyObs, historyFill, hObsMax := 0.0, 0.0, 0.0
	for _, key := range dimKeysHistory {
		weight := historyWeights[key]
		fv := histFrac[key]
		if fv == nil {
			prior := neutral
			if p, ok := priors[key]; ok {
				prior = p
			}
			historyFill += weight * prior
			missing = append(missing, key)
		} else {
			historyObs += *fv * weight
			hObsMax += weight
		}
	}

	r5, r10, r20 := item["ret_5d"], item["ret_10d"], item["ret_20d"]
	vol10, vol20 := item["volatility_10d"], item["volatility_20d"]
	streak := item["limit_up_streak"]
	oh := RiskOverheat(r5, r10, r20)
	lu := RiskLimitUp(streak)
	vo := RiskVolatility(vol10, vol20)
	wk := RiskWeakness(r5)
	risk := numutil.Round(math.Min(40, oh+lu+vo+wk), 2)

	riskCovWeight := 0.0
	if finite(r5) != nil || finite(r10) != nil || finite(r20) != nil {
		riskCovWeight += 15
	}
	if finite(streak) != nil {
		riskCovWeight += 10
	}
	if finite(vol10) != nil || finite(vol20) != nil {
		riskCovWeight += 10
	}
	if finite(r5) != nil {
		riskCovWeight += 5
	}
	riskCoverage := numutil.Round(riskCovWeight/40, 4)

	sigScored := signalObs + signalFill
	histScored := historyObs + historyFill
	raw := numutil.Round(math.Max(0, sigScored+histScored-risk), 2)
	score := raw

	observedWeight := sObsMax + hObsMax
	coverage := numutil.Round(observedWeight/100, 4)
	rankable := observedWeight >= 80 && riskCoverage >= 0.75

	amount := finite(item["amount"])
	liqOK := amount != nil && *amount >= 2e6
	preClose := item["pre_close"]
	var priceRaw any
	if item["price"] != nil {
		priceRaw = item["price"]
	} else {
		priceRaw = item["open"]
	}
	price := finite(priceRaw)
	limitPrice := LimitUpPriceOf(preClose, code)
	openLimitUp := limitPrice != nil && price != nil && *price >= *limitPrice-0.001
	st := IsSTName(item["name"])
	tradable := liqOK && price != nil && *price > 0 && !st && !openLimitUp
	overheat, overheatReasons := ConsensusOverheat(item, oh)
	candidate := rankable && tradable && !overheat

	blockers := make([]string, 0)
	if observedWeight < 80 {
		blockers = append(blockers, "正向覆盖不足("+itoa(int(observedWeight))+"/100)")
	}
	if riskCoverage < 0.75 {
		blockers = append(blockers, "风险维度缺失("+itoa(int(riskCoverage*100))+"%)")
	}
	if !liqOK {
		blockers = append(blockers, "竞价额<200万")
	}
	if st {
		blockers = append(blockers, "ST")
	}
	if openLimitUp {
		blockers = append(blockers, "竞价涨停开")
	}
	if overheat {
		blockers = append(blockers, "一致过热")
	}
	if !tradable {
		blockers = append(blockers, "不可成交条件")
	}

	volShrunk := usedVolVs5(item)
	var gapNorm any
	if gap := itemFloat(item, "gap_pct"); gap != nil && lp != 0 {
		gapNorm = numutil.Round(*gap*10/lp, 4)
	}

	n := item["vol_vs5_n"]
	lowConf := false
	if f := finite(n); f != nil && *f < 3 {
		lowConf = true
	}

	return map[string]any{
		"aqs_score":              score,
		"aqs_score_raw":          raw,
		"aqs_signal":             numutil.Round(signalObs, 2),
		"aqs_signal_max":         sObsMax,
		"aqs_signal_filled":      numutil.Round(signalFill, 2),
		"aqs_signal_scored":      numutil.Round(sigScored, 2),
		"aqs_history":            numutil.Round(historyObs, 2),
		"aqs_history_max":        hObsMax,
		"aqs_history_filled":     numutil.Round(historyFill, 2),
		"aqs_history_scored":     numutil.Round(histScored, 2),
		"aqs_risk":               risk,
		"aqs_risk_overheat":      numutil.Round(oh, 2),
		"aqs_risk_limitup":       numutil.Round(lu, 2),
		"aqs_risk_volatility":    numutil.Round(vo, 2),
		"aqs_risk_weakness":      numutil.Round(wk, 2),
		"aqs_max":                observedWeight,
		"aqs_coverage":           coverage,
		"aqs_filled_weight":      numutil.Round(100-observedWeight, 2),
		"aqs_neutral_fill":       numutil.Round(signalFill+historyFill, 2),
		"aqs_missing_dims":       missing,
		"aqs_risk_coverage":      riskCoverage,
		"aqs_rankable":           rankable,
		"aqs_liquidity_ok":       liqOK,
		"aqs_limit_pct":          lp,
		"aqs_limit_price":        ptrAny(limitPrice),
		"aqs_open_limit_up":      openLimitUp,
		"aqs_st":                 st,
		"aqs_tradable":           tradable,
		"aqs_overheat_consensus": overheat,
		"aqs_overheat_reasons":   overheatReasons,
		"aqs_candidate":          candidate,
		"aqs_candidate_blockers": blockers,
		"vol_vs5_n":              item["vol_vs5_n"],
		"vol_vs5_shrunk":         ptrAny(volShrunk),
		"vol_vs5_low_conf":       lowConf,
		"gap_norm_pct":           gapNorm,
	}
}

// AQSV2Batch 横截面批量评分：先验中位数 + 同分位/十档/排名。
func AQSV2Batch(items []map[string]any, neutral float64) []map[string]any {
	if len(items) == 0 {
		return items
	}

	boardVals := make(map[string][]float64)
	for _, it := range items {
		v := finite(it["vol_vs5"])
		n := finite(it["vol_vs5_n"])
		if v != nil && n != nil && *n >= 3 {
			b := boardOf(toString(it["code"]))
			boardVals[b] = append(boardVals[b], *v)
		}
	}
	boardPrior := make(map[string]float64)
	allVals := make([]float64, 0)
	for b, vs := range boardVals {
		if med := medianOf(vs); med != nil {
			boardPrior[b] = *med
		}
		allVals = append(allVals, vs...)
	}
	globalPrior := 1.0
	if med := medianOf(allVals); med != nil {
		globalPrior = *med
	}
	for _, it := range items {
		if it["vol_vs5_prior"] == nil {
			b := boardOf(toString(it["code"]))
			prior := globalPrior
			if p, ok := boardPrior[b]; ok {
				prior = p
			}
			it["vol_vs5_prior"] = numutil.Round(prior, 4)
		}
		it["vol_vs5_shrunk"] = ptrAny(usedVolVs5(it))
	}

	fractions := make([][2]map[string]*float64, len(items))
	samples := make(map[string][]float64)
	for _, k := range dimKeysSignal {
		samples[k] = nil
	}
	for _, k := range dimKeysHistory {
		samples[k] = nil
	}
	for i, it := range items {
		sig, hist := dimFractions(it)
		fractions[i] = [2]map[string]*float64{sig, hist}
		for _, k := range dimKeysSignal {
			if sig[k] != nil {
				samples[k] = append(samples[k], *sig[k])
			}
		}
		for _, k := range dimKeysHistory {
			if hist[k] != nil {
				samples[k] = append(samples[k], *hist[k])
			}
		}
	}
	priors := make(map[string]float64)
	for k, xs := range samples {
		if len(xs) >= 3 {
			if med := medianOf(xs); med != nil {
				priors[k] = numutil.Round(*med, 4)
			}
		} else {
			priors[k] = neutral
		}
	}

	for i, it := range items {
		for k, v := range AQSV2WithFractions(it, priors, neutral, fractions[i][0], fractions[i][1]) {
			it[k] = v
		}
	}

	ranked := make([]map[string]any, 0)
	for _, it := range items {
		if b, _ := it["aqs_rankable"].(bool); b && it["aqs_score"] != nil {
			ranked = append(ranked, it)
		}
	}
	n := len(ranked)
	if n > 0 {
		vals := make([]float64, 0, n)
		for _, it := range ranked {
			vals = append(vals, it["aqs_score"].(float64))
		}
		sort.Float64s(vals)
		for _, it := range items {
			if b, _ := it["aqs_rankable"].(bool); !b || it["aqs_score"] == nil {
				it["aqs_pct"], it["aqs_decile"], it["aqs_rank"] = nil, nil, nil
				continue
			}
			v := it["aqs_score"].(float64)
			less, eq := 0, 0
			for _, x := range vals {
				if x < v {
					less++
				} else if x == v {
					eq++
				}
			}
			pct := (float64(less) + 0.5*float64(eq)) / float64(n) * 100
			decile := int(math.Floor(pct/10)) + 1
			if decile < 1 {
				decile = 1
			}
			if decile > 10 {
				decile = 10
			}
			rank := 1
			for _, x := range vals {
				if x > v {
					rank++
				}
			}
			it["aqs_pct"] = numutil.Round(pct, 2)
			it["aqs_decile"] = decile
			it["aqs_rank"] = rank
		}
	} else {
		for _, it := range items {
			it["aqs_pct"], it["aqs_decile"], it["aqs_rank"] = nil, nil, nil
		}
	}
	return items
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
