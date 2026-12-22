package auction

import (
	"math"
	"testing"
)

func fp(v float64) *float64 { return &v }

func gapNoLimit(v *float64) *float64 { return ScoreGap(v, nil) }

func checkScore(t *testing.T, name string, got, want *float64) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Errorf("%s = %v, want nil", name, *got)
		}
		return
	}
	if got == nil || math.Abs(*got-*want) > 1e-9 {
		t.Errorf("%s = %v, want %v", name, got, *want)
	}
}

func TestScoreGap(t *testing.T) {
	checkScore(t, "ScoreGap None", gapNoLimit(nil), nil)
	checkScore(t, "ScoreGap -3", gapNoLimit(fp(-3.0)), fp(0.0))
	checkScore(t, "ScoreGap -1", gapNoLimit(fp(-1.0)), fp(3.0))
	checkScore(t, "ScoreGap 0.3", gapNoLimit(fp(0.3)), fp(8.0))
	checkScore(t, "ScoreGap 1.0", gapNoLimit(fp(1.0)), fp(16.0))
	checkScore(t, "ScoreGap 2.0", gapNoLimit(fp(2.0)), fp(20.0))
	checkScore(t, "ScoreGap 3.0", gapNoLimit(fp(3.0)), fp(15.0))
	checkScore(t, "ScoreGap 5.0", gapNoLimit(fp(5.0)), fp(8.0))
	checkScore(t, "ScoreGap 10.0", gapNoLimit(fp(10.0)), fp(3.0))
}

func TestScoreGapLimit(t *testing.T) {
	checkScore(t, "ScoreGapLimit None", func(v *float64) *float64 { return ScoreGap(v, fp(20)) }(nil), nil)
	checkScore(t, "ScoreGapLimit 2.5", func(v *float64) *float64 { return ScoreGap(v, fp(20)) }(fp(2.5)), fp(16.0))
	checkScore(t, "ScoreGapLimit 5.0", func(v *float64) *float64 { return ScoreGap(v, fp(20)) }(fp(5.0)), fp(15.0))
	checkScore(t, "ScoreGapLimit 10.0", func(v *float64) *float64 { return ScoreGap(v, fp(20)) }(fp(10.0)), fp(8.0))
}

func TestScoreVolVs5(t *testing.T) {
	checkScore(t, "ScoreVolVs5 None", ScoreVolVs5(nil), nil)
	checkScore(t, "ScoreVolVs5 0.4", ScoreVolVs5(fp(0.4)), fp(0.0))
	checkScore(t, "ScoreVolVs5 0.8", ScoreVolVs5(fp(0.8)), fp(4.0))
	checkScore(t, "ScoreVolVs5 1.2", ScoreVolVs5(fp(1.2)), fp(7.0))
	checkScore(t, "ScoreVolVs5 1.8", ScoreVolVs5(fp(1.8)), fp(10.0))
	checkScore(t, "ScoreVolVs5 2.5", ScoreVolVs5(fp(2.5)), fp(13.0))
	checkScore(t, "ScoreVolVs5 4", ScoreVolVs5(fp(4.0)), fp(16.0))
	checkScore(t, "ScoreVolVs5 6", ScoreVolVs5(fp(6.0)), fp(18.0))
	checkScore(t, "ScoreVolVs5 12", ScoreVolVs5(fp(12.0)), fp(20.0))
	checkScore(t, "ScoreVolVs5 nan", ScoreVolVs5(fp(math.NaN())), nil)
	checkScore(t, "ScoreVolVs5 inf", ScoreVolVs5(fp(math.Inf(1))), nil)
}

func TestScoreAmountFFMV(t *testing.T) {
	checkScore(t, "ScoreAmountFFMV None", ScoreAmountFFMV(nil), nil)
	checkScore(t, "ScoreAmountFFMV 0.003", ScoreAmountFFMV(fp(0.003)), fp(0.0))
	checkScore(t, "ScoreAmountFFMV 0.008", ScoreAmountFFMV(fp(0.008)), fp(3.0))
	checkScore(t, "ScoreAmountFFMV 0.015", ScoreAmountFFMV(fp(0.015)), fp(6.0))
	checkScore(t, "ScoreAmountFFMV 0.04", ScoreAmountFFMV(fp(0.04)), fp(10.0))
	checkScore(t, "ScoreAmountFFMV 0.08", ScoreAmountFFMV(fp(0.08)), fp(14.0))
	checkScore(t, "ScoreAmountFFMV 0.15", ScoreAmountFFMV(fp(0.15)), fp(17.0))
	checkScore(t, "ScoreAmountFFMV 0.3", ScoreAmountFFMV(fp(0.3)), fp(20.0))
	checkScore(t, "ScoreAmountFFMV 0.7", ScoreAmountFFMV(fp(0.7)), fp(17.0))
	checkScore(t, "ScoreAmountFFMV 1.2", ScoreAmountFFMV(fp(1.2)), fp(12.0))
	checkScore(t, "ScoreAmountFFMV 5", ScoreAmountFFMV(fp(5.0)), fp(12.0))
}

func TestScoreTurnover(t *testing.T) {
	checkScore(t, "ScoreTurnover None", ScoreTurnover(nil), nil)
	checkScore(t, "ScoreTurnover 0.005", ScoreTurnover(fp(0.005)), fp(0.0))
	checkScore(t, "ScoreTurnover 0.02", ScoreTurnover(fp(0.02)), fp(4.0))
	checkScore(t, "ScoreTurnover 0.04", ScoreTurnover(fp(0.04)), fp(8.0))
	checkScore(t, "ScoreTurnover 0.08", ScoreTurnover(fp(0.08)), fp(12.0))
	checkScore(t, "ScoreTurnover 0.15", ScoreTurnover(fp(0.15)), fp(15.0))
	checkScore(t, "ScoreTurnover 0.25", ScoreTurnover(fp(0.25)), fp(12.0))
	checkScore(t, "ScoreTurnover 0.5", ScoreTurnover(fp(0.5)), fp(8.0))
}

func TestScoreAmount(t *testing.T) {
	checkScore(t, "ScoreAmount None", ScoreAmount(nil), nil)
	checkScore(t, "ScoreAmount 100000.0", ScoreAmount(fp(100000.0)), fp(0.0))
	checkScore(t, "ScoreAmount 400000.0", ScoreAmount(fp(400000.0)), fp(0.0))
	checkScore(t, "ScoreAmount 800000.0", ScoreAmount(fp(800000.0)), fp(2.0))
	checkScore(t, "ScoreAmount 2000000.0", ScoreAmount(fp(2000000.0)), fp(4.0))
	checkScore(t, "ScoreAmount 4000000.0", ScoreAmount(fp(4000000.0)), fp(6.0))
	checkScore(t, "ScoreAmount 8000000.0", ScoreAmount(fp(8000000.0)), fp(8.0))
	checkScore(t, "ScoreAmount 20000000.0", ScoreAmount(fp(20000000.0)), fp(9.0))
	checkScore(t, "ScoreAmount 50000000.0", ScoreAmount(fp(50000000.0)), fp(10.0))
}

func TestScoreGapChg(t *testing.T) {
	checkScore(t, "ScoreGapChg None", ScoreGapChg(nil), nil)
	checkScore(t, "ScoreGapChg -3", ScoreGapChg(fp(-3.0)), fp(0.0))
	checkScore(t, "ScoreGapChg -2", ScoreGapChg(fp(-2.0)), fp(0.0))
	checkScore(t, "ScoreGapChg -1", ScoreGapChg(fp(-1.0)), fp(2.0))
	checkScore(t, "ScoreGapChg 0", ScoreGapChg(fp(0.0)), fp(5.0))
	checkScore(t, "ScoreGapChg 1", ScoreGapChg(fp(1.0)), fp(8.0))
	checkScore(t, "ScoreGapChg 2", ScoreGapChg(fp(2.0)), fp(10.0))
	checkScore(t, "ScoreGapChg 5", ScoreGapChg(fp(5.0)), fp(7.0))
	checkScore(t, "ScoreGapChg nan", ScoreGapChg(fp(math.NaN())), nil)
}

func TestScoreVolChg(t *testing.T) {
	checkScore(t, "ScoreVolChg None", ScoreVolChg(nil), nil)
	checkScore(t, "ScoreVolChg -60", ScoreVolChg(fp(-60.0)), fp(0.0))
	checkScore(t, "ScoreVolChg -50", ScoreVolChg(fp(-50.0)), fp(0.0))
	checkScore(t, "ScoreVolChg -10", ScoreVolChg(fp(-10.0)), fp(1.0))
	checkScore(t, "ScoreVolChg 10", ScoreVolChg(fp(10.0)), fp(2.0))
	checkScore(t, "ScoreVolChg 100", ScoreVolChg(fp(100.0)), fp(3.0))
	checkScore(t, "ScoreVolChg 500", ScoreVolChg(fp(500.0)), fp(4.0))
	checkScore(t, "ScoreVolChg 2000", ScoreVolChg(fp(2000.0)), fp(5.0))
	checkScore(t, "ScoreVolChg nan", ScoreVolChg(fp(math.NaN())), nil)
}

func TestAQSScore(t *testing.T) {
	var got *float64
	var b float64
	got, b = AQSScore(map[string]any{})
	checkScore(t, "aqs", got, nil)
	if b != 0.0 {
		t.Errorf("base = %v, want 0.0", b)
	}
	got, b = AQSScore(map[string]any{"gap_pct": 1.2, "vol_vs5": 2.0, "amount_ffmv_pct": 0.08, "turnover": 0.1, "amount": 10000000.0, "gap_chg_pp": 1.0, "vol_chg_pct": 100.0})
	checkScore(t, "aqs", got, fp(78.0))
	if b != 100.0 {
		t.Errorf("base = %v, want 100.0", b)
	}
	got, b = AQSScore(map[string]any{"gap_pct": math.NaN(), "vol_vs5": nil, "amount_ffmv_pct": 0.02, "turnover": 0.3, "amount": 4000000.0, "gap_chg_pp": -3.0, "vol_chg_pct": -60.0})
	checkScore(t, "aqs", got, fp(28.0))
	if b != 60.0 {
		t.Errorf("base = %v, want 60.0", b)
	}
	got, b = AQSScore(map[string]any{"gap_pct": 5.0, "vol_vs5": 0.4, "amount_ffmv_pct": 1.5})
	checkScore(t, "aqs", got, fp(20.0))
	if b != 60.0 {
		t.Errorf("base = %v, want 60.0", b)
	}
}
