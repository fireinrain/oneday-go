package auction

import (
	"encoding/json"
	"math"
	"strconv"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
)

// bandStep 是分段阈值（上界, 得分）。
type bandStep struct {
	upper float64
	score float64
}

// finite 转有限浮点：None/NaN/inf/脏值返回 nil。
func finite(v any) *float64 {
	var f float64
	switch x := v.(type) {
	case nil:
		return nil
	case float64:
		f = x
	case *float64:
		if x == nil {
			return nil
		}
		f = *x
	case int:
		f = float64(x)
	case int64:
		f = float64(x)
	case json.Number:
		parsed, err := x.Float64()
		if err != nil {
			return nil
		}
		f = parsed
	case string:
		parsed, err := strconv.ParseFloat(x, 64)
		if err != nil {
			return nil
		}
		f = parsed
	default:
		return nil
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// band 分段打分；v 缺失/非法返回 nil（不等同于差评）。
func band(v any, bands []bandStep) *float64 {
	f := finite(v)
	if f == nil {
		return nil
	}
	for _, b := range bands {
		if *f < b.upper {
			out := b.score
			return &out
		}
	}
	out := bands[len(bands)-1].score
	return &out
}

// pen 风险惩罚分段；缺失/非法按 0 分。
func pen(v any, bands []bandStep) float64 {
	f := finite(v)
	if f == nil {
		return 0
	}
	for _, b := range bands {
		if *f < b.upper {
			return b.score
		}
	}
	return bands[len(bands)-1].score
}

var inf = math.Inf(1)

// ScoreGap 高开幅度质量（v1 20 分）。limitPct 非空时按板块幅度归一化。
func ScoreGap(gapPct *float64, limitPct *float64) *float64 {
	v := gapPct
	if limitPct != nil {
		f := finitePtr(v)
		if f == nil || *limitPct <= 0 {
			return nil
		}
		scaled := *f * 10.0 / *limitPct
		v = &scaled
	}
	return band(ptrAny(v), []bandStep{
		{-2, 0}, {0, 3}, {0.5, 8}, {1.5, 16}, {2.5, 20},
		{4, 15}, {6, 8}, {inf, 3},
	})
}

// ScoreVolVs5 竞价量 / 5 日均量（v1 20 分）。
func ScoreVolVs5(v *float64) *float64 {
	return band(ptrAny(v), []bandStep{
		{0.5, 0}, {1, 4}, {1.5, 7}, {2, 10}, {3, 13},
		{5, 16}, {10, 18}, {inf, 20},
	})
}

// ScoreAmountFFMV 竞价额 / 自由流通市值（v1 20 分）。
func ScoreAmountFFMV(pct *float64) *float64 {
	return band(ptrAny(pct), []bandStep{
		{0.005, 0}, {0.01, 3}, {0.02, 6}, {0.05, 10}, {0.10, 14},
		{0.20, 17}, {0.50, 20}, {1.00, 17}, {inf, 12},
	})
}

// ScoreTurnover 竞价换手率（v1 15 分，v2 不参与）。
func ScoreTurnover(t *float64) *float64 {
	return band(ptrAny(t), []bandStep{
		{0.01, 0}, {0.03, 4}, {0.05, 8}, {0.10, 12}, {0.20, 15},
		{0.35, 12}, {inf, 8},
	})
}

// ScoreAmount v1 绝对成交额（10 分）。
func ScoreAmount(amount *float64) *float64 {
	return band(ptrAny(amount), []bandStep{
		{5e5, 0}, {1e6, 2}, {3e6, 4}, {5e6, 6}, {1e7, 8},
		{3e7, 9}, {inf, 10},
	})
}

// ScoreGapChg 高开差（百分点，v1 10 分）。
func ScoreGapChg(pp *float64) *float64 {
	if pp == nil || math.IsNaN(*pp) || math.IsInf(*pp, 0) {
		return nil
	}
	if *pp <= -2 {
		zero := 0.0
		return &zero
	}
	return band(*pp, []bandStep{
		{-0.5, 2}, {0.5, 5}, {1.5, 8}, {3, 10}, {inf, 7},
	})
}

// ScoreVolChg v1 竞价量环比（5 分）。
func ScoreVolChg(pct *float64) *float64 {
	if pct == nil || math.IsNaN(*pct) || math.IsInf(*pct, 0) {
		return nil
	}
	if *pct <= -50 {
		zero := 0.0
		return &zero
	}
	return band(*pct, []bandStep{
		{0, 1}, {50, 2}, {200, 3}, {1000, 4}, {inf, 5},
	})
}

// AQSScore 是 v1 总分与「已计入满分基数」。
func AQSScore(item map[string]any) (*float64, float64) {
	type part struct {
		got    *float64
		weight float64
	}
	parts := []part{
		{ScoreGap(itemFloat(item, "gap_pct"), nil), 20},
		{ScoreVolVs5(itemFloat(item, "vol_vs5")), 20},
		{ScoreAmountFFMV(itemFloat(item, "amount_ffmv_pct")), 20},
		{ScoreTurnover(itemFloat(item, "turnover")), 15},
		{ScoreAmount(itemFloat(item, "amount")), 10},
		{ScoreGapChg(itemFloat(item, "gap_chg_pp")), 10},
		{ScoreVolChg(itemFloat(item, "vol_chg_pct")), 5},
	}
	score, base := 0.0, 0.0
	for _, p := range parts {
		if p.got == nil {
			continue
		}
		score += *p.got
		base += p.weight
	}
	if base == 0 {
		return nil, 0
	}
	out := numutil.Round(score, 2)
	return &out, base
}

func itemFloat(item map[string]any, key string) *float64 {
	if item == nil {
		return nil
	}
	return finite(item[key])
}

func finitePtr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	return finite(*v)
}
