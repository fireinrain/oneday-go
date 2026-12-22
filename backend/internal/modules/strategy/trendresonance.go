package strategy

import (
	"context"
	"sort"
	"strings"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	sbase "github.com/fireinrain/fight-for-stock/backend/internal/strategy"
)

const trendResonanceName = "trend-resonance"

// TrendResonance 是趋势共振选股策略（Minervini SEPA 思想的 A 股适配）。
type TrendResonance struct {
	store *store.Store
}

// NewTrendResonance 创建策略。
func NewTrendResonance(st *store.Store) *TrendResonance { return &TrendResonance{store: st} }

// Name 实现 sbase.Strategy。
func (m *TrendResonance) Name() string { return trendResonanceName }

// Run 生成趋势共振信号。
func (m *TrendResonance) Run(ctx context.Context, from, to string, params map[string]any) ([]sbase.Signal, error) {
	minAmount := sbase.ParamFloat(params, "min_amount", 100_000_000)
	topN := sbase.ParamInt(params, "top_n", 30)
	lookback := sbase.ParamInt(params, "lookback", 250)

	allDates, err := m.store.PoolDates(ctx)
	if err != nil {
		return nil, err
	}
	dates := make([]string, 0, len(allDates))
	for _, d := range allDates {
		if from <= d && d <= to {
			dates = append(dates, d)
		}
	}
	if len(dates) == 0 {
		return []sbase.Signal{}, nil
	}

	signals := make([]sbase.Signal, 0)
	for _, d := range dates {
		candMap, err := m.candidatePool(ctx, d, minAmount)
		if err != nil {
			return nil, err
		}
		if len(candMap) == 0 {
			continue
		}
		candidates := make([]string, 0, len(candMap))
		for code := range candMap {
			candidates = append(candidates, code)
		}
		sort.Strings(candidates)

		longWin := lookbackStart(d, allDates, lookback)
		shortWin := lookbackStart(d, allDates, min(lookback, 30))
		kLong, err := m.store.KlineSeriesMany(ctx, candidates, longWin, d)
		if err != nil {
			return nil, err
		}

		// 第一轮：20 日涨幅（RS 排名用）。
		pct20 := make([]codePct, 0, len(candidates))
		for _, code := range candidates {
			kl := kLong[code]
			if len(kl) < 21 {
				pct20 = append(pct20, codePct{code, nil})
				continue
			}
			nShort := 0
			for _, r := range kl {
				if dbval.String(r, "date") >= shortWin {
					nShort++
				}
			}
			var v *float64
			if nShort >= 21 {
				v = pctOf(kl, 20)
			}
			pct20 = append(pct20, codePct{code, v})
		}

		returns := make([]float64, 0, len(pct20))
		for _, cp := range pct20 {
			if cp.pct != nil {
				returns = append(returns, *cp.pct)
			}
		}
		sort.Sort(sort.Reverse(sort.Float64Slice(returns)))
		idxCut := max(1, int(float64(len(returns))*0.3))
		rsThreshold := -99.0
		if idxCut <= len(returns) {
			rsThreshold = returns[idxCut-1]
		}

		for _, code := range candidates {
			klines := kLong[code]
			if len(klines) < 60 {
				continue
			}
			ind := computeIndicators(klines)
			if !trendPass(ind, pct20, code, rsThreshold) {
				continue
			}
			trendBonus := trendScore(ind, klines)
			mode, base, ok := detectSignal(ind, klines)
			if !ok {
				continue
			}
			score := numutil.Round(minFloat(100, base+trendBonus), 1)

			var ma50, ma120, ma250, volRatio, dif, dea any
			if v := ind["ma50"].(*float64); v != nil && *v != 0 {
				ma50 = numutil.Round(*v, 2)
			}
			if v := ind["ma120"].(*float64); v != nil && *v != 0 {
				ma120 = numutil.Round(*v, 2)
			}
			if v := ind["ma250"].(*float64); v != nil && *v != 0 {
				ma250 = numutil.Round(*v, 2)
			}
			if v := ind["vol_ratio"].(*float64); v != nil && *v != 0 {
				volRatio = numutil.Round(*v, 2)
			}
			if v := ind["macd_dif"].(*float64); v != nil {
				dif = numutil.Round(*v, 4)
			}
			if v := ind["macd_dea"].(*float64); v != nil {
				dea = numutil.Round(*v, 4)
			}

			signals = append(signals, sbase.Signal{
				Date: d, Code: code, Name: candMap[code], Strategy: trendResonanceName,
				Mode: mode, Price: kfloat(klines[len(klines)-1], "close"), Score: score,
				Tradeable: true,
				MetaJSON: sbase.PackMeta(map[string]any{
					"trend_bonus":   numutil.Round(trendBonus, 1),
					"ma50":          ma50,
					"ma120":         ma120,
					"ma250":         ma250,
					"pct_from_high": numutil.Round(ind["pct_from_high"].(float64), 2),
					"vol_ratio":     volRatio,
					"macd_dif":      dif,
					"macd_dea":      dea,
				}),
			})
		}
	}
	return truncateSignals(signals, topN, len(dates)), nil
}

func (m *TrendResonance) candidatePool(ctx context.Context, d string, minAmount float64) (map[string]string, error) {
	cand := make(map[string]string)

	snaps, err := m.store.MarketSnapshot(ctx, d)
	if err != nil {
		return nil, err
	}
	for _, x := range snaps {
		name := ""
		if v, ok := x["name"].(string); ok {
			name = v
		}
		upper := upperTrim(name)
		if hasPrefixAnyStr(upper, "ST", "*ST") {
			continue
		}
		code := dbval.String(x, "code")
		if code != "" && sbase.IsAShare(code) {
			cand[code] = name
		}
	}

	pool, err := m.store.GetPool(ctx, store.PoolLimitUp, d, d)
	if err != nil {
		return nil, err
	}
	for _, x := range pool {
		code := dbval.String(x, "code")
		name := ""
		if v, ok := x["name"].(string); ok {
			name = v
		}
		upper := upperTrim(name)
		if code == "" || hasPrefixAnyStr(upper, "ST", "*ST") || !sbase.IsAShare(code) {
			continue
		}
		if _, ok := cand[code]; !ok {
			cand[code] = name
		}
	}

	codes, err := m.store.KlineCodesByAmount(ctx, d, minAmount)
	if err != nil {
		return nil, err
	}
	for _, code := range codes {
		if _, ok := cand[code]; !ok {
			cand[code] = ""
		}
	}

	missing := make([]string, 0)
	for code, name := range cand {
		if name == "" {
			missing = append(missing, code)
		}
	}
	if len(missing) > 0 {
		names, err := m.store.StockNames(ctx)
		if err == nil {
			for _, code := range missing {
				if n := names[code]; n != "" {
					cand[code] = n
				}
			}
		}
	}
	return cand, nil
}

func lookbackStart(d string, dates []string, lookback int) string {
	i := indexOf(dates, d)
	if i < 0 {
		return d
	}
	return dates[max(0, i-lookback+1)]
}

func sma(vals []float64, n int) *float64 {
	if len(vals) < n || n <= 0 {
		return nil
	}
	sum := 0.0
	for _, v := range vals[len(vals)-n:] {
		sum += v
	}
	v := sum / float64(n)
	return &v
}

func emaSeries(vals []float64, n int) []float64 {
	if len(vals) < n || n <= 0 {
		return make([]float64, len(vals))
	}
	k := 2.0 / float64(n+1)
	series := make([]float64, len(vals))
	sum := 0.0
	for _, v := range vals[:n] {
		sum += v
	}
	series[n-1] = sum / float64(n)
	for i := n; i < len(vals); i++ {
		series[i] = vals[i]*k + series[i-1]*(1-k)
	}
	return series
}

func pctOf(klines []map[string]any, lookback int) *float64 {
	if len(klines) <= lookback {
		return nil
	}
	prev := kfloat(klines[len(klines)-lookback-1], "close")
	cur := kfloat(klines[len(klines)-1], "close")
	if prev <= 0 {
		return nil
	}
	v := numutil.Round((cur/prev-1)*100, 2)
	return &v
}

func computeIndicators(klines []map[string]any) map[string]any {
	closes := make([]float64, 0, len(klines))
	volumes := make([]float64, 0, len(klines))
	highs := make([]float64, 0, len(klines))
	for _, r := range klines {
		closes = append(closes, kfloat(r, "close"))
		volumes = append(volumes, kfloat(r, "volume"))
		highs = append(highs, kfloat(r, "high"))
	}
	n := len(closes)

	ma5, ma10, ma20 := sma(closes, 5), sma(closes, 10), sma(closes, 20)
	var ma50, ma120, ma250 *float64
	if n >= 50 {
		ma50 = sma(closes, 50)
	}
	if n >= 120 {
		ma120 = sma(closes, 120)
	}
	if n >= 250 {
		ma250 = sma(closes, 250)
	}

	volWindow := volumes
	if len(volumes) > 1 {
		start := len(volumes) - 21
		if start < 0 {
			start = 0
		}
		volWindow = volumes[start : len(volumes)-1]
	}
	avgVol20 := sma(volWindow, min(20, n-1))
	var volRatio *float64
	if avgVol20 != nil && *avgVol20 > 0 {
		v := numutil.Round(volumes[len(volumes)-1]/(*avgVol20), 2)
		volRatio = &v
	}

	lookbackLen := min(120, n)
	high120 := 0.0
	for _, v := range highs[len(highs)-lookbackLen:] {
		if v > high120 {
			high120 = v
		}
	}
	pctFromHigh := 0.0
	if high120 > 0 {
		pctFromHigh = numutil.Round((closes[len(closes)-1]/high120-1)*100, 2)
	}

	ma120Vals := make([]float64, 0)
	if n >= 135 {
		for i := 119; i < n; i++ {
			if v := sma(closes[i-119:i+1], 120); v != nil {
				ma120Vals = append(ma120Vals, *v)
			}
		}
	}
	var ma120Slope *float64
	if len(ma120Vals) >= 15 && ma120Vals[len(ma120Vals)-15] > 0 {
		v := numutil.Round((ma120Vals[len(ma120Vals)-1]/ma120Vals[len(ma120Vals)-15]-1)*100, 2)
		ma120Slope = &v
	}
	ma120Up := 0
	low := len(ma120Vals) - 16
	if low < -1 {
		low = -1
	}
	for i := len(ma120Vals) - 1; i > low; i-- {
		if i > 0 && ma120Vals[i] != 0 && ma120Vals[i-1] != 0 && ma120Vals[i] >= ma120Vals[i-1] {
			ma120Up++
		} else {
			break
		}
	}

	ema12 := emaSeries(closes, 12)
	ema26 := emaSeries(closes, 26)
	difSeries := make([]float64, 0, n)
	for i := 25; i < n; i++ {
		difSeries = append(difSeries, ema12[i]-ema26[i])
	}
	var deaSeries []float64
	if len(difSeries) >= 9 {
		deaSeries = emaSeries(difSeries, 9)
	}

	var macdDif, macdDea, macdHist, macdDifPrev, macdDeaPrev, macdHistPrev *float64
	if len(difSeries) > 0 {
		v := difSeries[len(difSeries)-1]
		macdDif = &v
	}
	if len(deaSeries) > 0 {
		v := deaSeries[len(deaSeries)-1]
		macdDea = &v
	}
	if macdDif != nil && macdDea != nil {
		v := numutil.Round(2*(*macdDif-*macdDea), 4)
		macdHist = &v
	}
	if len(difSeries) >= 2 {
		v := difSeries[len(difSeries)-2]
		macdDifPrev = &v
	}
	if len(deaSeries) >= 2 {
		v := deaSeries[len(deaSeries)-2]
		macdDeaPrev = &v
	}
	if macdDifPrev != nil && macdDeaPrev != nil {
		v := numutil.Round(2*(*macdDifPrev-*macdDeaPrev), 4)
		macdHistPrev = &v
	}

	pctToday := 0.0
	if n >= 2 && closes[n-2] != 0 {
		pctToday = numutil.Round((closes[n-1]/closes[n-2]-1)*100, 2)
	}
	isRed := true
	if open, ok := klines[n-1]["open"].(float64); ok {
		isRed = closes[n-1] >= open
	}

	return map[string]any{
		"ma5": ma5, "ma10": ma10, "ma20": ma20,
		"ma50": ma50, "ma120": ma120, "ma250": ma250,
		"vol_ratio": volRatio,
		"high120":   high120, "pct_from_high": pctFromHigh,
		"ma120_slope": ma120Slope, "ma120_up": ma120Up,
		"macd_dif": macdDif, "macd_dea": macdDea, "macd_hist": macdHist,
		"macd_dif_prev": macdDifPrev, "macd_dea_prev": macdDeaPrev, "macd_hist_prev": macdHistPrev,
		"pct_today": pctToday, "is_red": isRed, "close": closes[n-1],
	}
}

type codePct struct {
	code string
	pct  *float64
}

func trendPass(ind map[string]any, pct20 []codePct, code string, rsThreshold float64) bool {
	c := ind["close"].(float64)
	ma50, ma120, ma250 := ind["ma50"].(*float64), ind["ma120"].(*float64), ind["ma250"].(*float64)
	if ma50 == nil || ma120 == nil || ma250 == nil ||
		*ma50 == 0 || *ma120 == 0 || *ma250 == 0 {
		return false
	}
	if !(c > *ma50 && c > *ma120 && c > *ma250) {
		return false
	}
	if !(*ma50 > *ma120 && *ma50 > *ma250) {
		return false
	}
	if !(*ma120 > *ma250) {
		return false
	}
	if ind["ma120_up"].(int) < 15 {
		return false
	}
	if ind["pct_from_high"].(float64) < -25 {
		return false
	}
	var v *float64
	for _, cp := range pct20 {
		if cp.code == code {
			v = cp.pct
			break
		}
	}
	if v == nil || *v < rsThreshold {
		return false
	}
	vr := ind["vol_ratio"].(*float64)
	if vr == nil || *vr < 1.0 {
		return false
	}
	return true
}

func trendScore(ind map[string]any, klines []map[string]any) float64 {
	score := 0.0
	closes := make([]float64, 0, len(klines))
	for _, r := range klines {
		closes = append(closes, kfloat(r, "close"))
	}
	n := len(closes)

	if n >= 55 {
		ma50Ago := sma(closes[len(closes)-55:len(closes)-5], 50)
		ma50Now := ind["ma50"].(*float64)
		if ma50Ago != nil && ma50Now != nil && *ma50Ago > 0 {
			slope := (*ma50Now/(*ma50Ago) - 1) * 100
			if slope > 0.3 {
				score += 5
			} else if slope > 0 {
				score += 3
			}
		}
	}

	if ma20 := ind["ma20"].(*float64); ma20 != nil && *ma20 > 0 {
		dist := (ind["close"].(float64)/(*ma20) - 1) * 100
		switch {
		case dist >= 0 && dist <= 5:
			score += 4
		case dist > 5 && dist <= 10:
			score += 2
		case dist < 0:
			score += 1
		}
	}

	ph := ind["pct_from_high"].(float64)
	if ph >= -10 && ph <= 0 {
		score += 4
	} else if ph >= -25 && ph < -10 {
		score += 2
	}
	if vr := ind["vol_ratio"].(*float64); vr != nil && *vr >= 1.5 {
		score += 2
	}
	return minFloat(15, score)
}

func detectSignal(ind map[string]any, klines []map[string]any) (string, float64, bool) {
	type sig struct {
		mode  string
		score float64
	}
	sigs := make([]sig, 0, 5)
	if m, sc, ok := checkMACDGolden(ind); ok {
		sigs = append(sigs, sig{m, sc})
	}
	if m, sc, ok := checkMAConsolidation(ind); ok {
		sigs = append(sigs, sig{m, sc})
	}
	if m, sc, ok := checkPullbackMA20(ind); ok {
		sigs = append(sigs, sig{m, sc})
	}
	if m, sc, ok := checkShrinkEnd(ind, klines); ok {
		sigs = append(sigs, sig{m, sc})
	}
	sigs = append(sigs, sig{"趋势确认(观察)", 60})
	if len(sigs) == 0 {
		return "", 0, false
	}
	best := sigs[0]
	for _, x := range sigs[1:] {
		if x.score > best.score {
			best = x
		}
	}
	return best.mode, best.score, true
}

func checkMACDGolden(ind map[string]any) (string, float64, bool) {
	dif, dea := ind["macd_dif"].(*float64), ind["macd_dea"].(*float64)
	difPrev, deaPrev := ind["macd_dif_prev"].(*float64), ind["macd_dea_prev"].(*float64)
	if dif == nil || dea == nil || difPrev == nil || deaPrev == nil {
		return "", 0, false
	}
	if *difPrev <= *deaPrev && *dif > *dea {
		if *dif > 0 {
			return "MACD零轴上金叉", 78, true
		}
		return "MACD金叉(零轴下)", 70, true
	}
	return "", 0, false
}

func checkMAConsolidation(ind map[string]any) (string, float64, bool) {
	ma5, ma10, ma20 := ind["ma5"].(*float64), ind["ma10"].(*float64), ind["ma20"].(*float64)
	if ma5 == nil || ma10 == nil || ma20 == nil {
		return "", 0, false
	}
	top := maxFloat(maxFloat(*ma5, *ma10), *ma20)
	bottom := minFloat(minFloat(*ma5, *ma10), *ma20)
	if bottom <= 0 || top/bottom-1 > 0.02 {
		return "", 0, false
	}
	if ind["close"].(float64) > top && ind["is_red"].(bool) {
		return "均线粘合突破", 76, true
	}
	return "", 0, false
}

func checkPullbackMA20(ind map[string]any) (string, float64, bool) {
	ma20 := ind["ma20"].(*float64)
	if ma20 == nil || *ma20 <= 0 {
		return "", 0, false
	}
	dist := (ind["close"].(float64)/(*ma20) - 1) * 100
	if dist >= 0 && dist < 3 && ind["is_red"].(bool) {
		return "回踩20均线企稳", 80, true
	}
	return "", 0, false
}

func checkShrinkEnd(ind map[string]any, klines []map[string]any) (string, float64, bool) {
	n := len(klines)
	if n < 4 {
		return "", 0, false
	}
	hasDrop := false
	for i := -3; i < 0; i++ {
		if -i > n {
			continue
		}
		idx := n + i
		if idx-1 < 0 || idx < 0 {
			continue
		}
		prevC := kfloat(klines[idx-1], "close")
		curC := kfloat(klines[idx], "close")
		if prevC > 0 && (curC/prevC-1)*100 < -2 {
			hasDrop = true
			break
		}
	}
	if !hasDrop {
		return "", 0, false
	}
	if ind["pct_today"].(float64) < 1 {
		return "", 0, false
	}
	vr := ind["vol_ratio"].(*float64)
	if vr == nil || *vr < 0.8 {
		return "", 0, false
	}
	return "缩量回调结束", 74, true
}

func upperTrim(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func hasPrefixAnyStr(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
