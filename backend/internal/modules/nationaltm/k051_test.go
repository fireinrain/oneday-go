package nationaltm

import (
	"math"
	"strings"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
)

func TestSingleHolderSeriesRightsParticipation(t *testing.T) {
	events := []klineadjust.Event{{Date: "20260201", Peigujia: 5, Peigu: 10}}
	vwapAt := func(string) float64 { return 10 }

	cases := []struct {
		name       string
		curr       float64
		wantCost   float64
		wantShares float64 // 被动新增
		wantActive float64
		wantP      float64
	}{
		{name: "未参与", curr: 100, wantCost: 9.5, wantShares: 0, wantActive: 0, wantP: 0},
		{name: "半额参与", curr: 150, wantCost: 8.0, wantShares: 50, wantActive: 0, wantP: 0.5},
		{name: "足额参与", curr: 200, wantCost: 7.25, wantShares: 100, wantActive: 0, wantP: 1},
		{name: "足额参与后主动增持", curr: 250, wantCost: 7.7, wantShares: 100, wantActive: 50, wantP: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := []map[string]any{
				{"end_date": "20260101", "hold_amount": 100.0},
				{"end_date": "20260202", "hold_amount": tc.curr},
			}
			holder := "中央汇金"
			series := CalcSingleHolderSeries(rows, vwapAt, events, holder)
			if len(series.States) != 2 {
				t.Fatalf("states = %d", len(series.States))
			}
			st := series.States[1]
			if math.Abs(st.EstCost-tc.wantCost) > 1e-6 {
				t.Fatalf("cost=%v want %v", st.EstCost, tc.wantCost)
			}
			if math.Abs(st.RightsShares-tc.wantShares) > 1e-6 || math.Abs(st.PassiveDelta-tc.wantShares) > 1e-6 {
				t.Fatalf("rights=%v passive=%v want %v", st.RightsShares, st.PassiveDelta, tc.wantShares)
			}
			if math.Abs(st.ActiveDelta-tc.wantActive) > 1e-6 {
				t.Fatalf("active=%v want %v", st.ActiveDelta, tc.wantActive)
			}
			if p := series.RightsParticipation["20260201"]; math.Abs(p-tc.wantP) > 1e-6 {
				t.Fatalf("participation=%v want %v", p, tc.wantP)
			}
			if st.ActualShares != tc.curr || st.FirstBuyDate == nil || *st.FirstBuyDate != "20260101" {
				t.Fatalf("meta shares=%v first=%v", st.ActualShares, st.FirstBuyDate)
			}
		})
	}
}

func TestSingleHolderSeriesDividendTax(t *testing.T) {
	events := []klineadjust.Event{{Date: "20260301", Fenhong: 10}}
	vwapAt := func(string) float64 { return 10 }
	rows := []map[string]any{
		{"end_date": "20260101", "hold_amount": 100.0},
		{"end_date": "20260302", "hold_amount": 100.0},
	}
	exempt := CalcSingleHolderSeries(rows, vwapAt, events, "中央汇金").States[1]
	if exempt.EstCost != 8.5 || exempt.DividendNet != 100 {
		t.Fatalf("exempt cost=%v div=%v, want 8.5/100", exempt.EstCost, exempt.DividendNet)
	}
	taxed := CalcSingleHolderSeries(rows, vwapAt, events, "某私募机构").States[1]
	if math.Abs(taxed.EstCost-8.6) > 1e-9 || math.Abs(taxed.DividendNet-90) > 1e-9 {
		t.Fatalf("taxed cost=%v div=%v, want 8.6/90", taxed.EstCost, taxed.DividendNet)
	}
	// 持有人视角事件：税后分红 9 元、配股按参与比例缩放。
	evs := holderEventsFor([]klineadjust.Event{
		{Date: "20260301", Fenhong: 10},
		{Date: "20260401", Peigu: 10, Peigujia: 5},
	}, "某私募机构", map[string]float64{"20260401": 0.5})
	if evs[0].Fenhong != 9 || evs[1].Peigu != 5 || evs[1].Peigujia != 5 {
		t.Fatalf("holder events = %+v", evs)
	}
	// 未参与配股时不能按足额配股口径把除权后价格还原回除权前；参与时才还原。
	rights := []klineadjust.Event{{Date: "20260401", Peigu: 10, Peigujia: 5}}
	noRightsAxis := holderEventsFor(rights, "中央汇金", map[string]float64{"20260401": 0})
	fullAxis := holderEventsFor(rights, "中央汇金", map[string]float64{"20260401": 1})
	if got := klineadjust.PriceToBasis(7.5, "20260301", "20260401", noRightsAxis); got != 7.5 {
		t.Fatalf("no-rights axis = %v, want 7.5 (reflect dilution)", got)
	}
	if got := klineadjust.PriceToBasis(7.5, "20260301", "20260401", fullAxis); math.Abs(got-10) > 1e-9 {
		t.Fatalf("full-rights axis = %v, want 10", got)
	}
}

func TestSingleHolderSeriesDedupesReportTypes(t *testing.T) {
	rows := []map[string]any{
		{"end_date": "20260101", "hold_amount": 100.0, "report_type": "TOP10_FLOAT"},
		{"end_date": "20260101", "hold_amount": 120.0, "report_type": "TOP10"},
		{"end_date": "20260201", "hold_amount": 120.0, "report_type": "TOP10_FLOAT"},
		{"end_date": "20260201", "hold_amount": 120.0, "report_type": "TOP10"},
	}
	series := CalcSingleHolderSeries(rows, func(string) float64 { return 10 }, nil, "中央汇金")
	if len(series.States) != 2 {
		t.Fatalf("states=%d", len(series.States))
	}
	if series.States[0].ActualShares != 120 || series.States[1].ActiveDelta != 0 {
		t.Fatalf("states=%+v", series.States)
	}
}

func TestChangeAnalysisSplitsPassiveAndActive(t *testing.T) {
	prev := map[string]any{"end_date": "20251231", "hold_amount": 100.0}
	row := map[string]any{"end_date": "20260106", "hold_amount": 200.0}
	state := HolderPeriodState{
		EndDate: "20260106", ActualShares: 200, FirstBuyDate: ptrString("20251231"),
		PassiveDelta: 100, BonusShares: 100, ActiveDelta: 0,
	}
	got := generateChangeAnalysis(row, prev, state, true, 4.75, 5, state.FirstBuyDate,
		map[int]float64{60: 5})
	if !strings.Contains(got, "送转/配股被动+100.00万股（送转100.00/配股0.00）") || strings.Contains(got, "增持") {
		t.Fatalf("split text = %s", got)
	}
	// 送转增加被主动减持抵消，披露净额不变。
	offset := state
	offset.ActiveDelta = -100
	rowSame := map[string]any{"end_date": "20260106", "hold_amount": 100.0}
	got = generateChangeAnalysis(rowSame, prev, offset, true, 4.75, 5, offset.FirstBuyDate,
		map[int]float64{60: 5})
	if !strings.Contains(got, "披露净额未变") || !strings.Contains(got, "主动-100.00万股") {
		t.Fatalf("offset text = %s", got)
	}
	// 主动增持叠加被动送转需分别列示。
	active := state
	active.ActiveDelta = 20
	rowPlus := map[string]any{"end_date": "20260106", "hold_amount": 220.0}
	got = generateChangeAnalysis(rowPlus, prev, active, true, 4.75, 5, active.FirstBuyDate,
		map[int]float64{60: 5})
	if !strings.Contains(got, "🔺 主动增持20.0%（含送转/配股被动+100.00万股）") {
		t.Fatalf("active+passive text = %s", got)
	}
}

func ptrString(s string) *string { return &s }
