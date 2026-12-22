// Package track 迁移涨停缩量回调跟踪模块。
package track

import (
	"math"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
)

// FibonacciWindows 是斐波那契时间窗口（交易日）。
var FibonacciWindows = []int{3, 5, 8, 13}

// DegenerateSpread 是四档支撑的最小区间（相对涨停价）。
const DegenerateSpread = 0.005

// KellyMaxPct 是半凯利仓位上限。
const KellyMaxPct = 0.30

func round3(v float64) float64 { return numutil.Round(v, 3) }

// ComputeSupports 计算涨停当日的四档支撑阶梯。
//
// 一字板会让四档坍缩成涨停价：此时保涨停价为上档，下档改用涨停前一日
// 的收盘/最低价；取不到时按 0.97 比例下移，避免四档同值。
func ComputeSupports(ztClose, ztOpen, ztLow float64, prevClose, prevLow *float64) map[string]float64 {
	spread := 0.0
	if ztClose > 0 {
		spread = math.Abs(ztClose-ztLow) / ztClose
	}
	if spread >= DegenerateSpread {
		return map[string]float64{
			"support_close": round3(ztClose),
			"support_half":  round3((ztOpen + ztClose) / 2),
			"support_open":  round3(ztOpen),
			"support_low":   round3(ztLow),
		}
	}

	baseOpen := ztClose * 0.97
	if prevClose != nil && *prevClose != 0 && *prevClose < ztClose {
		baseOpen = *prevClose
	}
	baseLow := baseOpen * 0.97
	if prevLow != nil && *prevLow != 0 && *prevLow < baseOpen {
		baseLow = *prevLow
	}
	return map[string]float64{
		"support_close": round3(ztClose),
		"support_half":  round3((ztClose + baseOpen) / 2),
		"support_open":  round3(baseOpen),
		"support_low":   round3(baseLow),
	}
}

// NearestSupport 由强到弱判定收盘价所处的支撑档，破位返回 "broken"。
func NearestSupport(close, supportClose, supportHalf, supportOpen, supportLow float64) string {
	switch {
	case close >= supportClose:
		return "close"
	case close >= supportHalf:
		return "half"
	case close >= supportOpen:
		return "open"
	case close >= supportLow:
		return "low"
	default:
		return "broken"
	}
}

// SupportPrice 返回某档支撑的价格。
func SupportPrice(level string, row map[string]any) float64 {
	switch level {
	case "close":
		return num(row, "support_close")
	case "half":
		return num(row, "support_half")
	case "open":
		return num(row, "support_open")
	case "low":
		return num(row, "support_low")
	default:
		return 0
	}
}

// IsFibDay 判断是否处于斐波那契窗口。
func IsFibDay(dayIndex int) bool {
	for _, w := range FibonacciWindows {
		if dayIndex == w {
			return true
		}
	}
	return false
}

// LowerShadowRatio 返回下影线占全幅比例。
func LowerShadowRatio(open, close, high, low float64) float64 {
	rng := high - low
	if rng <= 0 {
		return 0
	}
	bodyBottom := math.Min(open, close)
	return round3((bodyBottom - low) / rng)
}

// IsDoji 判断十字星（实体 ≤ 全幅 10%）。
func IsDoji(open, close, high, low float64) bool {
	rng := high - low
	if rng <= 0 {
		return false
	}
	return math.Abs(close-open)/rng <= 0.1
}

// IsStaple 判断企稳形态：长下影 / 十字星 / 小幅收跌。
func IsStaple(close float64, prevClose *float64, open, high, low float64) bool {
	if LowerShadowRatio(open, close, high, low) >= 0.3 {
		return true
	}
	if IsDoji(open, close, high, low) {
		return true
	}
	if prevClose != nil && *prevClose != 0 && close < *prevClose {
		chg := (close/(*prevClose) - 1) * 100
		if chg >= -1.0 {
			return true
		}
	}
	return false
}

// ComputeMA 计算移动均线；不足周期返回 nil。
func ComputeMA(closes []float64, period int) []any {
	out := make([]any, 0, len(closes))
	for i := range closes {
		if i < period-1 {
			out = append(out, nil)
			continue
		}
		sum := 0.0
		for _, v := range closes[i-period+1 : i+1] {
			sum += v
		}
		out = append(out, round3(sum/float64(period)))
	}
	return out
}

// DetectVolumePriceDivergence 检测量价背离：none / bullish_divergence / bearish_divergence。
func DetectVolumePriceDivergence(closes, volumes []float64, lookback int) string {
	if lookback <= 0 {
		lookback = 5
	}
	if len(closes) < lookback || len(volumes) < lookback {
		return "none"
	}
	rc := closes[len(closes)-lookback:]
	rv := volumes[len(volumes)-lookback:]

	priceDown := true
	for i := 0; i < len(rc)-1; i++ {
		if rc[i] > rc[i+1] {
			priceDown = false
			break
		}
	}
	volumeDown := true
	for i := 0; i < len(rv)-1; i++ {
		if rv[i] < rv[i+1] {
			volumeDown = false
			break
		}
	}
	if priceDown && volumeDown {
		return "bullish_divergence"
	}

	priceUp := true
	for i := 0; i < len(rc)-1; i++ {
		if rc[i] < rc[i+1] {
			priceUp = false
			break
		}
	}
	volumeUp := true
	for i := 0; i < len(rv)-1; i++ {
		if rv[i] > rv[i+1] {
			volumeUp = false
			break
		}
	}
	if priceUp && volumeUp {
		return "bearish_divergence"
	}
	return "none"
}

// ScoreToWinRate 把入场分映射为胜率（0.30 ~ 0.65）。
func ScoreToWinRate(entryScore float64) float64 {
	if entryScore <= 50 {
		return 0.30
	}
	if entryScore >= 100 {
		return 0.65
	}
	return 0.30 + (entryScore-50)/50*0.35
}

// KellyFraction 计算半凯利仓位。
func KellyFraction(entryPrice, entryStop, targetPrice, winRate float64) map[string]any {
	risk := entryPrice - entryStop
	reward := targetPrice - entryPrice
	if risk <= 0 || reward <= 0 {
		return map[string]any{
			"kelly_full": 0.0, "kelly_half": 0.0, "position_pct": 0.0,
			"win_rate": round3(winRate), "odds_ratio": 0.0,
			"risk_pct": 0.0, "reward_pct": 0.0,
			"reason": "risk_or_reward_invalid",
		}
	}
	b := reward / risk
	p := winRate
	q := 1 - p
	full := (b*p - q) / b
	half := full / 2
	riskPct := numutil.Round(risk/entryPrice*100, 2)
	rewardPct := numutil.Round(reward/entryPrice*100, 2)

	if full <= 0 {
		return map[string]any{
			"kelly_full": numutil.Round(full, 4), "kelly_half": numutil.Round(half, 4),
			"position_pct": 0.0, "win_rate": round3(p), "odds_ratio": numutil.Round(b, 2),
			"risk_pct": riskPct, "reward_pct": rewardPct, "reason": "no_edge",
		}
	}
	position := math.Min(half, KellyMaxPct)
	reason := "half_kelly"
	if half > KellyMaxPct {
		reason = "half_kelly_capped"
	}
	return map[string]any{
		"kelly_full": numutil.Round(full, 4), "kelly_half": numutil.Round(half, 4),
		"position_pct": numutil.Round(position, 4), "win_rate": round3(p),
		"odds_ratio": numutil.Round(b, 2), "risk_pct": riskPct,
		"reward_pct": rewardPct, "reason": reason,
	}
}

func num(row map[string]any, key string) float64 {
	switch v := row[key].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	default:
		return 0
	}
}
