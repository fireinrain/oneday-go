package strategy

import (
	"math"
	"strings"
	"testing"
)

func mfKlines(closes []float64) []map[string]any {
	out := make([]map[string]any, 0, len(closes))
	for i, c := range closes {
		vol := 100.0
		if i == len(closes)-1 {
			vol = 150.0 // 量比 1.5 → 量能健康档
		}
		out = append(out, map[string]any{"close": c, "volume": vol})
	}
	return out
}

// closesWithBoards 构造 22 根 K 线，末 n 根连续涨停。
func closesWithBoards(n int) []float64 {
	out := make([]float64, 22-n)
	for i := range out {
		out[i] = 10
	}
	v := 10.0
	for i := 0; i < n; i++ {
		v = math.Round(v*1.1*100) / 100
		out = append(out, v)
	}
	return out
}

func TestBoardCount(t *testing.T) {
	if got := boardCount(mfKlines(closesWithBoards(3)), "600000", ""); got != 3 {
		t.Fatalf("boardCount = %d, want 3", got)
	}
	if got := boardCount(mfKlines(closesWithBoards(0)), "600000", ""); got != 0 {
		t.Fatalf("boardCount = %d, want 0", got)
	}
}

func TestScoreOneModes(t *testing.T) {
	extra := map[string]any{
		"amount": 1e9, "turnover": 10.0, "first_seal": "093500",
		"break_count": 0, "seal_amt": 4e8,
	}

	// 3 板 + 发酵 + 主线 → 三板主攻，71 分。
	sig := scoreOne("20260105", "600000", "甲", mfKlines(closesWithBoards(3)), extra, "发酵", 100.0, 3, 3)
	if sig == nil || sig.Mode != mfModeCore || !sig.Tradeable || sig.Score != 71 {
		t.Fatalf("core = %+v", sig)
	}
	if !strings.Contains(sig.MetaJSON, `"board":3`) || !strings.Contains(sig.MetaJSON, `"vol_ratio":1.5`) {
		t.Fatalf("meta = %s", sig.MetaJSON)
	}

	// 5 板 → 五板陷阱，封顶 45，不可交易。
	sig = scoreOne("20260105", "600000", "甲", mfKlines(closesWithBoards(5)), extra, "发酵", 100.0, 3, 3)
	if sig == nil || sig.Mode != mfModeTrap || sig.Tradeable || sig.Score != 45 {
		t.Fatalf("trap = %+v", sig)
	}

	// 退潮期 3 板 → 退潮回避，封顶 40。
	sig = scoreOne("20260105", "600000", "甲", mfKlines(closesWithBoards(3)), extra, "退潮", 100.0, 3, 3)
	if sig == nil || sig.Mode != mfModeEbb || sig.Tradeable || sig.Score != 40 {
		t.Fatalf("ebb = %+v", sig)
	}

	// 2 板发酵 → 观察档，不可交易，封顶 55。
	sig = scoreOne("20260105", "600000", "甲", mfKlines(closesWithBoards(2)), extra, "发酵", 100.0, 3, 2)
	if sig == nil || sig.Mode != mfModeFerment || sig.Tradeable || sig.Score != 55 {
		t.Fatalf("ferment = %+v", sig)
	}

	// 2 板震荡 → 不出信号。
	if sig := scoreOne("20260105", "600000", "甲", mfKlines(closesWithBoards(2)), extra, "震荡", 100.0, 3, 2); sig != nil {
		t.Fatalf("震荡 2 板应无信号: %+v", sig)
	}

	// 4 板震荡 → 高标接力。
	sig = scoreOne("20260105", "600000", "甲", mfKlines(closesWithBoards(4)), extra, "震荡", 100.0, 3, 3)
	if sig == nil || sig.Mode != mfModeHigh || !sig.Tradeable || sig.Score != 63 {
		t.Fatalf("high = %+v", sig)
	}
}

func TestClusterOf(t *testing.T) {
	rows := []map[string]any{
		{"code": "600000", "industry": "银行"},
		{"code": "600001", "industry": "银行"},
		{"code": "600002", "industry": "其他"},
		{"code": "600003", "industry": ""},
	}
	got := clusterOf(rows)
	if got["600000"] != 2 || got["600001"] != 2 || got["600002"] != 1 || got["600003"] != 0 {
		t.Fatalf("cluster = %v", got)
	}
}
