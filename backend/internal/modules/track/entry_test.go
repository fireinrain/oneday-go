package track

import "testing"

func dailyRow(date string, dayIndex int, fields map[string]any) map[string]any {
	r := map[string]any{"date": date, "day_index": dayIndex}
	for k, v := range fields {
		r[k] = v
	}
	return r
}

func TestEntryShrinkStaple(t *testing.T) {
	rows := []map[string]any{
		dailyRow("d1", 1, map[string]any{"vol_ratio": 0.60, "pull_pct": -2.0, "is_staple": 1, "above_support": "half", "lower_shadow": 0.5, "close": 9.8, "low": 9.5}),
		dailyRow("d2", 2, map[string]any{"vol_ratio": 0.55, "pull_pct": -4.0, "is_staple": 1, "above_support": "half", "lower_shadow": 0.45, "close": 9.6, "low": 9.3}),
		dailyRow("d3", 3, map[string]any{"vol_ratio": 0.50, "pull_pct": -5.0, "is_staple": 1, "above_support": "half", "lower_shadow": 0.5, "close": 9.5, "low": 9.2}),
	}
	track := map[string]any{"avg_vol_ratio": 0.7, "zt_break_count": 0, "support_low": 9.0}
	sig := entryShrinkStaple(rows, track, 0)
	if sig == nil || sig["signal"] != "缩量回踩企稳" {
		t.Fatalf("sig = %v", sig)
	}
	if sig["price"] != 9.5 || sig["stop"] != 9.0 {
		t.Fatalf("sig = %v", sig)
	}
}

func TestEntryReversalMA5(t *testing.T) {
	rows := []map[string]any{
		dailyRow("d1", 1, map[string]any{"above_ma5": 0, "vol_ratio": 1.0}),
		dailyRow("d2", 2, map[string]any{"above_ma5": 0, "vol_ratio": 1.0}),
		dailyRow("d3", 3, map[string]any{"above_ma5": 1, "vol_ratio": 1.1, "close": 10.5, "low": 9.8, "lower_shadow": 0.35}),
	}
	track := map[string]any{"support_open": 9.0}
	sig := entryReversalMA5(rows, track, map[string]float64{"d3": 10.0}, 0)
	if sig == nil || sig["signal"] != "回马枪站上5日线" {
		t.Fatalf("sig = %v", sig)
	}
	if sig["score"] != 75.0 {
		t.Fatalf("score = %v, want 75", sig["score"])
	}
	if sig["stop"] != 9.0 {
		t.Fatalf("stop = %v, want 9（取支撑与 MA5 的较低者）", sig["stop"])
	}
}

func TestEntryFibWindow(t *testing.T) {
	rows := []map[string]any{
		dailyRow("d1", 4, map[string]any{"is_staple": 0}),
		dailyRow("d2", 5, map[string]any{"is_fib_window": 1, "is_staple": 1, "pull_pct": -5.0, "vol_ratio": 0.3, "lower_shadow": 0.1, "close": 9.0, "low": 8.8}),
	}
	sig := entryFibWindow(rows, nil, 0)
	if sig == nil || sig["signal"] != "斐波那契5天窗口" {
		t.Fatalf("sig = %v", sig)
	}
	if sig["score"] != 61.0 {
		t.Fatalf("score = %v, want 61", sig["score"])
	}
	if sig["stop"] != 8.8 {
		t.Fatalf("stop = %v", sig["stop"])
	}
}

func TestEntryBreakRewrap(t *testing.T) {
	rows := []map[string]any{
		dailyRow("d1", 1, map[string]any{"close": 10.0, "vol_ratio": 1.0, "low": 9.5}),
		dailyRow("d2", 2, map[string]any{"close": 10.2, "vol_ratio": 0.9, "low": 9.6}),
		dailyRow("d3", 3, map[string]any{"close": 10.6, "vol_ratio": 0.9, "low": 9.9}),
	}
	track := map[string]any{"zt_close": 10.0}
	sig := entryBreakRewrap(rows, track, 0)
	if sig == nil || sig["signal"] != "断板反包" {
		t.Fatalf("sig = %v", sig)
	}
	if sig["score"] != 75.0 || sig["stop"] != 9.5 {
		t.Fatalf("sig = %v", sig)
	}
}

func TestDetectEntry(t *testing.T) {
	rows := []map[string]any{
		dailyRow("d1", 1, map[string]any{"vol_ratio": 0.60, "pull_pct": -2.0, "is_staple": 1, "above_support": "half", "lower_shadow": 0.5, "close": 9.8, "low": 9.5}),
		dailyRow("d2", 2, map[string]any{"vol_ratio": 0.55, "pull_pct": -4.0, "is_staple": 1, "above_support": "half", "lower_shadow": 0.45, "close": 9.6, "low": 9.3}),
		dailyRow("d3", 3, map[string]any{"vol_ratio": 0.50, "pull_pct": -5.0, "is_staple": 1, "above_support": "half", "lower_shadow": 0.5, "close": 9.5, "low": 9.2}),
	}
	track := map[string]any{"avg_vol_ratio": 0.7, "zt_break_count": 0, "support_low": 9.0}
	if sig := DetectEntry(rows, track, nil, "主升", 0); sig == nil || sig["signal"] != "缩量回踩企稳" {
		t.Fatalf("sig = %v", sig)
	}
	// 退潮期 + 无窗口：不产生缩量/反包信号。
	if sig := DetectEntry(rows, track, nil, "退潮", 0); sig != nil {
		t.Fatalf("退潮期不应有信号: %v", sig)
	}
}

func TestClassifyCycle(t *testing.T) {
	cases := []struct {
		zt, dn, maxH int
		seal         float64
		amountChg    *float64
		want         string
	}{
		{50, 5, 5, 70, nil, "主升"},
		{40, 5, 3, 65, nil, "发酵"},
		{30, 5, 2, 60, nil, "震荡"},
		{50, 12, 5, 70, nil, "退潮"},
		{50, 5, 5, 70, ptrFloat(-2000), "退潮"},
		{10, 1, 1, 90, nil, "退潮"},
	}
	for _, tc := range cases {
		if got := ClassifyCycle(tc.zt, tc.dn, tc.seal, tc.maxH, tc.amountChg); got != tc.want {
			t.Errorf("ClassifyCycle(%d,%d,%v,%d,%v) = %s, want %s", tc.zt, tc.dn, tc.seal, tc.maxH, tc.amountChg, got, tc.want)
		}
	}
}

func TestCheckSequences(t *testing.T) {
	dist := []map[string]any{
		{"vol_ratio": 1.2, "pull_pct": -1.0},
		{"vol_ratio": 1.5, "pull_pct": -2.0},
		{"vol_ratio": 2.0, "pull_pct": -3.0},
	}
	if !CheckDistribution(dist) {
		t.Fatal("连续放量下跌应判派发")
	}
	if CheckDistribution(dist[:2]) {
		t.Fatal("不足 3 天不应判派发")
	}
	if !checkShrinkSequence([]map[string]any{{"vol_ratio": 0.5}, {"vol_ratio": 0.6}}, 2) {
		t.Fatal("缩量序列")
	}
	if !checkStapleSequence([]map[string]any{{"is_staple": 0}, {"is_staple": 1}}, 2) {
		t.Fatal("企稳序列")
	}
}

func ptrFloat(v float64) *float64 { return &v }
