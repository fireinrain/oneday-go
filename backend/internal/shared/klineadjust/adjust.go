// Package klineadjust 实现日 K 的除权除息复权计算。
//
// 约定：
//   - daily_kline 始终保存不复权原始价；
//   - adjust_factor 每行是一次除权除息事件，按「每 10 股」口径保存分红、配股价、送转、配股；
//   - 单次事件把除权前价格换算到除权后基准：P_after = Mul*P_before + Add；
//   - 前复权(qfq)把历史价换算到最新基准，后复权(hfq)把除权后价格回溯到最早基准。
//
// 现金分红是加减关系而非纯比例，所以这里使用仿射变换而不是单一乘数因子。
package klineadjust

import (
	"sort"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
)

// Event 是一次除权除息事件（与通达信 GBBQ XRXD 同口径，数值单位均为「每 10 股」）。
type Event struct {
	Code        string // 6 位股票代码（仅落库/同步使用，计算时不依赖）
	Date        string
	Fenhong     float64 // 每 10 股现金分红
	Peigujia    float64 // 配股价（元/股）
	Songzhuangu float64 // 每 10 股送转股数
	Peigu       float64 // 每 10 股配股数
}

// Coeff 是事件对应的仿射系数：除权前价格 -> 除权后价格。
type Coeff struct {
	Mul float64
	Add float64
}

// CoeffOf 计算单次事件的仿射系数。
//
// 除权参考价公式（无配股时可化简）：
//
//	P_after = (P_before - (Fenhong - Peigu*Peigujia)/10) / (1 + (Songzhuangu+Peigu)/10)
func CoeffOf(e Event) Coeff {
	m := (10 + e.Songzhuangu + e.Peigu) / 10
	if m <= 0 || m != m {
		return Coeff{Mul: 1, Add: 0}
	}
	c := (e.Fenhong - e.Peigu*e.Peigujia) / 10
	mul := 1 / m
	return Coeff{Mul: mul, Add: -c / m}
}

// SortEvents 按日期升序排列（返回副本，不修改入参）。
func SortEvents(events []Event) []Event {
	out := make([]Event, 0, len(events))
	for _, e := range events {
		e.Date = strings.TrimSpace(e.Date)
		if e.Date == "" {
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

// QFQ 把 date 当日的原始价换算到 anchor 当日基准（前复权）。
// events 必须已按日期升序排列；anchor 为空时不做任何复权。
func QFQ(price float64, date string, events []Event, anchor string) float64 {
	if anchor == "" {
		return price
	}
	out := price
	for _, e := range events {
		if e.Date > anchor {
			break
		}
		if e.Date > date {
			c := CoeffOf(e)
			out = c.Mul*out + c.Add
		}
	}
	return out
}

// HFQ 把 date 当日的原始价回溯到最早基准（后复权）。
// events 必须已按日期升序排列。
func HFQ(price float64, date string, events []Event) float64 {
	out := price
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Date > date {
			continue
		}
		c := CoeffOf(e)
		if c.Mul == 0 {
			continue
		}
		out = (out - c.Add) / c.Mul
	}
	return out
}

// ReferenceClose 计算 curDate 当日的除权参考昨收：把 prevDate 的原始收盘价
// 依次经过 (prevDate, curDate] 之间的除权事件。用于涨停价判断。
func ReferenceClose(prevClose float64, prevDate, curDate string, events []Event) float64 {
	return QFQ(prevClose, prevDate, events, curDate)
}

// InBasis 把 date 当日的原始价换算到 baseDate 的原始价基准（局部后复权）。
//
// 仅撤销 (baseDate, date] 范围内的除权事件，用于把持仓期内的新价格换回入场日
// 的固定止损/止盈价格轴；不改变 baseDate 当日及之前的原始价。events 须按日期升序。
func InBasis(price float64, baseDate, date string, events []Event) float64 {
	if baseDate == "" || date == "" || date <= baseDate {
		return price
	}
	out := price
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Date > date {
			continue
		}
		if e.Date <= baseDate {
			break
		}
		c := CoeffOf(e)
		if c.Mul == 0 {
			continue
		}
		out = (out - c.Add) / c.Mul
	}
	return out
}

// FromBasis 是 InBasis 的逆变换：把 baseDate 基准的价格换算成 date 当日的原始价。
// 用于把以基准价存储的触发价还原为当日真实价格。events 须按日期升序。
func FromBasis(price float64, baseDate, date string, events []Event) float64 {
	if baseDate == "" || date == "" || date <= baseDate {
		return price
	}
	out := price
	for _, e := range events {
		if e.Date <= baseDate {
			continue
		}
		if e.Date > date {
			break
		}
		c := CoeffOf(e)
		out = c.Mul*out + c.Add
	}
	return out
}

// ShareMultiplier 返回 (fromDate, toDate] 区间内每股送转/配股后的股数倍率。
// 例如 10 转 10 的倍率为 2。events 须按日期升序。
func ShareMultiplier(fromDate, toDate string, events []Event) float64 {
	if fromDate == "" || toDate == "" || toDate <= fromDate {
		return 1
	}
	out := 1.0
	for _, e := range events {
		if e.Date <= fromDate {
			continue
		}
		if e.Date > toDate {
			break
		}
		m := (10 + e.Songzhuangu + e.Peigu) / 10
		if m > 0 && m == m {
			out *= m
		}
	}
	return out
}

// PriceToBasis 把 date 当日的原始价换算到 baseDate 的价格基准。
// date 晚于 baseDate 时等价于 InBasis（撤销中间除权事件）；
// date 早于 baseDate 时等价于把历史价前复权到 baseDate。events 须按日期升序。
func PriceToBasis(price float64, baseDate, date string, events []Event) float64 {
	if baseDate == "" || date == "" || date == baseDate {
		return price
	}
	if date > baseDate {
		return InBasis(price, baseDate, date, events)
	}
	return QFQ(price, date, events, baseDate)
}

// VolumeToBasis 把 date 当日的成交量换算到 baseDate 的股本口径。
// 送转/配股后股本扩张，历史成交量按对应股数倍率折算，用于复权 VWAP 加权。
func VolumeToBasis(volume float64, baseDate, date string, events []Event) float64 {
	if baseDate == "" || date == "" || date == baseDate {
		return volume
	}
	if date > baseDate {
		m := ShareMultiplier(baseDate, date, events)
		if m <= 0 {
			return volume
		}
		return volume / m
	}
	return volume * ShareMultiplier(date, baseDate, events)
}

// WithReferenceClose 返回带 pre_close 字段的原始日线副本。
// pre_close 是「按当日除权事件调整后的昨收」；普通交易日等于前一根原始收盘。
func WithReferenceClose(rows []map[string]any, events []Event) []map[string]any {
	sorted := SortEvents(events)
	out := make([]map[string]any, 0, len(rows))
	prevDate := ""
	var prevClose float64
	hasPrev := false
	for _, r := range rows {
		cp := cloneRow(r)
		date := dbval.String(cp, "date")
		closePtr := dbval.Float(cp, "close")
		if hasPrev && prevDate != "" && date != "" {
			cp["pre_close"] = ReferenceClose(prevClose, prevDate, date, sorted)
		}
		out = append(out, cp)
		if closePtr != nil && *closePtr > 0 && date != "" {
			prevDate = date
			prevClose = *closePtr
			hasPrev = true
		}
	}
	return out
}

// AdjustRows 返回复权后的日线副本；mode 为 qfq、hfq 或 none。
// anchor 仅 qfq 使用，传该股票最新日线日期，避免把尚未生效的未来除权事件算进历史。
func AdjustRows(rows []map[string]any, events []Event, mode, anchor string) []map[string]any {
	sorted := SortEvents(events)
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		cp := cloneRow(r)
		date := dbval.String(cp, "date")
		for _, key := range []string{"open", "high", "low", "close", "pre_close", "vwap"} {
			v := dbval.Float(cp, key)
			if v == nil {
				continue
			}
			switch mode {
			case "qfq":
				cp[key] = QFQ(*v, date, sorted, anchor)
			case "hfq":
				cp[key] = HFQ(*v, date, sorted)
			case "none", "":
				cp[key] = *v
			}
		}
		out = append(out, cp)
	}
	return out
}

func cloneRow(r map[string]any) map[string]any {
	cp := make(map[string]any, len(r)+1)
	for k, v := range r {
		cp[k] = v
	}
	return cp
}
