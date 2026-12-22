package auction

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
)

func assertJSONEqual(t *testing.T, name, wantJSON string, got any) {
	t.Helper()
	var want any
	if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
		t.Fatalf("%s: 期望值不是合法 JSON: %v", name, err)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("%s: 结果无法序列化: %v", name, err)
	}
	var have any
	if err := json.Unmarshal(raw, &have); err != nil {
		t.Fatalf("%s: 结果不是合法 JSON: %v", name, err)
	}
	if diffs := diffJSON(name, want, have, nil); len(diffs) > 0 {
		if len(diffs) > 12 {
			diffs = diffs[:12]
		}
		t.Errorf("%s 有 %d 处差异:\n  %s", name, len(diffs), joinDiffs(diffs))
	}
}

func joinDiffs(diffs []string) string {
	out := ""
	for i, d := range diffs {
		if i > 0 {
			out += "\n  "
		}
		out += d
	}
	return out
}

func diffJSON(path string, want, got any, out []string) []string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return append(out, path+": 类型不是对象")
		}
		for k := range w {
			if _, ok := g[k]; !ok {
				out = append(out, path+"."+k+": Go 缺失")
			}
		}
		for k := range g {
			if _, ok := w[k]; !ok {
				out = append(out, path+"."+k+": Go 多出")
			}
		}
		for k, wv := range w {
			if gv, ok := g[k]; ok {
				out = diffJSON(path+"."+k, wv, gv, out)
			}
		}
	case []any:
		g, ok := got.([]any)
		if !ok || len(w) != len(g) {
			return append(out, path+": 数组不同")
		}
		for i := range w {
			out = diffJSON(fmt.Sprintf("%s[%d]", path, i), w[i], g[i], out)
		}
	case float64:
		g, ok := got.(float64)
		if !ok || math.Abs(w-g) > 1e-6 {
			out = append(out, fmt.Sprintf("%s: 期望 %v，实际 %v", path, w, got))
		}
	default:
		if !reflect.DeepEqual(want, got) {
			out = append(out, fmt.Sprintf("%s: 期望 %v，实际 %v", path, want, got))
		}
	}
	return out
}

func TestPriceFeaturesParity1(t *testing.T) {
	var rows []map[string]any
	if err := json.Unmarshal([]byte(`[{"date": "20260101", "close": 10.1, "high": 10.3}, {"date": "20260102", "close": 10.2, "high": 10.4}, {"date": "20260103", "close": 10.3, "high": null}, {"date": "20260104", "close": 10.4, "high": 10.6}, {"date": "20260105", "close": 10.5, "high": 10.7}, {"date": "20260106", "close": 10.6, "high": null}, {"date": "20260107", "close": 10.7, "high": 10.9}, {"date": "20260108", "close": 10.8, "high": 11.0}, {"date": "20260109", "close": 10.9, "high": null}, {"date": "20260110", "close": 11.0, "high": 11.2}, {"date": "20260111", "close": 11.1, "high": 11.3}, {"date": "20260112", "close": 11.2, "high": null}, {"date": "20260113", "close": 11.3, "high": 11.5}, {"date": "20260114", "close": 11.4, "high": 11.6}, {"date": "20260115", "close": 11.5, "high": null}, {"date": "20260116", "close": 11.6, "high": 11.8}, {"date": "20260117", "close": 11.7, "high": 11.9}, {"date": "20260118", "close": 11.8, "high": null}, {"date": "20260119", "close": 11.9, "high": 12.1}, {"date": "20260120", "close": 12.0, "high": 12.2}, {"date": "20260121", "close": 12.1, "high": null}, {"date": "20260122", "close": 12.2, "high": 12.4}, {"date": "20260123", "close": 12.3, "high": 12.5}, {"date": "20260124", "close": 12.4, "high": null}, {"date": "20260125", "close": 12.5, "high": 12.7}, {"date": "20260126", "close": 12.6, "high": 12.8}, {"date": "20260127", "close": 12.7, "high": null}, {"date": "20260128", "close": 12.8, "high": 13.0}, {"date": "20260129", "close": 12.9, "high": 13.1}, {"date": "20260130", "close": 13.0, "high": null}]`), &rows); err != nil {
		t.Fatal(err)
	}
	got := PriceFeatures("600000", rows, "20260120")
	assertJSONEqual(t, "pf1", `{"ret_1d": 0.0085, "ret_3d": 0.0259, "ret_5d": 0.0439, "ret_10d": 0.0917, "ret_20d": null, "close_vs_ma5": 0.0171, "dist_20d_high": -0.0165, "limit_up_streak": 0, "volatility_10d": 0.0088, "volatility_20d": 0.0092, "kline_n": 19}`, got)
}

func TestPriceFeaturesParity2(t *testing.T) {
	var rows []map[string]any
	if err := json.Unmarshal([]byte(`[{"date": "20260201", "close": 10.0, "high": 10.1}, {"date": "20260202", "close": 10.0, "high": 10.1}, {"date": "20260203", "close": 10.0, "high": 10.1}, {"date": "20260204", "close": 10.0, "high": 10.1}, {"date": "20260205", "close": 10.0, "high": 10.1}, {"date": "20260206", "close": 10.0, "high": 10.1}, {"date": "20260207", "close": 10.0, "high": 10.1}, {"date": "20260208", "close": 10.0, "high": 10.1}, {"date": "20260209", "close": 10.0, "high": 10.1}, {"date": "20260210", "close": 10.0, "high": 10.1}, {"date": "20260211", "close": 10.0, "high": 10.1}, {"date": "20260212", "close": 10.0, "high": 10.1}, {"date": "20260213", "close": 10.0, "high": 10.1}, {"date": "20260214", "close": 10.0, "high": 10.1}, {"date": "20260215", "close": 10.0, "high": 10.1}, {"date": "20260216", "close": 10.0, "high": 10.1}, {"date": "20260217", "close": 10.0, "high": 10.1}, {"date": "20260218", "close": 10.0, "high": 10.1}, {"date": "20260219", "close": 10.0, "high": 10.1}, {"date": "20260220", "close": 10.0, "high": 10.1}, {"date": "20260221", "close": 10.0, "high": 10.1}, {"date": "20260222", "close": 10.0, "high": 10.1}, {"date": "20260223", "close": 10.0, "high": 10.1}, {"date": "20260224", "close": 10.0, "high": 10.1}, {"date": "20260225", "close": 10.0, "high": 10.1}, {"date": "20260226", "close": 10.0, "high": 10.1}, {"date": "20260227", "close": 10.0, "high": 10.1}, {"date": "20260228", "close": 12.0, "high": 12.1}, {"date": "20260229", "close": 14.4, "high": 14.5}, {"date": "20260230", "close": 17.28, "high": 17.38}]`), &rows); err != nil {
		t.Fatal(err)
	}
	got := PriceFeatures("300001", rows, nil)
	assertJSONEqual(t, "pf2", `{"ret_1d": 0.2, "ret_3d": 0.728, "ret_5d": 0.728, "ret_10d": 0.728, "ret_20d": 0.728, "close_vs_ma5": 0.3568, "dist_20d_high": -0.0058, "limit_up_streak": 3, "volatility_10d": 0.06, "volatility_20d": 0.03, "kline_n": 30}`, got)
}

func TestPriceFeaturesParity3(t *testing.T) {
	var rows []map[string]any
	if err := json.Unmarshal([]byte(`[{"date": "20260301", "close": "bad"}, {"date": "20260302", "close": -1}, {"date": "20260303", "close": 12, "high": "x"}, {"date": "20260304", "close": 13, "high": 13.5}]`), &rows); err != nil {
		t.Fatal(err)
	}
	got := PriceFeatures("600000", rows, nil)
	assertJSONEqual(t, "pf3", `{"ret_1d": 0.0833, "ret_3d": null, "ret_5d": null, "ret_10d": null, "ret_20d": null, "close_vs_ma5": null, "dist_20d_high": -0.037, "limit_up_streak": 0, "volatility_10d": 0.0833, "volatility_20d": 0.0833, "kline_n": 2}`, got)
}

func TestAQSV2Parity1(t *testing.T) {
	var item map[string]any
	if err := json.Unmarshal([]byte(`{"code": "300001", "name": "测试", "gap_pct": 2.0, "vol_vs5": 1.8, "vol_vs5_n": 5, "amount_ffmv_pct": 0.08, "amount": 10000000.0, "gap_chg_pp": 0.8, "industry_gap_pct": 1.2, "ret_3d": 0.03, "ret_5d": 0.05, "ret_10d": 0.08, "ret_20d": 0.12, "close_vs_ma5": 0.02, "dist_20d_high": -0.05, "limit_up_streak": 2, "volatility_10d": 0.04, "volatility_20d": 0.05, "excess_ret_5d": 0.03, "price": 10.5, "pre_close": 10.0, "open": 10.2}`), &item); err != nil {
		t.Fatal(err)
	}
	got := AQSV2(item, nil, 0.5)
	assertJSONEqual(t, "v2-1", `{"aqs_score": 68.5, "aqs_score_raw": 68.5, "aqs_signal": 44.5, "aqs_signal_max": 60.0, "aqs_signal_filled": 0.0, "aqs_signal_scored": 44.5, "aqs_history": 40.0, "aqs_history_max": 40.0, "aqs_history_filled": 0.0, "aqs_history_scored": 40.0, "aqs_risk": 16.0, "aqs_risk_overheat": 4.0, "aqs_risk_limitup": 6.0, "aqs_risk_volatility": 6.0, "aqs_risk_weakness": 0.0, "aqs_max": 100.0, "aqs_coverage": 1.0, "aqs_filled_weight": 0.0, "aqs_neutral_fill": 0.0, "aqs_missing_dims": [], "aqs_risk_coverage": 1.0, "aqs_rankable": true, "aqs_liquidity_ok": true, "aqs_limit_pct": 20.0, "aqs_limit_price": 12.0, "aqs_open_limit_up": false, "aqs_st": false, "aqs_tradable": true, "aqs_overheat_consensus": false, "aqs_overheat_reasons": [], "aqs_candidate": true, "aqs_candidate_blockers": [], "vol_vs5_n": 5, "vol_vs5_shrunk": 1.5714, "vol_vs5_low_conf": false, "gap_norm_pct": 1.0}`, got)
}

func TestAQSV2Parity2(t *testing.T) {
	var item map[string]any
	if err := json.Unmarshal([]byte(`{"code": "600000", "gap_pct": -1.0, "amount": 1000000.0, "limit_pct": 10}`), &item); err != nil {
		t.Fatal(err)
	}
	got := AQSV2(item, nil, 0.5)
	assertJSONEqual(t, "v2-2", `{"aqs_score": 42.25, "aqs_score_raw": 42.25, "aqs_signal": 2.25, "aqs_signal_max": 20.0, "aqs_signal_filled": 20.0, "aqs_signal_scored": 22.25, "aqs_history": 0.0, "aqs_history_max": 0.0, "aqs_history_filled": 20.0, "aqs_history_scored": 20.0, "aqs_risk": 0.0, "aqs_risk_overheat": 0.0, "aqs_risk_limitup": 0.0, "aqs_risk_volatility": 0.0, "aqs_risk_weakness": 0.0, "aqs_max": 20.0, "aqs_coverage": 0.2, "aqs_filled_weight": 80.0, "aqs_neutral_fill": 40.0, "aqs_missing_dims": ["vol_vs5", "amount_ffmv", "gap_chg", "industry", "trend_3_5", "trend_10", "excess_5d", "ma_pos"], "aqs_risk_coverage": 0.0, "aqs_rankable": false, "aqs_liquidity_ok": false, "aqs_limit_pct": 10, "aqs_limit_price": null, "aqs_open_limit_up": false, "aqs_st": false, "aqs_tradable": false, "aqs_overheat_consensus": false, "aqs_overheat_reasons": [], "aqs_candidate": false, "aqs_candidate_blockers": ["正向覆盖不足(20/100)", "风险维度缺失(0%)", "竞价额<200万", "不可成交条件"], "vol_vs5_n": null, "vol_vs5_shrunk": null, "vol_vs5_low_conf": false, "gap_norm_pct": -1.0}`, got)
}

func TestAQSV2Parity3(t *testing.T) {
	var item map[string]any
	if err := json.Unmarshal([]byte(`{"code": "600001", "name": "ST测试", "price": 11.0, "pre_close": 10.0, "amount": 5000000.0, "gap_pct": 10, "vol_vs5": 0.4, "vol_vs5_n": 1}`), &item); err != nil {
		t.Fatal(err)
	}
	got := AQSV2(item, nil, 0.5)
	assertJSONEqual(t, "v2-3", `{"aqs_score": 42.25, "aqs_score_raw": 42.25, "aqs_signal": 7.25, "aqs_signal_max": 30.0, "aqs_signal_filled": 15.0, "aqs_signal_scored": 22.25, "aqs_history": 0.0, "aqs_history_max": 0.0, "aqs_history_filled": 20.0, "aqs_history_scored": 20.0, "aqs_risk": 0.0, "aqs_risk_overheat": 0.0, "aqs_risk_limitup": 0.0, "aqs_risk_volatility": 0.0, "aqs_risk_weakness": 0.0, "aqs_max": 30.0, "aqs_coverage": 0.3, "aqs_filled_weight": 70.0, "aqs_neutral_fill": 35.0, "aqs_missing_dims": ["amount_ffmv", "gap_chg", "industry", "trend_3_5", "trend_10", "excess_5d", "ma_pos"], "aqs_risk_coverage": 0.0, "aqs_rankable": false, "aqs_liquidity_ok": true, "aqs_limit_pct": 10.0, "aqs_limit_price": 11.0, "aqs_open_limit_up": true, "aqs_st": true, "aqs_tradable": false, "aqs_overheat_consensus": false, "aqs_overheat_reasons": [], "aqs_candidate": false, "aqs_candidate_blockers": ["正向覆盖不足(30/100)", "风险维度缺失(0%)", "ST", "竞价涨停开", "不可成交条件"], "vol_vs5_n": 1, "vol_vs5_shrunk": 0.8, "vol_vs5_low_conf": true, "gap_norm_pct": 10.0}`, got)
}

func TestAQSV2Parity4(t *testing.T) {
	var item map[string]any
	if err := json.Unmarshal([]byte(`{"code": "300001", "name": "测试", "gap_pct": 2.0, "vol_vs5": 1.8, "vol_vs5_n": 5, "amount_ffmv_pct": 0.08, "amount": 10000000.0, "gap_chg_pp": 0.8, "industry_gap_pct": 1.2, "ret_3d": 0.03, "ret_5d": 0.05, "ret_10d": 0.08, "ret_20d": 0.12, "close_vs_ma5": 0.02, "dist_20d_high": -0.05, "limit_up_streak": 2, "volatility_10d": 0.04, "volatility_20d": 0.05, "excess_ret_5d": 0.03, "price": 10.5, "pre_close": 10.0, "open": 10.2}`), &item); err != nil {
		t.Fatal(err)
	}
	var priors map[string]float64
	if err := json.Unmarshal([]byte(`{"gap": 0.8, "trend_10": 0.6}`), &priors); err != nil {
		t.Fatal(err)
	}
	got := AQSV2(item, priors, 0.5)
	assertJSONEqual(t, "v2-4", `{"aqs_score": 68.5, "aqs_score_raw": 68.5, "aqs_signal": 44.5, "aqs_signal_max": 60.0, "aqs_signal_filled": 0.0, "aqs_signal_scored": 44.5, "aqs_history": 40.0, "aqs_history_max": 40.0, "aqs_history_filled": 0.0, "aqs_history_scored": 40.0, "aqs_risk": 16.0, "aqs_risk_overheat": 4.0, "aqs_risk_limitup": 6.0, "aqs_risk_volatility": 6.0, "aqs_risk_weakness": 0.0, "aqs_max": 100.0, "aqs_coverage": 1.0, "aqs_filled_weight": 0.0, "aqs_neutral_fill": 0.0, "aqs_missing_dims": [], "aqs_risk_coverage": 1.0, "aqs_rankable": true, "aqs_liquidity_ok": true, "aqs_limit_pct": 20.0, "aqs_limit_price": 12.0, "aqs_open_limit_up": false, "aqs_st": false, "aqs_tradable": true, "aqs_overheat_consensus": false, "aqs_overheat_reasons": [], "aqs_candidate": true, "aqs_candidate_blockers": [], "vol_vs5_n": 5, "vol_vs5_shrunk": 1.5714, "vol_vs5_low_conf": false, "gap_norm_pct": 1.0}`, got)
}

func TestAQSV2BatchParity(t *testing.T) {
	var items []map[string]any
	if err := json.Unmarshal([]byte(`[{"code": "600000", "gap_pct": 1.0, "vol_vs5": 2.0, "vol_vs5_n": 5, "amount": 8000000.0, "gap_chg_pp": 0.5, "ret_5d": 0.04, "ret_10d": 0.06, "ret_20d": 0.1, "close_vs_ma5": 0.01, "dist_20d_high": -0.04, "limit_up_streak": 1, "volatility_10d": 0.03, "volatility_20d": 0.04, "excess_ret_5d": 0.02, "price": 10.0, "pre_close": 9.8, "amount_ffmv_pct": 0.03}, {"code": "300001", "gap_pct": 3.0, "vol_vs5": 1.2, "vol_vs5_n": 4, "amount": 20000000.0, "ret_5d": 0.12, "ret_10d": 0.2, "ret_20d": 0.4, "limit_up_streak": 4, "volatility_10d": 0.09, "price": 20.0, "pre_close": 19.0}, {"code": "600002", "gap_pct": -2.0, "vol_vs5": 0.6, "vol_vs5_n": 2, "amount": 1000000.0, "ret_5d": -0.12, "price": 5.0, "pre_close": 5.1}, {"code": "600003", "gap_pct": 0.5, "vol_vs5": null, "vol_vs5_n": null, "amount": 4000000.0, "price": 8.0, "pre_close": 7.9}]`), &items); err != nil {
		t.Fatal(err)
	}
	AQSV2Batch(items, 0.5)
	got := make([]map[string]any, 0, len(items))
	keys := []string{"aqs_score", "aqs_pct", "aqs_decile", "aqs_rank", "aqs_rankable", "aqs_candidate", "vol_vs5_prior", "vol_vs5_shrunk"}
	for _, it := range items {
		row := map[string]any{}
		for _, k := range keys {
			row[k] = it[k]
		}
		got = append(got, row)
	}
	assertJSONEqual(t, "batch", `[{"aqs_score": 64.5, "aqs_pct": null, "aqs_decile": null, "aqs_rank": null, "aqs_rankable": false, "aqs_candidate": false, "vol_vs5_prior": 2.0, "vol_vs5_shrunk": 2.0}, {"aqs_score": 25.75, "aqs_pct": null, "aqs_decile": null, "aqs_rank": null, "aqs_rankable": false, "aqs_candidate": false, "vol_vs5_prior": 1.2, "vol_vs5_shrunk": 1.2}, {"aqs_score": 37.75, "aqs_pct": null, "aqs_decile": null, "aqs_rank": null, "aqs_rankable": false, "aqs_candidate": false, "vol_vs5_prior": 2.0, "vol_vs5_shrunk": 1.3}, {"aqs_score": 52.5, "aqs_pct": null, "aqs_decile": null, "aqs_rank": null, "aqs_rankable": false, "aqs_candidate": false, "vol_vs5_prior": 2.0, "vol_vs5_shrunk": null}]`, got)
}
