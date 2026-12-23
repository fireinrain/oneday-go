package strategy

import "github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"

// 交易成本（%，单边）。
//
// 佣金万 2.5、印花税 0.05%（仅卖出）、过户费 0.001%（双边）、滑点 0.1%（双边）。
// 不含券商最低佣金。修改这些常量等于修改全部历史收益统计。
const (
	CostCommission = 0.025
	CostStamp      = 0.05
	CostTransfer   = 0.001
	CostSlippage   = 0.1
)

// 买入 / 卖出总成本（%）。往返 = 0.302%。
var (
	CostBuyPct  = CostCommission + CostTransfer + CostSlippage
	CostSellPct = CostCommission + CostStamp + CostTransfer + CostSlippage
)

// IsOneWord 一字板：全日无波动（开盘=最高=最低）。
// 这只是形态判定，不等于买不进（见 IsSealedLimitUp）。
func IsOneWord(k map[string]any) bool {
	o, h, l := kf(k, "open"), kf(k, "high"), kf(k, "low")
	if o == nil || h == nil || l == nil {
		return false
	}
	return abs(*h-*o) < 1e-6 && abs(*l-*o) < 1e-6
}

// IsSealedLimitUp 封死涨停：无波动且顶在涨停价。
// limitPct 为 nil 时无法判定，返回 false（不误杀）。
func IsSealedLimitUp(k map[string]any, entry float64, limitPct *float64) bool {
	if !IsOneWord(k) || limitPct == nil || entry == 0 {
		return false
	}
	cap := entry * (1 + *limitPct/100)
	return orZero(k["open"]) >= cap-0.02
}

// IsGapThroughStop T+1 开盘即击穿止损线。
func IsGapThroughStop(k map[string]any, entry, stopPct float64) bool {
	o := kf(k, "open")
	if o == nil || entry == 0 {
		return false
	}
	return *o <= entry*(1+stopPct/100)
}

// BuyFillPrice 返回买入成交价；不可成交（封死涨停/开盘涨停）返回 nil。
func BuyFillPrice(k map[string]any, entry float64, limitPct *float64) *float64 {
	if IsSealedLimitUp(k, entry, limitPct) {
		return nil
	}
	o := kf(k, "open")
	if o == nil || entry == 0 {
		return nil
	}
	if limitPct != nil && entry > 0 {
		cap := entry * (1 + *limitPct/100)
		if *o >= cap-1e-6 {
			return nil
		}
	}
	return o
}

// SellFillPrice 返回卖出成交价与原因。
//
// 优先级：跌停封死（按理论价记账）> 跳空击穿止损（开盘价）> 指定卖价。
func SellFillPrice(k map[string]any, entry, exitPx float64, stopPct *float64) (float64, string) {
	o := kf(k, "open")
	if IsOneWord(k) {
		return exitPx, "一字板无法成交(按理论价记账)"
	}
	if stopPct != nil && o != nil && entry != 0 && *o <= entry*(1+*stopPct/100) {
		return round3(*o), "跳空击穿止损(开盘价" + numutil.PyFloat(*o) + ")"
	}
	return exitPx, ""
}

// NetPnLPct 成本后净收益率（%）。
func NetPnLPct(entry, exitPx float64) *float64 {
	if entry == 0 || exitPx == 0 {
		return nil
	}
	gross := (exitPx/entry - 1) * 100
	v := round3(gross - CostBuyPct - CostSellPct)
	return &v
}

func kf(k map[string]any, key string) *float64 {
	if k == nil {
		return nil
	}
	switch v := k[key].(type) {
	case float64:
		return &v
	case int64:
		f := float64(v)
		return &f
	case int:
		f := float64(v)
		return &f
	default:
		return nil
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func round3(v float64) float64 { return numutil.Round(v, 3) }
