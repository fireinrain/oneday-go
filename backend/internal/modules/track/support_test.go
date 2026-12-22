package track

import "testing"

func closeTo(t *testing.T, got, want float64) {
	t.Helper()
	if d := got - want; d > 1e-9 || d < -1e-9 {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestComputeSupports(t *testing.T) {
	// 正常板：四档取当日结构。
	got := ComputeSupports(10.0, 9.8, 9.5, fptr(9.0), fptr(8.8))
	for k, want := range map[string]float64{
		"support_close": 10.0, "support_half": 9.9, "support_open": 9.8, "support_low": 9.5,
	} {
		closeTo(t, got[k], want)
	}

	// 一字板：下档改用前一日结构。
	got = ComputeSupports(10, 10, 10, fptr(9.0), fptr(8.8))
	for k, want := range map[string]float64{
		"support_close": 10.0, "support_half": 9.5, "support_open": 9.0, "support_low": 8.8,
	} {
		closeTo(t, got[k], want)
	}

	// 一字板且无前一日数据：按比例下移。
	got = ComputeSupports(10, 10, 10, nil, nil)
	for k, want := range map[string]float64{
		"support_close": 10.0, "support_half": 9.85, "support_open": 9.7, "support_low": 9.409,
	} {
		closeTo(t, got[k], want)
	}
}

func TestNearestSupport(t *testing.T) {
	cases := []struct {
		close float64
		want  string
	}{
		{10.0, "close"}, {9.95, "half"}, {9.85, "open"}, {9.55, "low"}, {9.0, "broken"},
	}
	for _, tc := range cases {
		if got := NearestSupport(tc.close, 10.0, 9.9, 9.8, 9.5); got != tc.want {
			t.Errorf("NearestSupport(%v) = %s, want %s", tc.close, got, tc.want)
		}
	}
}

func TestSupportPrice(t *testing.T) {
	row := map[string]any{"support_close": 10.0, "support_half": 9.9, "support_open": 9.8, "support_low": 9.5}
	if SupportPrice("half", row) != 9.9 || SupportPrice("broken", row) != 0 {
		t.Fatal("SupportPrice 映射错误")
	}
}

func TestIsFibDay(t *testing.T) {
	for _, d := range []int{3, 5, 8, 13} {
		if !IsFibDay(d) {
			t.Errorf("%d 应为斐波那契窗口", d)
		}
	}
	if IsFibDay(4) {
		t.Error("4 不应是窗口")
	}
}

func TestCandlePatterns(t *testing.T) {
	if r := LowerShadowRatio(10, 10.2, 10.5, 9.0); r != 0.667 {
		t.Errorf("lower shadow = %v", r)
	}
	if LowerShadowRatio(10, 10, 10, 10) != 0 {
		t.Error("零振幅应为 0")
	}
	if !IsDoji(10, 10.05, 10.5, 9.5) {
		t.Error("小实体应为十字星")
	}
	if IsDoji(10, 10.8, 11, 9.5) {
		t.Error("大实体不应是十字星")
	}
	if !IsStaple(10, fptr(10.5), 10.2, 10.5, 9.0) {
		t.Error("长下影应判定企稳")
	}
	if !IsStaple(10, fptr(10.1), 10.2, 10.3, 9.9) {
		t.Error("小幅收跌应判定企稳")
	}
}

func TestComputeMA(t *testing.T) {
	got := ComputeMA([]float64{1, 2, 3, 4}, 2)
	if got[0] != nil {
		t.Fatal("首项应为 nil")
	}
	if got[1] != 1.5 || got[2] != 2.5 || got[3] != 3.5 {
		t.Fatalf("ma = %v", got)
	}
}

func TestDetectVolumePriceDivergence(t *testing.T) {
	// 价格走高、成交量走低 → 底背离（与原实现的方向定义一致）。
	if got := DetectVolumePriceDivergence([]float64{1, 2, 3, 4, 5}, []float64{9, 8, 7, 6, 5}, 5); got != "bullish_divergence" {
		t.Fatalf("got %s", got)
	}
	// 价格走低、成交量走高 → 顶背离。
	if got := DetectVolumePriceDivergence([]float64{5, 4, 3, 2, 1}, []float64{5, 6, 7, 8, 9}, 5); got != "bearish_divergence" {
		t.Fatalf("got %s", got)
	}
	if got := DetectVolumePriceDivergence([]float64{1, 2}, []float64{1, 2}, 5); got != "none" {
		t.Fatalf("样本不足应为 none: %s", got)
	}
}

func TestScoreToWinRate(t *testing.T) {
	closeTo(t, ScoreToWinRate(50), 0.30)
	closeTo(t, ScoreToWinRate(100), 0.65)
	closeTo(t, ScoreToWinRate(80), 0.51)
	closeTo(t, ScoreToWinRate(10), 0.30)
}

func TestKellyFraction(t *testing.T) {
	cases := []struct {
		entry, stop, target, p float64
		reason                 string
		half, position, odds   float64
	}{
		{10, 9.5, 12, 0.51, "half_kelly", 0.1938, 0.1938, 4.0},
		{10, 9.99, 20, 0.65, "half_kelly_capped", 0.3248, 0.3, 1000.0},
		{10, 9.5, 10.2, 0.3, "no_edge", -0.725, 0, 0.4},
		{10, 10, 12, 0.51, "risk_or_reward_invalid", 0, 0, 0},
	}
	for _, tc := range cases {
		got := KellyFraction(tc.entry, tc.stop, tc.target, tc.p)
		if got["reason"] != tc.reason {
			t.Errorf("reason = %v, want %s", got["reason"], tc.reason)
		}
		closeTo(t, got["kelly_half"].(float64), tc.half)
		closeTo(t, got["position_pct"].(float64), tc.position)
		closeTo(t, got["odds_ratio"].(float64), tc.odds)
	}
}

func fptr(v float64) *float64 { return &v }
