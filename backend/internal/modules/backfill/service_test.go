package backfill

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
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
	svc := NewService(store.New(db), nil)
	svc.now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, timeutil.CN) }
	return svc, db
}

func TestStatusDefaults(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()

	data, err := svc.Status(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if data["on"] != false || data["force"] != false {
		t.Fatalf("status = %v", data)
	}
	rng := data["range"].(map[string]any)
	if rng["from"] != 2008 || rng["to"] != 2026 {
		t.Fatalf("range = %v", rng)
	}
	if data["pending_count"] != 19 {
		t.Fatalf("pending = %v", data["pending_count"])
	}
	if data["coverage"] != nil {
		t.Fatalf("coverage 默认应为 nil: %v", data["coverage"])
	}

	// 完成标记让该年退出 pending。
	if _, err := db.Exec(`INSERT INTO meta(key, value) VALUES('fetch:backfill:2008', '2026-01-01T00:00:00')`); err != nil {
		t.Fatal(err)
	}
	data, _ = svc.Status(ctx, false)
	if data["pending_count"] != 18 {
		t.Fatalf("pending = %v", data["pending_count"])
	}
}

func TestStatusCoverage(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO stock_list(code, name) VALUES('600000','甲'), ('000001','乙')`); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"20250102", "20250103", "20250106"} {
		if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES(?, 1)`, d); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range [][2]string{
		{"600000", "20250102"}, {"600000", "20250103"},
		{"000001", "20250102"},
	} {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES(?, ?, 10)`, row[0], row[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.RebuildCoverage(ctx); err != nil {
		t.Fatal(err)
	}

	data, err := svc.Status(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	coverage := data["coverage"].([]map[string]any)
	if len(coverage) != 19 {
		t.Fatalf("coverage = %d", len(coverage))
	}
	var y2025 map[string]any
	for _, row := range coverage {
		if row["year"] == 2025 {
			y2025 = row
		}
	}
	if y2025 == nil {
		t.Fatal("缺少 2025")
	}
	if y2025["trading_days"] != 3 || y2025["present"] != 2 || y2025["covered"] != 0 ||
		y2025["total_codes"] != 2 || y2025["done"] != false {
		t.Fatalf("2025 = %v", y2025)
	}
	if data["refreshed_at"] == nil {
		t.Fatal("应有 refreshed_at")
	}
}

func TestDeleteYear(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES
		('600000','20250102',10), ('600000','20260102',11)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO meta(key, value) VALUES('fetch:backfill:2025', 'x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RebuildCoverage(ctx); err != nil {
		t.Fatal(err)
	}

	data, err := svc.Delete(ctx, 2025)
	if err != nil {
		t.Fatal(err)
	}
	if data["deleted"] != 1 {
		t.Fatalf("deleted = %v", data["deleted"])
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM daily_kline`).Scan(&n)
	if n != 1 {
		t.Fatalf("剩余日线 = %d", n)
	}
	var marker string
	_ = db.QueryRow(`SELECT value FROM meta WHERE key='fetch:backfill:2025'`).Scan(&marker)
	if marker != "" {
		t.Fatalf("完成标记应清空: %q", marker)
	}
	stats, _ := store.New(db).KlineYearStatRows(ctx)
	if len(stats) != 1 {
		t.Fatalf("汇总应重算: %v", stats)
	}

	// 超出范围只返回消息。
	out, err := svc.Delete(ctx, 1900)
	if err != nil || out["deleted"] != 0 {
		t.Fatalf("out = %v, %v", out, err)
	}
}

func TestImportMarketAmount(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()

	sh, sz := 100.5, 200.25
	total := 500.0
	data, err := svc.ImportMarketAmount(ctx, []MarketAmountRow{
		{Date: "20260105", ShAmount: &sh, SzAmount: &sz},
		{Date: "20260106", TotalAmount: &total},
	})
	if err != nil {
		t.Fatal(err)
	}
	if data["imported"] != 2 {
		t.Fatalf("imported = %v", data["imported"])
	}
	var got sql.NullFloat64
	_ = db.QueryRow(`SELECT total_amount FROM market_amount WHERE date='20260105'`).Scan(&got)
	if !got.Valid || got.Float64 != 300.75 {
		t.Fatalf("total = %v", got)
	}

	bad := []MarketAmountRow{
		{Date: "2026-01-05"},
		{Date: "20260105", ShAmount: &sh},
		{Date: "20260105", TotalAmount: func() *float64 { v := 0.0; return &v }()},
		{Date: "20260105", TotalAmount: func() *float64 { v := 100001.0; return &v }()},
	}
	for i := range bad {
		if _, err := svc.ImportMarketAmount(ctx, bad[i:i+1]); err == nil {
			t.Errorf("非法行 %d 应报错", i)
		}
	}
	if _, err := svc.ImportMarketAmount(ctx, nil); err == nil {
		t.Fatal("空 rows 应报错")
	}
	many := make([]MarketAmountRow, 501)
	if _, err := svc.ImportMarketAmount(ctx, many); err == nil {
		t.Fatal("超过 500 行应报错")
	}
}

func TestControl(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()

	if _, err := svc.Control(ctx, ControlInput{Action: "start", YearFrom: 2024, YearTo: 2025}); err != nil {
		t.Fatal(err)
	}
	st, _ := svc.Status(ctx, false)
	if st["on"] != true || st["force"] != false {
		t.Fatalf("status = %v", st)
	}
	rng := st["range"].(map[string]any)
	if rng["from"] != 2024 || rng["to"] != 2025 {
		t.Fatalf("range = %v", rng)
	}

	// 重复启动不改变状态。
	res, err := svc.Control(ctx, ControlInput{Action: "start", YearFrom: 2025, YearTo: 2026})
	if err != nil || res["message"] != "回补正在运行中，请先停止再调整范围" {
		t.Fatalf("res = %v err = %v", res, err)
	}

	if _, err := svc.Control(ctx, ControlInput{Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := svc.store.GetMeta(ctx, "history_backfill"); v != "0" {
		t.Fatalf("history_backfill = %q", v)
	}

	// auto：只覆盖未完成年份。
	if _, err := db.Exec(`INSERT INTO meta(key, value) VALUES('fetch:backfill:2025', 'done')`); err != nil {
		t.Fatal(err)
	}
	res, err = svc.Control(ctx, ControlInput{Action: "start", Auto: true, YearFrom: 2024, YearTo: 2026})
	if err != nil {
		t.Fatal(err)
	}
	if pending, _ := res["pending"].([]int); len(pending) != 2 {
		t.Fatalf("pending = %v", res["pending"])
	}
	st, _ = svc.Status(ctx, false)
	rng = st["range"].(map[string]any)
	if rng["from"] != 2024 || rng["to"] != 2026 {
		t.Fatalf("auto range = %v", rng)
	}

	if _, err := svc.Control(ctx, ControlInput{Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.Control(ctx, ControlInput{Action: "start", YearFrom: 1990, YearTo: 1991}); err != nil || res["on"] != false {
		t.Fatalf("超范围 res = %v err = %v", res, err)
	}
	if res, err := svc.Control(ctx, ControlInput{Action: "pause"}); err != nil || res["on"] != false {
		t.Fatalf("非法 action res = %v err = %v", res, err)
	}
}
