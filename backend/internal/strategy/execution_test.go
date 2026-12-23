package strategy

import "testing"

func TestIsOneWordAndSealed(t *testing.T) {
	flat := map[string]any{"open": 10.0, "high": 10.0, "low": 10.0}
	if !IsOneWord(flat) {
		t.Error("无波动应为一字板形态")
	}
	if IsOneWord(map[string]any{"open": 10.0, "high": 10.5, "low": 9.8}) {
		t.Error("有波动不应是一字板")
	}
	if IsOneWord(map[string]any{"open": 10.0}) {
		t.Error("缺字段不应判定")
	}

	lp := 10.0
	if !IsSealedLimitUp(flat, 9.1, &lp) { // cap = 10.01，open 10 >= 9.99
		t.Error("应判定封死涨停")
	}
	if IsSealedLimitUp(flat, 10.0, &lp) { // cap = 11.0，open 10 < 10.98
		t.Error("未顶在涨停价不应判定封死")
	}
	if IsSealedLimitUp(flat, 9.1, nil) {
		t.Error("limitPct 为 nil 应返回 false")
	}
}

func TestGapThroughStop(t *testing.T) {
	if !IsGapThroughStop(map[string]any{"open": 9.4}, 10, -5) {
		t.Error("9.4 <= 9.5 应判跳空击穿")
	}
	if IsGapThroughStop(map[string]any{"open": 9.6}, 10, -5) {
		t.Error("9.6 > 9.5 不应判定")
	}
	if IsGapThroughStop(map[string]any{}, 10, -5) {
		t.Error("缺 open 不应判定")
	}
}

func TestBuyFillPrice(t *testing.T) {
	lp := 10.0
	if p := BuyFillPrice(map[string]any{"open": 10.0, "high": 10.0, "low": 10.0}, 9.1, &lp); p != nil {
		t.Error("封死涨停应买不进")
	}
	if p := BuyFillPrice(map[string]any{"open": 10.0, "high": 10.5, "low": 9.8}, 10.0, &lp); p == nil || *p != 10.0 {
		t.Errorf("正常开盘应可成交: %v", p)
	}
	if p := BuyFillPrice(map[string]any{"open": 11.0, "high": 11.5, "low": 10.8}, 10.0, &lp); p != nil {
		t.Error("开盘即涨停应买不到")
	}
}

func TestSellFillPrice(t *testing.T) {
	if px, reason := SellFillPrice(map[string]any{"open": 10, "high": 10, "low": 10}, 10, 9.0, nil); px != 9.0 || reason == "" {
		t.Errorf("一字板 = %v %q", px, reason)
	}
	if px, reason := SellFillPrice(map[string]any{"open": 9.4, "high": 9.9, "low": 9.2}, 10, 9.5, fp(-5)); px != 9.4 || reason != "跳空击穿止损(开盘价9.4)" {
		t.Errorf("跳空 = %v %q", px, reason)
	}
	if px, reason := SellFillPrice(map[string]any{"open": 9.8, "high": 10.2, "low": 9.6}, 10, 9.9, fp(-5)); px != 9.9 || reason != "" {
		t.Errorf("正常 = %v %q", px, reason)
	}
}

func TestNetPnLPct(t *testing.T) {
	if v := NetPnLPct(10, 11); v == nil || *v != 9.698 {
		t.Errorf("net = %v", v)
	}
	if NetPnLPct(0, 11) != nil || NetPnLPct(10, 0) != nil {
		t.Error("价格缺失应返回 nil")
	}
}
