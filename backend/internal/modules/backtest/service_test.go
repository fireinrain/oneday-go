package backtest

import (
	"context"
	"fmt"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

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

func TestCoversKlines(t *testing.T) {
	rows := func(dates ...string) []map[string]any {
		out := make([]map[string]any, 0, len(dates))
		for _, d := range dates {
			out = append(out, map[string]any{"date": d})
		}
		return out
	}
	cases := []struct {
		name      string
		rows      []map[string]any
		needDates []string
		needCover string
		want      int
		ok        bool
	}{
		{"空", nil, []string{"20260107"}, "20260109", 0, false},
		{"末尾不足", rows("20260105", "20260107"), []string{"20260107"}, "20260109", 0, false},
		{"缺信号日", rows("20260105", "20260109"), []string{"20260107"}, "20260109", 0, false},
		{"行数不足", rows("20260105", "20260107", "20260109"), []string{"20260107"}, "20260109", 10, false},
		{"行数达标", rows("20260105", "20260106", "20260107", "20260108", "20260109"),
			[]string{"20260107"}, "20260109", 6, true},
		{"无日历期望", rows("20260109"), []string{}, "20260109", 0, true},
	}
	for _, tc := range cases {
		if got := coversKlines(tc.rows, tc.needDates, tc.needCover, tc.want); got != tc.ok {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.ok)
		}
	}
}

func TestEnsureKlines(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	st := store.New(db)
	for _, row := range [][2]string{
		// 600000 有中间空洞（缺 20260107），但最新日期已到 need_cover。
		{"600000", "20260105"}, {"600000", "20260106"}, {"600000", "20260108"}, {"600000", "20260109"},
		// 000001 完整且含信号日。
		{"000001", "20260108"}, {"000001", "20260109"}, {"000001", "20260110"},
	} {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES(?, ?, 10)`, row[0], row[1]); err != nil {
			t.Fatal(err)
		}
	}

	var got []string
	svc := NewService(st).WithKlineEnsurer(func(_ context.Context, code, start, end string, force bool) error {
		got = append(got, fmt.Sprintf("%s %s %s force=%v", code, start, end, force))
		return nil
	})
	svc.ensureKlines(ctx, map[string][]string{
		"600000": {"20260107"},
		"000001": {"20260108"},
		"300001": {"20260108"},
	}, 45, 0)

	// 600000：有行但缺信号日 → force 重拉；300001：无行 → 普通补拉；000001：已覆盖 → 跳过。
	if len(got) != 2 ||
		got[0] != "300001 20251124 20260128 force=false" ||
		got[1] != "600000 20251123 20260127 force=true" {
		t.Fatalf("got = %v", got)
	}
}
