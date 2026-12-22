// Package strategy 迁移选股策略的公共因子、成交假设与负面清单。
package strategy

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/marketcycle"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
)

// 情绪周期常量（与 marketcycle 一致）。
const (
	CycleMain    = marketcycle.Main
	CycleFerment = marketcycle.Ferment
	CycleChoppy  = marketcycle.Choppy
	CycleEbb     = marketcycle.Ebb
)

// TradableBoardPrefix 是项目支持的沪深主板 + 创业板前缀。
var TradableBoardPrefix = []string{
	"600", "601", "603", "605",
	"000", "001", "002", "003",
	"300", "301",
}

// ASharePrefix 是沪深 A 股全口径（含科创板）。
var ASharePrefix = func() []string {
	out := make([]string, 0, len(TradableBoardPrefix)+2)
	out = append(out, TradableBoardPrefix...)
	return append(out, "688", "689")
}()

// IsST 判断名称是否含 ST（含 *ST）。
func IsST(name string) bool {
	n := strings.ToUpper(name)
	return strings.Contains(n, "ST")
}

// IsTradableBoard 是否属于可交易的沪深主板/创业板（不含科创板）。
func IsTradableBoard(code string) bool {
	return hasAnyPrefix(code, TradableBoardPrefix)
}

// IsAShare 是否属于沪深 A 股（含科创板）。
func IsAShare(code string) bool {
	return hasAnyPrefix(code, ASharePrefix)
}

// LimitPct 返回涨跌停幅度（%）。只按板块分档，ST 不降档；name 不参与判定。
func LimitPct(code, _ string) float64 {
	c := strings.TrimSpace(code)
	if strings.HasPrefix(c, "300") || strings.HasPrefix(c, "301") ||
		strings.HasPrefix(c, "688") || strings.HasPrefix(c, "689") {
		return 20.0
	}
	return 10.0
}

// IsLowFloat 小盘（自由流通 < 50 亿）。
func IsLowFloat(floatMV *float64) bool {
	return floatMV != nil && *floatMV < 50e8
}

// MarginPct 涨跌幅（%）；任一缺失返回 nil。
func MarginPct(price, prevClose *float64) *float64 {
	if price == nil || prevClose == nil || *price == 0 || *prevClose == 0 {
		return nil
	}
	v := numutil.Round((*price/(*prevClose)-1)*100, 2)
	return &v
}

// ParseUpCount 解析 "3/3" → (3,3)（连续/总）。
func ParseUpCount(upCount string) (int, int, bool) {
	if upCount == "" || !strings.Contains(upCount, "/") {
		return 0, 0, false
	}
	parts := strings.SplitN(upCount, "/", 2)
	a, err1 := strconv.Atoi(parts[0])
	b, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return a, b, true
}

// SealTimeSeconds 把 '093000' 转为距 09:25 的秒数。
func SealTimeSeconds(ts string) *int {
	if len(ts) < 6 || !allDigits(ts) {
		return nil
	}
	hh, _ := strconv.Atoi(ts[:2])
	mm, _ := strconv.Atoi(ts[2:4])
	ss, _ := strconv.Atoi(ts[4:6])
	totalOpen := 9*3600 + 25*60
	secs := hh*3600 + mm*60 + ss
	if secs < totalOpen {
		secs = totalOpen
	}
	v := secs - totalOpen
	return &v
}

// AmountRankOf 返回成交额在候选池中的排名（1-based）。
func AmountRankOf(amount *float64, items []map[string]any) int {
	if amount == nil {
		return len(items) + 1
	}
	sorted := make([]float64, 0, len(items))
	for _, x := range items {
		sorted = append(sorted, orZero(x["amount"]))
	}
	sort.Float64s(sorted)
	rank := 1
	for _, a := range sorted {
		if a > *amount {
			rank++
		}
	}
	return rank
}

// VolumeRatio 量能对比：当日换手 / 前期均换手。
func VolumeRatio(turnoverRatio, avgTurnover *float64) *float64 {
	if turnoverRatio == nil || avgTurnover == nil || *avgTurnover <= 0 {
		return nil
	}
	v := numutil.Round(*turnoverRatio/(*avgTurnover), 2)
	return &v
}

// PackMeta 序列化为 JSON，剔除 nil 值，不转义 HTML（对应 Python 的
// json.dumps(..., ensure_ascii=False) 且过滤 None）。
// 注意：Python 的 ensure_ascii=False 输出中文原文；Go 默认也输出 UTF-8。
func PackMeta(kw map[string]any) string {
	clean := make(map[string]any, len(kw))
	for k, v := range kw {
		if v != nil {
			clean[k] = v
		}
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(clean); err != nil {
		return "{}"
	}
	return strings.TrimRight(b.String(), "\n")
}

// ClassifyCycle 委托共享的情绪周期判断。
func ClassifyCycle(zt, dn int, sealRate float64, maxHeight int, amountChg *float64) string {
	return marketcycle.Classify(zt, dn, sealRate, maxHeight, amountChg)
}

// NextBusinessDay 返回 d 之后的下一个交易日。
func NextBusinessDay(dates []string, d string) string {
	for _, x := range dates {
		if x > d {
			return x
		}
	}
	return ""
}

// PrevBusinessDay 返回 d 之前的上一个交易日。
func PrevBusinessDay(dates []string, d string) string {
	for i := len(dates) - 1; i >= 0; i-- {
		if dates[i] < d {
			return dates[i]
		}
	}
	return ""
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func orZero(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	case int:
		return float64(x)
	default:
		return 0
	}
}
