package klineadjust

import (
	"math"
	"testing"
)

func almost(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

func TestSplitAndCashDividend(t *testing.T) {
	// 603596 2026-11-10：每 10 股转增 4.2 股，无现金分红。
	split := Event{Date: "20261110", Songzhuangu: 4.2}
	if c := CoeffOf(split); !almost(c.Mul, 1/1.42) || !almost(c.Add, 0) {
		t.Fatalf("split coeff = %+v", c)
	}
	if got := QFQ(27.11, "20261109", []Event{split}, "20261110"); !almost(got, 19.091549) {
		t.Fatalf("qfq pre = %.6f", got)
	}
	if got := QFQ(19.53, "20261110", []Event{split}, "20261110"); !almost(got, 19.53) {
		t.Fatalf("qfq post = %.6f", got)
	}
	if got := HFQ(19.53, "20261110", []Event{split}); !almost(got, 27.7326) {
		t.Fatalf("hfq post = %.6f", got)
	}
	if got := HFQ(27.11, "20261109", []Event{split}); !almost(got, 27.11) {
		t.Fatalf("hfq pre = %.6f", got)
	}

	// 每 10 股派 5 元（每股 0.5 元），无送转。
	div := Event{Date: "20250620", Fenhong: 5}
	if got := QFQ(10, "20250619", []Event{div}, "20250620"); !almost(got, 9.5) {
		t.Fatalf("qfq dividend = %.6f", got)
	}
	if got := HFQ(9.6, "20250620", []Event{div}); !almost(got, 10.1) {
		t.Fatalf("hfq dividend = %.6f", got)
	}
}

func TestRightsIssue(t *testing.T) {
	// 每 10 股配 3 股，配股价 5 元：P_after = (P + 1.5) / 1.3。
	rights := Event{Date: "20260101", Peigujia: 5, Peigu: 3}
	c := CoeffOf(rights)
	if !almost(c.Mul, 1/1.3) || !almost(c.Add, 1.5/1.3) {
		t.Fatalf("rights coeff = %+v", c)
	}
	if got := QFQ(10, "20251231", []Event{rights}, "20260101"); !almost(got, 11.5/1.3) {
		t.Fatalf("qfq rights = %.6f", got)
	}
	if got := HFQ(11.5/1.3, "20260101", []Event{rights}); !almost(got, 10) {
		t.Fatalf("hfq rights = %.6f", got)
	}
}

func TestCompositionAndAnchor(t *testing.T) {
	events := SortEvents([]Event{
		{Date: "20250101", Fenhong: 5},      // 拆股后每股派 0.5
		{Date: "20240101", Songzhuangu: 10}, // 每 10 股转增 10 股
		{Date: "20270101", Songzhuangu: 10}, // 尚未生效的未来事件
	})
	// 2023-12-31 原始价 10 元，到 2026-01-01 基准：先拆股（5），再扣现金红利（4.5）。
	if got := QFQ(10, "20231231", events, "20260101"); !almost(got, 4.5) {
		t.Fatalf("qfq composed = %.6f", got)
	}
	// 2025-01-01 之后原始价 4.5，回溯到最早基准：先加回现金红利 0.5，再乘 2 = 10。
	if got := HFQ(4.5, "20250102", events); !almost(got, 10) {
		t.Fatalf("hfq composed = %.6f", got)
	}
}

func TestReferenceCloseAndRows(t *testing.T) {
	events := []Event{{Date: "20261110", Songzhuangu: 4.2}}
	rows := []map[string]any{
		{"date": "20261109", "open": 27.5, "high": 28.0, "low": 27.0, "close": 27.11},
		{"date": "20261110", "open": 19.23, "high": 20.0, "low": 19.0, "close": 19.53},
	}
	raw := WithReferenceClose(rows, events)
	if _, ok := raw[0]["pre_close"]; ok {
		t.Fatal("first row should not have pre_close")
	}
	if got := raw[1]["pre_close"].(float64); !almost(got, 19.091549) {
		t.Fatalf("pre_close = %.6f", got)
	}
	if _, ok := rows[1]["pre_close"]; ok {
		t.Fatal("original rows must not be mutated")
	}

	qfq := AdjustRows(raw, events, "qfq", "20261110")
	if got := qfq[0]["close"].(float64); !almost(got, 19.091549) {
		t.Fatalf("qfq close = %.6f", got)
	}
	if got := qfq[1]["close"].(float64); !almost(got, 19.53) {
		t.Fatalf("qfq post close = %.6f", got)
	}
	if got := qfq[1]["pre_close"].(float64); !almost(got, 19.091549) {
		t.Fatalf("qfq pre_close = %.6f", got)
	}

	none := AdjustRows(raw, events, "none", "20261110")
	if got := none[0]["close"].(float64); !almost(got, 27.11) {
		t.Fatalf("none close = %.6f", got)
	}
}

func TestInBasisAndFromBasis(t *testing.T) {
	events := SortEvents([]Event{
		{Date: "20250620", Fenhong: 5},       // 除息 0.5 元
		{Date: "20261110", Songzhuangu: 4.2}, // 每 10 股转增 4.2 股
	})
	base := "20261109" // 27.11（转增前基准）
	// 转增日原始价 19.53，是不复权价；换回 11-09 基准应加回转增：19.53*1.42=27.7326。
	if got := InBasis(19.53, base, "20261110", events); !almost(got, 27.7326) {
		t.Fatalf("InBasis split = %.6f", got)
	}
	if got := FromBasis(27.7326, base, "20261110", events); !almost(got, 19.53) {
		t.Fatalf("FromBasis split = %.6f", got)
	}
	// 跨两次事件：2025-06-19 的原始价 10 换到 2026-11-10 基准，先除息再转增。
	want := (10.0 - 0.5) / 1.42
	if got := QFQ(10, "20250619", events, "20261110"); !almost(got, want) {
		t.Fatalf("qfq across = %.6f", got)
	}
	// 逆变换：2026-11-10 原始价 10 换回 2025-06-19 基准 = (10*1.42 + 0.5) = 14.7。
	if got := InBasis(10, "20250619", "20261110", events); !almost(got, 14.7) {
		t.Fatalf("InBasis across = %.6f", got)
	}
	// 基准日等于事件日时不撤销该事件。
	if got := InBasis(19.53, "20261110", "20261111", events); !almost(got, 19.53) {
		t.Fatalf("event on base date must not apply = %.6f", got)
	}
	// 事件日之后：原始价 19.53 是转增后价格，按 11-09 基准换算应还原为 27.7326。
	if got := InBasis(19.53, base, "20261110", events); !almost(got, 27.7326) {
		t.Fatalf("InBasis after event = %.6f", got)
	}
	// 往返一致。
	p := 12.34
	back := FromBasis(p, base, "20261110", events)
	if got := InBasis(back, base, "20261110", events); !almost(got, p) {
		t.Fatalf("round trip = %.6f want %.6f", got, p)
	}
}

func TestShareMultiplierAndBasisHelpers(t *testing.T) {
	events := []Event{
		{Code: "600000", Date: "20260106", Songzhuangu: 10}, // 10 转 10
		{Code: "600000", Date: "20260108", Fenhong: 10},     // 10 派 10
	}
	if got := ShareMultiplier("20260105", "20260106", events); got != 2 {
		t.Fatalf("share multiplier = %v, want 2", got)
	}
	if got := ShareMultiplier("20260105", "20260108", events); got != 2 {
		t.Fatalf("share multiplier (cash only) = %v, want 2", got)
	}
	if got := ShareMultiplier("20260106", "20260107", events); got != 1 {
		t.Fatalf("share multiplier empty range = %v, want 1", got)
	}
	// 01-06 原始价 5 换算到 01-05 基准为 10；01-05 原始价 10 换算到 01-06 基准为 5。
	if got := PriceToBasis(5, "20260105", "20260106", events); got != 10 {
		t.Fatalf("PriceToBasis later->base = %v, want 10", got)
	}
	if got := PriceToBasis(10, "20260106", "20260105", events); got != 5 {
		t.Fatalf("PriceToBasis earlier->base = %v, want 5", got)
	}
	// 成交量：除权前 100 股在 01-06 基准下为 200 股；除权后 200 股在 01-05 基准下为 100 股。
	if got := VolumeToBasis(100, "20260106", "20260105", events); got != 200 {
		t.Fatalf("VolumeToBasis earlier->base = %v, want 200", got)
	}
	if got := VolumeToBasis(200, "20260105", "20260106", events); got != 100 {
		t.Fatalf("VolumeToBasis later->base = %v, want 100", got)
	}
}
