package dataadmin

import "strconv"

// SpotRowsFromRaw 把腾讯批量原始字段转成 market_snapshot 行。
//
// 与原实现一致：只保留涨跌幅 >= 4.5% 的强势样本。
// 字段下标：[1]名称 [2]代码 [3]现价 [6]量(手) [32]涨跌幅 [37]额(万元)
// [38]换手 [43]振幅 [44]流通市值(亿) [45]总市值(亿)。
func SpotRowsFromRaw(raw map[string][]string) []map[string]any {
	out := make([]map[string]any, 0, len(raw))
	for _, f := range raw {
		if len(f) < 46 {
			continue
		}
		pct, err := strconv.ParseFloat(f[32], 64)
		if err != nil || pct < 4.5 {
			continue
		}
		var amount any
		if v := numAt(f, 37); v != nil {
			amount = *v * 1e4 // 万元 → 元
		}
		var floatMV, totalMV any
		if v := numAt(f, 44); v != nil && *v != 0 {
			floatMV = *v * 1e8
		}
		if v := numAt(f, 45); v != nil && *v != 0 {
			totalMV = *v * 1e8
		}
		out = append(out, map[string]any{
			"code": f[2], "name": f[1],
			"price": optNum(numAt(f, 3)), "pct": pct,
			"volume": optNum(numAt(f, 6)), "amount": amount,
			"turnover": optNum(numAt(f, 38)), "amplitude": optNum(numAt(f, 43)),
			"float_mv": floatMV, "total_mv": totalMV,
		})
	}
	return out
}

func numAt(f []string, i int) *float64 {
	if i >= len(f) {
		return nil
	}
	v, err := strconv.ParseFloat(f[i], 64)
	if err != nil {
		return nil
	}
	return &v
}

func optNum(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}
