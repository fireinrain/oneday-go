package track

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO track_pool
		(id, code, name, zt_date, zt_close, status, days_since_zt, entry_score, entry_price, entry_stop, latest_close, pull_pct, support_low, meta_json, exit_reason) VALUES
		(1,'A','甲','20260105',11,'ready',1,80,10,9.5,10.2,3,9.0,NULL,NULL),
		(2,'B','乙','20260105',10,'entered',2,60,10,9.5,11,5,9.0,NULL,NULL),
		(3,'C','丙','20260106',10,'pulling_back',2,NULL,NULL,NULL,9.2,-4,9.0,NULL,NULL),
		(4,'D','丁','20260106',10,'pulling_back',5,NULL,NULL,NULL,12,-2,9.0,NULL,NULL),
		(5,'E','戊','20260107',10,'watching',1,NULL,NULL,NULL,10,0,9.0,NULL,NULL),
		(6,'F','己','20260107',10,'watching',3,NULL,NULL,NULL,10,0,9.0,NULL,NULL),
		(7,'G','庚','20260105',10,'exited',0,NULL,10,NULL,12,0,9.0,'{"entered_price":10,"exit_price":12}','take_profit'),
		(8,'H','辛','20260105',10,'expired',8,NULL,NULL,NULL,10,0,9.0,NULL,NULL)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return NewService(store.New(db)), db
}

func codesOf(rows []map[string]any) map[string]bool {
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		out[r["code"].(string)] = true
	}
	return out
}

func TestPoolViews(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	todo, err := svc.Pool(ctx, store.TrackFilter{SortBy: "entry_score", SortDir: "desc", View: "todo"})
	if err != nil {
		t.Fatal(err)
	}
	got := codesOf(todo)
	if len(todo) != 3 || !got["A"] || !got["C"] || !got["E"] {
		t.Fatalf("todo = %v", got)
	}

	all, _ := svc.Pool(ctx, store.TrackFilter{View: "all", SortBy: "entry_score", SortDir: "desc"})
	if len(all) != 6 {
		t.Fatalf("all = %d, want 6（默认过滤终态）", len(all))
	}
	if codesOf(all)["G"] || codesOf(all)["H"] {
		t.Fatal("终态不应出现在默认列表")
	}
	if all[0]["code"] != "A" {
		t.Fatalf("应按 entry_score 降序: %v", all[0]["code"])
	}

	exited, _ := svc.Pool(ctx, store.TrackFilter{Status: "exited"})
	if len(exited) != 1 || exited[0]["code"] != "G" {
		t.Fatalf("exited = %v", exited)
	}

	// 非法 sort_by 回退到 entry_score，不报错。
	if _, err := svc.Pool(ctx, store.TrackFilter{SortBy: "evil; DROP TABLE track_pool"}); err != nil {
		t.Fatal(err)
	}
}

func TestDetail(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	data, err := svc.Detail(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	row := data["track"].(map[string]any)
	if row["kelly"] == nil {
		t.Fatal("ready 行应有凯利仓位")
	}
	if _, err := svc.Detail(ctx, 999); err == nil {
		t.Fatal("不存在的记录应 404")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 404 {
		t.Fatalf("err = %v", err)
	}

	// entered 行计算浮动盈亏。
	data, _ = svc.Detail(ctx, 2)
	if pnl := data["track"].(map[string]any)["pnl_pct"]; pnl == nil || pnl.(float64) != 10 {
		t.Fatalf("pnl_pct = %v", pnl)
	}
}

func TestReady(t *testing.T) {
	svc, _ := newTestService(t)
	rows, err := svc.Ready(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["code"] != "A" {
		t.Fatalf("ready = %v", rows)
	}
}

func TestSummary(t *testing.T) {
	svc, _ := newTestService(t)
	m, err := svc.Summary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if m["total"] != int64(7) {
		t.Fatalf("total = %v, want 7（days_since_zt<=7）", m["total"])
	}
	if m["watching"] != int64(2) || m["pulling_back"] != int64(2) || m["ready"] != int64(1) ||
		m["entered"] != int64(1) || m["exited"] != int64(1) {
		t.Fatalf("summary = %v", m)
	}
	if m["hit_rate"] != 50.0 {
		t.Fatalf("hit_rate = %v, want 50.0", m["hit_rate"])
	}
	if m["avg_entry_score"] != 80.0 {
		t.Fatalf("avg_entry_score = %v", m["avg_entry_score"])
	}
	if m["window_days"] != 7 {
		t.Fatalf("window_days = %v", m["window_days"])
	}
}

func TestBacktestStats(t *testing.T) {
	svc, _ := newTestService(t)
	m, err := svc.BacktestStats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if m["total"] != 1 || m["win_rate"] != 100.0 || m["avg_pnl_pct"] != 20.0 {
		t.Fatalf("stats = %v", m)
	}
	reasons := m["exit_reasons"].(map[string]int)
	if reasons["take_profit"] != 1 {
		t.Fatalf("reasons = %v", reasons)
	}
}

func TestConfirmAndExit(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	if err := svc.Confirm(ctx, 999); err == nil {
		t.Fatal("不存在应 404")
	}
	if err := svc.Confirm(ctx, 3); err == nil {
		t.Fatal("非 ready 应 400")
	}
	if err := svc.Confirm(ctx, 1); err != nil {
		t.Fatal(err)
	}
	row, _ := svc.store.TrackByID(ctx, 1)
	if dbval.String(row, "status") != "entered" {
		t.Fatalf("status = %v", row["status"])
	}
	meta := map[string]any{}
	_ = json.Unmarshal([]byte(dbval.String(row, "meta_json")), &meta)
	if meta["entered_price"] != 10.0 || meta["peak_price"] != 10.0 || meta["trailing_active"] != false {
		t.Fatalf("meta = %v", meta)
	}
	if err := svc.Confirm(ctx, 1); err == nil {
		t.Fatal("已入场不能再确认")
	}

	if err := svc.Exit(ctx, 1); err != nil {
		t.Fatal(err)
	}
	row, _ = svc.store.TrackByID(ctx, 1)
	if dbval.String(row, "status") != "exited" || dbval.String(row, "exit_reason") != "manual_exit" {
		t.Fatalf("row = %v", row)
	}
	if len(dbval.String(row, "exit_date")) != 8 {
		t.Fatalf("exit_date = %v", row["exit_date"])
	}
	meta = map[string]any{}
	_ = json.Unmarshal([]byte(dbval.String(row, "meta_json")), &meta)
	if meta["exit_price"] != 10.2 || meta["exit_type"] != "manual" {
		t.Fatalf("meta = %v", meta)
	}
	if err := svc.Exit(ctx, 1); err == nil {
		t.Fatal("重复退出应 400")
	}
	if err := svc.Exit(ctx, 3); err == nil {
		t.Fatal("非 entered 应 400")
	}
}

func TestRemoveAndBatch(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	if err := svc.Remove(ctx, 999); err == nil {
		t.Fatal("不存在应 404")
	}
	if err := svc.Remove(ctx, 2); err != nil {
		t.Fatal(err)
	}
	row, _ := svc.store.TrackByID(ctx, 2)
	if dbval.String(row, "status") != "exited" || dbval.String(row, "exit_reason") != "manual" {
		t.Fatalf("row = %v", row)
	}

	n, err := svc.BatchRemove(ctx, []int64{1, 3, 999})
	if err != nil || n != 2 {
		t.Fatalf("batch = %d, %v", n, err)
	}
}

func TestPurge(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()

	if _, err := db.Exec(`INSERT INTO track_pool(id, code, zt_date, status, days_since_zt) VALUES
		(9,'I','20260105','pulling_back',5),
		(10,'J','20260105','watching',9)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO track_daily(track_id, date, day_index, above_ma5, above_ma10) VALUES
		(9,'20260106',1,0,0)`); err != nil {
		t.Fatal(err)
	}

	preview, err := svc.Purge(ctx, true, 7)
	if err != nil {
		t.Fatal(err)
	}
	if preview["total"] != 4 || preview["deleted"] != 0 || preview["daily"] != 1 {
		t.Fatalf("preview = %v", preview)
	}
	byRule := preview["by_rule"].(map[string]int)
	if byRule["terminal"] != 2 || byRule["overdue"] != 1 || byRule["bearish"] != 1 {
		t.Fatalf("by_rule = %v", byRule)
	}

	done, err := svc.Purge(ctx, false, 7)
	if err != nil {
		t.Fatal(err)
	}
	if done["deleted"] != 4 {
		t.Fatalf("done = %v", done)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM track_pool`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 6 {
		t.Fatalf("remaining = %d, want 6", n)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM track_daily`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("track_daily 未清理: %d", n)
	}
}

func TestConfirmAndExitAdjustsExDate(t *testing.T) {
	svc, db := newEngineTestService(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO track_pool
		(id, code, name, zt_date, zt_close, status, latest_date, entry_price, entry_stop, latest_close, meta_json)
		VALUES (40,'600020','乙','20260102',10,'ready','20260105',10,9.5,5.45,NULL)`); err != nil {
		t.Fatal(err)
	}
	// 涨停日 01-02 到入场日 01-05 间 10 转 10：基准日价格 10 对应入场日原始价 5，止损 9.5 → 4.75。
	if _, err := db.Exec(`INSERT INTO adjust_factor(code,date,songzhuangu,qfq_mul,qfq_add,source)
		VALUES('600020','20260105',10,0.5,0,'test')`); err != nil {
		t.Fatal(err)
	}
	if err := svc.Confirm(ctx, 40); err != nil {
		t.Fatal(err)
	}
	row, _ := svc.store.TrackByID(ctx, 40)
	if dbval.OrZero(dbval.Float(row, "entry_price")) != 5 || dbval.OrZero(dbval.Float(row, "entry_stop")) != 4.75 {
		t.Fatalf("entry_price=%v entry_stop=%v, want 5 / 4.75", row["entry_price"], row["entry_stop"])
	}
	meta := parseMeta(dbval.String(row, "meta_json"))
	if meta["basis_date"] != "20260105" {
		t.Fatalf("basis_date = %v", meta["basis_date"])
	}

	if _, err := db.Exec(`INSERT INTO daily_kline(code,date,open,high,low,close) VALUES
		('600020','20260105',5.0,5.5,4.9,5.45),
		('600020','20260106',5.5,5.8,5.4,5.6)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 6, 15, 0, 0, 0, timeutil.CN) }
	if err := svc.Exit(ctx, 40); err != nil {
		t.Fatal(err)
	}
	row, _ = svc.store.TrackByID(ctx, 40)
	meta = parseMeta(dbval.String(row, "meta_json"))
	if p, _ := meta["exit_price"].(float64); p != 5.6 {
		t.Fatalf("exit_price = %v, want 5.6", meta["exit_price"])
	}
}
