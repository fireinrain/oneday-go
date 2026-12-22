// Package marketcycle 统一情绪周期定位。
package marketcycle

const (
	Main    = "主升"
	Ferment = "发酵"
	Choppy  = "震荡"
	Ebb     = "退潮"
)

// Classify 情绪周期定位：退潮优先，其次主升/发酵，其余震荡。
//
// 阈值来自原项目 strategy/factors.py，track、money-flow、picker 等多处共用。
func Classify(zt, dn int, sealRate float64, maxHeight int, amountChg *float64) string {
	if dn >= 12 || sealRate < 55 || zt < 25 || (amountChg != nil && *amountChg <= -2000) {
		return Ebb
	}
	if zt >= 45 && sealRate >= 65 && dn <= 6 && maxHeight >= 4 {
		return Main
	}
	if zt >= 35 && sealRate >= 60 && dn <= 12 {
		return Ferment
	}
	return Choppy
}
