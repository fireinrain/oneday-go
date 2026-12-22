package backtest

import "testing"

func trade(pnl, pnlNet float64, t1 string) map[string]any {
	return map[string]any{"pnl": pnl, "pnl_net": pnlNet, "t1": t1, "date": "20260101"}
}

func TestComputeMetricsEmpty(t *testing.T) {
	m := ComputeMetrics(nil)
	if m["n"] != 0 || m["final_equity"] != 100.0 || m["profit_factor"] != 0.0 {
		t.Fatalf("m = %v", m)
	}
	curve := m["cum_curve"].([]map[string]any)
	if len(curve) != 1 || curve[0]["x"] != "0" {
		t.Fatalf("curve = %v", curve)
	}
}

func TestComputeMetrics(t *testing.T) {
	trades := []map[string]any{
		trade(10, 9.5, "20260106"),
		trade(-5, -5.2, "20260106"),
		trade(20, 19, "20260107"),
	}
	m := ComputeMetrics(trades)

	if m["n"] != 3 || m["win_n"] != 2 || m["loss_n"] != 1 {
		t.Fatalf("counts = %v", m)
	}
	if m["win_rate"] != 66.7 {
		t.Errorf("win_rate = %v", m["win_rate"])
	}
	if m["avg_pnl"] != 8.33 || m["total_pnl"] != 25.0 {
		t.Errorf("avg/total = %v / %v", m["avg_pnl"], m["total_pnl"])
	}
	if m["profit_factor"] != 6.0 {
		t.Errorf("profit_factor = %v", m["profit_factor"])
	}
	if m["avg_win"] != 15.0 || m["avg_loss"] != -5.0 || m["best"] != 20.0 || m["worst"] != -5.0 {
		t.Errorf("win/loss = %v / %v best=%v worst=%v", m["avg_win"], m["avg_loss"], m["best"], m["worst"])
	}
	if m["final_equity"] != 123.0 {
		t.Errorf("final_equity = %v", m["final_equity"])
	}

	net := m["net"].(map[string]any)
	if net["n"] != 3 || net["total_pnl"] != 23.3 || net["final_equity"] != 121.56 {
		t.Errorf("net = %v", net)
	}
	if net["avg_pnl"] != 7.767 {
		t.Errorf("net avg = %v", net["avg_pnl"])
	}
}

func TestComputeMetricsDrawdown(t *testing.T) {
	m := ComputeMetrics([]map[string]any{
		trade(10, 10, "20260106"),
		trade(-20, -20, "20260107"),
	})
	// 110 → 88，回撤 20%。
	if m["max_drawdown"] != 20.0 {
		t.Errorf("max_drawdown = %v", m["max_drawdown"])
	}
	if m["final_equity"] != 88.0 {
		t.Errorf("final_equity = %v", m["final_equity"])
	}
}
