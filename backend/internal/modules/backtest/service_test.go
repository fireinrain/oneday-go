package backtest

import (
	"context"
	"fmt"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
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

func TestRunUsesAdjustedGapAcrossExDate(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`INSERT INTO limit_up_pool(date, code, name) VALUES ('20260105','000099','占位'), ('20260106','000099','占位')`,
		`INSERT INTO limit_up_pool(date, code, name, price, pct, amount, turnover, break_count, consecutive, first_seal) VALUES
			('20260106','600000','甲',10,10,500000000,12,2,1,'093000')`,
		`INSERT INTO trade_calendar(cal_date, is_open) VALUES
			('20260105',1), ('20260106',1), ('20260107',1), ('20260108',1)`,
		// T+1（20260107）每 10 股转增 10 股：原始开盘 5.25 对应除权参考昨收 5.0，竞价高开 5%。
		`INSERT INTO adjust_factor(code, date, songzhuangu, qfq_mul, qfq_add, source) VALUES
			('600000', '20260107', 10, 0.5, 0, 'test')`,
		`INSERT INTO daily_kline(code, date, open, high, low, close, volume) VALUES
			('600000','20260106',9.8,10,9.7,10,1000),
			('600000','20260107',5.25,5.5,5.2,5.3,1200),
			('600000','20260108',5.4,5.5,5.3,5.45,1300)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewService(store.New(db))
	res, err := svc.Run(ctx, "stock-skill", "20260105", "20260108", map[string]any{"buy_on": "open"}, "confirm", 1)
	if err != nil {
		t.Fatal(err)
	}
	trades, _ := res["trades"].([]map[string]any)
	if len(trades) != 1 {
		t.Fatalf("trades = %d, skipped=%v res=%v", len(trades), res["skipped"], res)
	}
	tr := trades[0]
	if tr["code"] != "600000" {
		t.Fatalf("trade = %v", tr)
	}
	gapPtr, _ := tr["gap"].(*float64)
	if gapPtr == nil || *gapPtr < 4.99 || *gapPtr > 5.01 {
		t.Fatalf("gap = %v, want 5.0 (ex-right reference close)", tr["gap"])
	}
	pnl, _ := tr["pnl"].(float64)
	if pnl < 2.85 || pnl > 2.87 {
		t.Fatalf("pnl = %v, want 2.86", tr["pnl"])
	}
}

func TestRawSignalClosePrefersRawKline(t *testing.T) {
	km := map[string]map[string]any{
		"20260106": {"date": "20260106", "close": 10.0},
	}
	// 策略把 T 日价格按末日基准前复权成 5.0；回测缺口/涨停判断必须用原始 10.0。
	if got := rawSignalClose(km, 5.0, "20260106"); got == nil || *got != 10.0 {
		t.Fatalf("rawSignalClose = %v, want 10.0", got)
	}
	// 原始日线缺失时退回信号价。
	if got := rawSignalClose(map[string]map[string]any{}, 5.0, "20260106"); got == nil || *got != 5.0 {
		t.Fatalf("fallback rawSignalClose = %v, want 5.0", got)
	}
	if got := rawSignalClose(map[string]map[string]any{}, 0, "20260106"); got != nil {
		t.Fatalf("empty rawSignalClose = %v, want nil", got)
	}
}
