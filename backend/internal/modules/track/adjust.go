package track

import (
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
)

// rowsToBaseForward 把日期 <= baseDate 的历史日线换算到 baseDate 价格基准（QFQ）。
// 用于建池时计算涨停日支撑位：涨停日之前的除权事件会按 baseDate 当日价格轴折算。
func rowsToBaseForward(rows []map[string]any, baseDate string, events []klineadjust.Event) []map[string]any {
	return adjustRowPrices(rows, baseDate, events, true)
}

// rowsToBaseBackward 把日期 >= baseDate 的后续日线换算回 baseDate 价格基准（局部后复权）。
// 用于持仓比较：入场/建池日价格保持原始值，后续除权日价格还原到同一价格轴，
// 避免除权缺口触发假止损/假止盈。
func rowsToBaseBackward(rows []map[string]any, baseDate string, events []klineadjust.Event) []map[string]any {
	return adjustRowPrices(rows, baseDate, events, false)
}

func adjustRowPrices(rows []map[string]any, baseDate string, events []klineadjust.Event, forward bool) []map[string]any {
	if len(rows) == 0 || baseDate == "" {
		return rows
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		row := make(map[string]any, len(r))
		for k, v := range r {
			row[k] = v
		}
		d := dbval.String(r, "date")
		for _, key := range []string{"open", "high", "low", "close"} {
			v := dbval.Float(r, key)
			if v == nil {
				continue
			}
			if forward {
				row[key] = klineadjust.QFQ(*v, d, events, baseDate)
			} else {
				row[key] = klineadjust.InBasis(*v, baseDate, d, events)
			}
		}
		out = append(out, row)
	}
	return out
}

// fromBasisAny 把基准日价格（any 存储值）还原到 date 当日的原始价。
func fromBasisAny(v any, baseDate, date string, events []klineadjust.Event) any {
	p := dbval.AsFloat(v)
	if p == nil {
		return v
	}
	return klineadjust.FromBasis(*p, baseDate, date, events)
}
