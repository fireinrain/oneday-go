package strategy

import "testing"

func fp(v float64) *float64 { return &v }
func ip(v int) *int         { return &v }

func TestLimitPct(t *testing.T) {
	cases := map[string]float64{
		"600000": 10, "000001": 10, "300001": 20, "301001": 20,
		"688001": 20, "689001": 20, "830001": 10,
	}
	for code, want := range cases {
		if got := LimitPct(code, ""); got != want {
			t.Errorf("LimitPct(%s) = %v, want %v", code, got, want)
		}
	}
	// ST 不降档。
	if LimitPct("600000", "*ST测试") != 10 {
		t.Error("ST 不应降档")
	}
}

func TestBoardAndST(t *testing.T) {
	if !IsTradableBoard("600000") || IsTradableBoard("688001") || IsTradableBoard("830001") {
		t.Error("IsTradableBoard")
	}
	if !IsAShare("688001") || IsAShare("830001") {
		t.Error("IsAShare")
	}
	if !IsST("*st测试") || IsST("浦发银行") {
		t.Error("IsST")
	}
}

func TestSmallFactors(t *testing.T) {
	if !IsLowFloat(fp(49e8)) || IsLowFloat(fp(51e8)) || IsLowFloat(nil) {
		t.Error("IsLowFloat")
	}
	if v := MarginPct(fp(11), fp(10)); v == nil || *v != 10 {
		t.Errorf("MarginPct = %v", v)
	}
	if MarginPct(fp(11), nil) != nil {
		t.Error("缺少前收应返回 nil")
	}
	if a, b, ok := ParseUpCount("3/4"); !ok || a != 3 || b != 4 {
		t.Errorf("ParseUpCount = %d %d %v", a, b, ok)
	}
	if _, _, ok := ParseUpCount("bad"); ok {
		t.Error("非法格式")
	}
	if v := SealTimeSeconds("093000"); v == nil || *v != 300 {
		t.Errorf("SealTimeSeconds = %v", v)
	}
	if v := SealTimeSeconds("092000"); v == nil || *v != 0 {
		t.Errorf("早于 09:25 应夹到 0: %v", v)
	}
	if SealTimeSeconds("abc") != nil {
		t.Error("非法时间")
	}
	if v := VolumeRatio(fp(2), fp(4)); v == nil || *v != 0.5 {
		t.Errorf("VolumeRatio = %v", v)
	}
	if VolumeRatio(fp(2), nil) != nil {
		t.Error("缺均换手应 nil")
	}
}

func TestAmountRankOf(t *testing.T) {
	items := []map[string]any{{"amount": 10.0}, {"amount": 30.0}, {"amount": 20.0}}
	if r := AmountRankOf(fp(20), items); r != 2 {
		t.Errorf("rank = %d", r)
	}
	if r := AmountRankOf(nil, items); r != 4 {
		t.Errorf("nil rank = %d", r)
	}
}

func TestPackMeta(t *testing.T) {
	got := PackMeta(map[string]any{"a": 1, "b": nil, "c": "<x>"})
	if got != `{"a":1,"c":"<x>"}` {
		t.Errorf("PackMeta = %s", got)
	}
}

func TestNextPrevBusinessDay(t *testing.T) {
	dates := []string{"20260105", "20260106", "20260107"}
	if NextBusinessDay(dates, "20260105") != "20260106" || NextBusinessDay(dates, "20260107") != "" {
		t.Error("NextBusinessDay")
	}
	if PrevBusinessDay(dates, "20260106") != "20260105" || PrevBusinessDay(dates, "20260105") != "" {
		t.Error("PrevBusinessDay")
	}
}
