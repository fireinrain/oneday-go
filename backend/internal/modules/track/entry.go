package track

import (
	"fmt"
	"math"
	"sort"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/marketcycle"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
)

// ClassifyCycle 情绪周期定位（委托共享实现）。
func ClassifyCycle(zt, dn int, sealRate float64, maxHeight int, amountChg *float64) string {
	return marketcycle.Classify(zt, dn, sealRate, maxHeight, amountChg)
}

// CheckDistribution 连续 3 天放量下跌 → 派发。
func CheckDistribution(rows []map[string]any) bool {
	if len(rows) < 3 {
		return false
	}
	for _, r := range rows[len(rows)-3:] {
		if rowF(r, "vol_ratio", 0) < 1.0 {
			return false
		}
		if rowF(r, "pull_pct", 0) >= 0 {
			return false
		}
	}
	return true
}

// checkShrinkSequence 最近 lookback 天是否持续缩量。
func checkShrinkSequence(rows []map[string]any, lookback int) bool {
	if len(rows) < lookback {
		return false
	}
	for _, r := range rows[len(rows)-lookback:] {
		if rowF(r, "vol_ratio", 1) > VolShrink+0.1 {
			return false
		}
	}
	return true
}

// checkStapleSequence 最近 lookback 天中至少 lookback-1 天企稳。
func checkStapleSequence(rows []map[string]any, lookback int) bool {
	if len(rows) < lookback {
		return false
	}
	count := 0
	for _, r := range rows[len(rows)-lookback:] {
		if rowTruthy(r, "is_staple") {
			count++
		}
	}
	return count >= lookback-1
}

// DetectEntry 汇总四种入场信号，取最高分。
func DetectEntry(rows []map[string]any, track map[string]any, ma5Map map[string]float64, env string, sectorMomentum float64) map[string]any {
	candidates := make([]map[string]any, 0, 4)
	if env == "主升" || env == "发酵" {
		if sig := entryShrinkStaple(rows, track, sectorMomentum); sig != nil {
			candidates = append(candidates, sig)
		}
		if sig := entryReversalMA5(rows, track, ma5Map, sectorMomentum); sig != nil {
			candidates = append(candidates, sig)
		}
	}
	if sig := entryFibWindow(rows, track, sectorMomentum); sig != nil {
		candidates = append(candidates, sig)
	}
	if env != "退潮" {
		if sig := entryBreakRewrap(rows, track, sectorMomentum); sig != nil {
			candidates = append(candidates, sig)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return dbval.OrZero(dbval.AsFloat(candidates[i]["score"])) >
			dbval.OrZero(dbval.AsFloat(candidates[j]["score"]))
	})
	return candidates[0]
}

func entryShrinkStaple(rows []map[string]any, track map[string]any, sectorMomentum float64) map[string]any {
	last := rows[len(rows)-1]
	dayIdx := dbval.Int(last, "day_index")
	if dayIdx < 2 || dayIdx > 8 {
		return nil
	}
	if rowF(last, "vol_ratio", 0) > VolShrink {
		return nil
	}
	avgVR := firstTruthy(rowValue(track, "avg_vol_ratio"), rowF(last, "vol_ratio", 1))
	if avgVR > AvgVolThreshold {
		return nil
	}
	if sup := dbval.String(last, "above_support"); sup == "broken" || sup == "low" {
		return nil
	}
	if !rowTruthy(last, "is_staple") {
		return nil
	}
	if !checkShrinkSequence(rows, 2) {
		return nil
	}

	score := 50.0
	shrink := math.Max(0, VolShrink-rowF(last, "vol_ratio", 0))
	score += math.Min(18, numutil.Round(shrink*60, 0))
	pull := math.Abs(rowF(last, "pull_pct", 0))
	switch {
	case pull >= 3 && pull <= 8:
		score += 10
	case pull >= 1 && pull < 3:
		score += 5
	}
	if ls := rowF(last, "lower_shadow", 0); ls >= 0.4 {
		score += 15
	} else if ls >= 0.2 {
		score += 8
	}
	switch bc := dbval.Int(track, "zt_break_count"); bc {
	case 0:
		score += 8
	case 1:
		score += 4
	}
	if checkShrinkSequence(rows, 3) {
		score += 6
	}
	if checkStapleSequence(rows, 2) {
		score += 5
	}
	score += numutil.Round(sectorMomentum*8, 1)
	score = math.Min(100, numutil.Round(score, 0))

	stop := trackValueOr(track, "support_low", last["low"])
	return map[string]any{
		"signal": "缩量回踩企稳", "score": score, "price": last["close"],
		"stop": stop, "confirm": "次日不破今日最低价可入场",
	}
}

func entryReversalMA5(rows []map[string]any, track map[string]any, ma5Map map[string]float64, sectorMomentum float64) map[string]any {
	if len(rows) < 3 {
		return nil
	}
	last, prev := rows[len(rows)-1], rows[len(rows)-2]
	if !rowTruthy(last, "above_ma5") {
		return nil
	}
	fellBelow := false
	for _, r := range rows[:len(rows)-1] {
		if !rowTruthy(r, "above_ma5") {
			fellBelow = true
			break
		}
	}
	if !fellBelow {
		return nil
	}
	if rowF(last, "close", 0) < trackFloat(track, "support_open") {
		return nil
	}
	vr, prevVR := rowF(last, "vol_ratio", 0), rowF(prev, "vol_ratio", 0)
	if prevVR > 0 {
		ratio := vr / prevVR
		if ratio < 0.5 || ratio > 1.5 {
			return nil
		}
	}
	if len(rows) >= 3 {
		if !rowTruthy(rows[len(rows)-2], "above_ma5") && !rowTruthy(rows[len(rows)-3], "above_ma5") {
			// pass
		} else if rowTruthy(rows[len(rows)-2], "above_ma5") {
			return nil
		}
	}

	score := 55.0
	ma5Val, hasMA5 := ma5Map[dbval.String(last, "date")]
	if hasMA5 && rowF(last, "close", 0) > ma5Val*1.01 {
		score += 8
	}
	ratio := 1.0
	if prevVR != 0 {
		ratio = vr / prevVR
	}
	if ratio >= 0.7 && ratio <= 1.3 {
		score += 7
	}
	if rowF(last, "lower_shadow", 0) >= 0.3 {
		score += 5
	}
	score += numutil.Round(sectorMomentum*8, 1)
	score = math.Min(100, numutil.Round(score, 0))

	stop := trackFloat(track, "support_open")
	if stop == 0 {
		stop = rowF(last, "low", 0)
	}
	if hasMA5 && ma5Val < stop {
		stop = ma5Val
	}
	return map[string]any{
		"signal": "回马枪站上5日线", "score": score, "price": last["close"],
		"stop": numutil.Round(stop, 3), "confirm": "站上5日线+量能温和放大，次日确认可入场",
	}
}

func entryFibWindow(rows []map[string]any, track map[string]any, sectorMomentum float64) map[string]any {
	last := rows[len(rows)-1]
	if !rowTruthy(last, "is_fib_window") || !rowTruthy(last, "is_staple") {
		return nil
	}
	pull := rowF(last, "pull_pct", 0)
	if pull > -3 || pull < -12 {
		return nil
	}
	if rowF(last, "vol_ratio", 0) > 0.5 {
		return nil
	}

	score := 48.0
	dayIdx := dbval.Int(last, "day_index")
	bonus := map[int]float64{3: 5, 5: 8, 8: 12, 13: 6}
	score += bonus[dayIdx]
	if rowF(last, "lower_shadow", 0) >= 0.3 {
		score += 10
	} else if rowTruthy(last, "is_doji") {
		score += 8
	}
	if checkStapleSequence(rows, 2) {
		score += 5
	}
	score += numutil.Round(sectorMomentum*6, 1)
	score = math.Min(100, numutil.Round(score, 0))

	return map[string]any{
		"signal":  fmt.Sprintf("斐波那契%d天窗口", dayIdx),
		"score":   score,
		"price":   last["close"],
		"stop":    last["low"],
		"confirm": fmt.Sprintf("变盘窗口%d日+企稳信号，次日确认可入场", dayIdx),
	}
}

func entryBreakRewrap(rows []map[string]any, track map[string]any, sectorMomentum float64) map[string]any {
	if len(rows) < 3 {
		return nil
	}
	ztClose := trackFloat(track, "zt_close")
	if ztClose <= 0 {
		return nil
	}

	breakIdx := -1
	for i, r := range rows {
		if dbval.Int(r, "day_index") > 2 {
			continue
		}
		chg := (rowF(r, "close", 0)/ztClose - 1) * 100
		if chg < 9.5 && rowF(r, "vol_ratio", 0) > 0.8 {
			breakIdx = i
			break
		}
	}
	if breakIdx < 0 {
		return nil
	}

	breakRow := rows[breakIdx]
	last := rows[len(rows)-1]
	if dbval.Int(last, "day_index")-dbval.Int(breakRow, "day_index") > RewrapMaxGap {
		return nil
	}
	if rowF(last, "close", 0) < rowF(breakRow, "close", 0)*0.99 || rowF(last, "vol_ratio", 0) <= 0.6 {
		return nil
	}

	score := 60.0
	rewrapPct := (rowF(last, "close", 0)/rowF(breakRow, "close", 0) - 1) * 100
	score += math.Min(15, math.Max(0, numutil.Round(rewrapPct*3, 0)))
	score += numutil.Round(sectorMomentum*8, 1)
	return map[string]any{
		"signal": "断板反包", "score": math.Min(100, numutil.Round(score, 0)),
		"price": last["close"], "stop": breakRow["low"],
		"confirm": "断板后放量反包，次日确认可入场",
	}
}

func rowValue(row map[string]any, key string) any {
	if row == nil {
		return nil
	}
	return row[key]
}

func rowF(row map[string]any, key string, def float64) float64 {
	if row == nil {
		return def
	}
	if v, ok := row[key]; ok {
		if f := dbval.AsFloat(v); f != nil {
			return *f
		}
	}
	return def
}

func rowTruthy(row map[string]any, key string) bool {
	if row == nil {
		return false
	}
	v, ok := row[key]
	if !ok || v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case int64:
		return x != 0
	case int:
		return x != 0
	case float64:
		return x != 0
	default:
		return true
	}
}

func trackFloat(track map[string]any, key string) float64 {
	return dbval.OrZero(dbval.AsFloat(rowValue(track, key)))
}

// trackValueOr 对应 dict.get(key, default)：键存在时即使值为 nil 也返回它。
func trackValueOr(track map[string]any, key string, def any) any {
	if track != nil {
		if v, ok := track[key]; ok {
			return v
		}
	}
	return def
}

// firstTruthy 复刻 `a or b`（数值口径）。
func firstTruthy(a any, b float64) float64 {
	if f := dbval.AsFloat(a); f != nil && *f != 0 {
		return *f
	}
	return b
}
