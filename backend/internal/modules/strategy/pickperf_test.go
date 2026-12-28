package strategy

import (
	"context"
	"database/sql"
	"math"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newPickPerfDB(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	stmts := []string{
		`INSERT INTO strategy_pick_perf
			(signal_date, strategy, code, name, mode, score, tradeable, r_oo, r_oc, r_co, r_cc, status)
		 VALUES
			('20260105','ma-break','600000','甲','首板·缩量回调',80,1,1.0,2.0,3.0,4.0,'done'),
			('20260105','ma-break','600001',NULL,'高位连板·回调(回避)',70,0,NULL,NULL,NULL,NULL,'pending'),
			('20260106','stock-skill','600002','乙','弱转强',90,1,5.0,6.0,7.0,8.0,'done')`,
		`INSERT INTO pick_perf_snapshot
			(signal_date, strategy, cycle, signal_count, tradeable_count, empty_reason, updated_at)
		 VALUES('20260105','ma-break','震荡',2,1,'','2026-01-05T15:25:00')`,
		`INSERT INTO stock_list(code, name) VALUES('600001','乙名')`,
		`INSERT INTO daily_kline(code, date, open, high, low, close) VALUES
			('600000','20260105',9.8,10.2,9.7,10), ('600000','20260106',10.5,10.8,10.4,10.6),
			('600001','20260105',5.0,5.1,4.9,5),   ('600001','20260106',4.8,4.9,4.7,4.8)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	return NewService(store.New(db)), db
}

func TestPickPerfRows(t *testing.T) {
	svc, _ := newPickPerfDB(t)
	ctx := context.Background()

	items, total, pages, err := svc.PickPerfRows(ctx,
		store.PickPerfFilter{Strategy: "ma-break"}, 1, 200)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || pages != 1 || len(items) != 2 {
		t.Fatalf("rows = %d, total=%d pages=%d", len(items), total, pages)
	}
	// 语义化收益字段。
	for _, it := range items {
		if it["code"] == "600000" {
			if it["ret_auction_auction"] != 1.0 || it["ret_close_close"] != 4.0 {
				t.Fatalf("labels = %v", it)
			}
		}
	}
	// 名称兜底。
	found := false
	for _, it := range items {
		if it["code"] == "600001" && it["name"] == "乙名" {
			found = true
		}
	}
	if !found {
		t.Fatalf("名称未兜底: %v", items)
	}

	// 只看可买入。
	_, total, _, _ = svc.PickPerfRows(ctx,
		store.PickPerfFilter{Strategy: "ma-break", OnlyTradeable: true}, 1, 200)
	if total != 1 {
		t.Fatalf("tradeable total = %d", total)
	}

	// page 越界会被夹到最后一页。
	clamped, _, pages, _ := svc.PickPerfRows(ctx,
		store.PickPerfFilter{Strategy: "ma-break"}, 99, 1)
	if pages != 2 || len(clamped) != 1 {
		t.Fatalf("clamped = %d, pages=%d", len(clamped), pages)
	}
}

func TestPickPerfSignals(t *testing.T) {
	svc, _ := newPickPerfDB(t)
	ctx := context.Background()

	out, err := svc.PickPerfSignals(ctx, "20260105", "ma-break", "auction", true)
	if err != nil {
		t.Fatal(err)
	}
	if out["source"] != "snapshot" || out["snapshot_at"] != "2026-01-05T15:25:00" {
		t.Fatalf("out = %v", out)
	}
	picks := out["picks"].([]map[string]any)
	if len(picks) != 2 {
		t.Fatalf("picks = %d", len(picks))
	}
	var first map[string]any
	for _, p := range picks {
		if p["code"] == "600000" {
			first = p
		}
	}
	if first == nil || first["gap"] != 5.0 || first["tradeable"] != true {
		t.Fatalf("600000 = %v", first)
	}

	ran := out["ran_strategies"].([]string)
	if len(ran) != 1 || ran[0] != "ma-break" {
		t.Fatalf("ran = %v", ran)
	}

	// 排除回避类。
	noAvoid, _ := svc.PickPerfSignals(ctx, "20260105", "ma-break", "auction", false)
	if len(noAvoid["picks"].([]map[string]any)) != 1 {
		t.Fatalf("noAvoid = %v", noAvoid["picks"])
	}

	// 无快照：source=none。
	none, _ := svc.PickPerfSignals(ctx, "20260106", "ma-break", "auction", true)
	if none["source"] != "none" || len(none["picks"].([]map[string]any)) != 0 {
		t.Fatalf("none = %v", none)
	}
}

func TestPickPerfSummary(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO strategy_pick_perf
		(signal_date,strategy,code,status,tradeable,untradable,r_oo,r_oc,r_co,r_cc,n_oo,n_oc,n_co,n_cc,pending_reason) VALUES
		('20260105','ma-break','600000','done',1,0,1,2,3,4,0.9,1.9,2.9,3.9,NULL),
		('20260106','ma-break','600001','done',1,0,-1,NULL,NULL,NULL,-0.9,NULL,NULL,NULL,NULL),
		('20260105','stock-skill','600000','done',1,0,5,NULL,NULL,NULL,4.9,NULL,NULL,NULL,NULL),
		('20260105','ma-break','600002','done',0,0,9,NULL,NULL,NULL,8.9,NULL,NULL,NULL,NULL),
		('20260105','ma-break','600003','done',1,1,9,NULL,NULL,NULL,8.9,NULL,NULL,NULL,NULL),
		('20260107','ma-break','600004','pending',1,0,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL),
		('20260107','stock-skill','600005','pending',1,0,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,'awaiting_date')`); err != nil {
		t.Fatal(err)
	}

	svc := NewService(store.New(db))
	data, err := svc.PickPerfSummary(context.Background(), "", "", false)
	if err != nil {
		t.Fatal(err)
	}

	strategies := data["strategies"].([]map[string]any)
	if len(strategies) != 9 {
		t.Fatalf("strategies = %d, want 9", len(strategies))
	}
	if strategies[0]["strategy"] != "stock-skill" {
		t.Fatalf("首个应为注册表顺序: %v", strategies[0]["strategy"])
	}

	var mb map[string]any
	for _, r := range strategies {
		if r["strategy"] == "ma-break" {
			mb = r
		}
	}
	if mb == nil {
		t.Fatal("缺少 ma-break")
	}
	if mb["total_rows"] != int64(2) || mb["days"] != int64(2) || mb["unique_pairs"] != int64(2) || mb["sample_ok"] != false {
		t.Fatalf("ma-break = %v", mb)
	}
	oo := mb["r_oo"].(map[string]any)
	if oo["n"] != int64(2) || oo["avg"] != 0.0 || oo["win_rate"] != 50.0 ||
		oo["best"] != 1.0 || oo["worst"] != -1.0 || oo["net"] != 0.0 {
		t.Fatalf("r_oo = %v", oo)
	}
	labels := mb["combo_labels"].(map[string]string)
	if labels["r_cc"] != "尾盘买→尾盘卖" {
		t.Fatalf("labels = %v", labels)
	}

	overlap := data["overlap"].([]map[string]any)
	if len(overlap) != 1 || overlap[0]["pct"] != 100.0 || overlap[0]["both"] != 1 {
		t.Fatalf("overlap = %v", overlap)
	}
	dates := data["dates"].([]string)
	if len(dates) != 3 || dates[0] != "20260105" {
		t.Fatalf("dates = %v", dates)
	}
	counts := data["counts"].(map[string]int)
	if counts["rows"] != 6 || counts["done"] != 4 || counts["pending"] != 2 {
		t.Fatalf("counts = %v", counts)
	}
	pending := data["pending"].(map[string]int)
	if pending["done"] != 5 || pending["awaiting_date"] != 1 || pending["unknown"] != 1 {
		t.Fatalf("pending = %v", pending)
	}
}

func TestRunDate(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	stmts := []string{
		`INSERT INTO limit_up_pool(date, code, name) VALUES
			('20260105','000099','占位'), ('20260106','000099','占位')`,
		`INSERT INTO limit_up_pool(date, code, name, price, pct, amount, turnover, break_count, consecutive, first_seal) VALUES
			('20260106','600000','甲',10,10,500000000,12,2,1,'093000'),
			('20260106','600001','乙',10,10,500000000,12,2,1,'093000')`,
		`INSERT INTO trade_calendar(cal_date, is_open) VALUES
			('20260105',1), ('20260106',1), ('20260107',1), ('20260108',1)`,
		`INSERT INTO daily_kline(code, date, open, high, low, close, volume) VALUES
			('600000','20260106',9.8,10,9.7,10,1000),
			('600000','20260107',10.5,10.9,10.4,10.6,1200),
			('600000','20260108',10.8,11,10.7,10.9,1300),
			('600001','20260106',9.8,10,9.7,10,1000),
			('600001','20260107',11,11,11,11,1500),
			('600001','20260108',11.1,11.3,11.0,11.2,1600)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	res, err := svc.RunDate(context.Background(), "20260106", []string{"stock-skill"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if res["buy_date"] != "20260107" || res["sell_date"] != "20260108" {
		t.Fatalf("res = %v", res)
	}
	if res["rows"] != 2 || res["filled"] != 2 {
		t.Fatalf("res = %v", res)
	}

	rows, err := db.Query(`SELECT code, r_oo, r_cc, untradable, n_oo, status
		FROM strategy_pick_perf WHERE signal_date='20260106' ORDER BY code`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type perf struct {
		code       string
		rOO, rCC   sql.NullFloat64
		untradable sql.NullInt64
		nOO        sql.NullFloat64
		status     sql.NullString
	}
	got := map[string]perf{}
	for rows.Next() {
		var p perf
		if err := rows.Scan(&p.code, &p.rOO, &p.rCC, &p.untradable, &p.nOO, &p.status); err != nil {
			t.Fatal(err)
		}
		got[p.code] = p
	}
	a := got["600000"]
	if !a.rOO.Valid || a.rOO.Float64 != 2.857 || a.rCC.Float64 != 2.83 {
		t.Fatalf("600000 = %+v", a)
	}
	if a.untradable.Int64 != 0 || !a.nOO.Valid || a.status.String != "done" {
		t.Fatalf("600000 = %+v", a)
	}
	b := got["600001"]
	if b.untradable.Int64 != 1 || b.nOO.Valid {
		t.Fatalf("600001（T+1 一字封死） = %+v", b)
	}

	var sigCount, tradeableCount int
	if err := db.QueryRow(`SELECT signal_count, tradeable_count FROM pick_perf_snapshot
		WHERE signal_date='20260106' AND strategy='stock-skill'`).Scan(&sigCount, &tradeableCount); err != nil {
		t.Fatal(err)
	}
	if sigCount != 2 || tradeableCount != 2 {
		t.Fatalf("snapshot = %d/%d", sigCount, tradeableCount)
	}
}

func TestEnsureKlineRange(t *testing.T) {
	var got []string
	svc := &Service{ensureKlines: func(_ context.Context, code, start, end string) error {
		got = append(got, code+" "+start+" "+end)
		return nil
	}}
	svc.ensureKlineRange(context.Background(), []string{"600000", "000001"}, "20260101", "20260201")
	if len(got) != 2 || got[0] != "600000 20260101 20260201" || got[1] != "000001 20260101 20260201" {
		t.Fatalf("got = %v", got)
	}
	// 未注入时不应 panic。
	(&Service{}).ensureKlineRange(context.Background(), []string{"600000"}, "20260101", "20260201")
}

func TestPickPerfUsesAdjustedReturn(t *testing.T) {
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
		// 2026-01-08 每 10 股转增 10 股（m=2），原始价减半。
		`INSERT INTO adjust_factor(code, date, songzhuangu, qfq_mul, qfq_add, source) VALUES
			('600000', '20260108', 10, 0.5, 0, 'test')`,
		`INSERT INTO daily_kline(code, date, open, high, low, close, volume) VALUES
			('600000','20260106',9.8,10,9.7,10,1000),
			('600000','20260107',10.5,10.9,10.4,10.6,1200),
			('600000','20260108',5.4,5.5,5.3,5.45,1300)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewService(store.New(db))
	if _, err := svc.RunDate(ctx, "20260106", []string{"stock-skill"}, true); err != nil {
		t.Fatal(err)
	}
	var rOO, rCO, rCC float64
	var open2, close2 float64
	err = db.QueryRow(`SELECT r_oo, r_co, r_cc, open_2, close_2
		FROM strategy_pick_perf WHERE signal_date='20260106' AND strategy='stock-skill' AND code='600000'`).
		Scan(&rOO, &rCO, &rCC, &open2, &close2)
	if err != nil {
		t.Fatal(err)
	}
	// 卖出日除权：5.4/0.5=10.8，5.45/0.5=10.9，换算到买入日基准。
	if math.Abs(rCC-2.83) > 0.011 || math.Abs(close2-10.9) > 1e-6 {
		t.Fatalf("r_cc=%.3f close_2=%.3f, want adjusted 2.83 / 10.9", rCC, close2)
	}
	if math.Abs(rOO-2.857) > 0.002 || math.Abs(open2-10.8) > 1e-6 || math.Abs(rCO-1.887) > 0.002 {
		t.Fatalf("r_oo=%.3f r_co=%.3f open_2=%.3f", rOO, rCO, open2)
	}
}
