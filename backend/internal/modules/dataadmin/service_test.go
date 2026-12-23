package dataadmin

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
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
	for _, stmt := range []string{
		`INSERT INTO daily_kline(code, date, close) VALUES
			('600000','20260105',10), ('600000','20260106',10.5), ('600000','20260107',11),
			('000001','20260105',5)`,
		`INSERT INTO limit_up_pool(date, code, name) VALUES
			('20260105','600000','甲'), ('20260106','000001','乙')`,
		`INSERT INTO break_pool(date, code, name) VALUES('20260106','600002','丙')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	return NewService(store.New(db)), db
}

func TestStatus(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pools := data["pool_dates"].([]string)
	if len(pools) != 2 || pools[0] != "20260105" {
		t.Fatalf("pool_dates = %v", pools)
	}
	kd := data["kline_dates"].([]string)
	if len(kd) != 3 || kd[0] != "20260105" || kd[2] != "20260107" {
		t.Fatalf("kline_dates = %v", kd)
	}
	if data["kline_count"] != 3 || data["kline_codes"] != 2 {
		t.Fatalf("counts = %v/%v", data["kline_count"], data["kline_codes"])
	}
	size := data["db_size"].(map[string]any)
	if size["file"] != "内存库" || size["bytes"] != int64(0) {
		t.Fatalf("db_size = %v", size)
	}
}

func TestPool(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	// 默认取最新交易日（涨停池 20260106）。
	data, err := svc.Pool(ctx, "limit_up", "", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := data["rows"].([]map[string]any)
	if len(rows) != 1 || rows[0]["code"] != "000001" {
		t.Fatalf("rows = %v", rows)
	}

	data, _ = svc.Pool(ctx, "break", "20260106", "")
	if rows := data["rows"].([]map[string]any); len(rows) != 1 || rows[0]["code"] != "600002" {
		t.Fatalf("break = %v", rows)
	}

	// 无数据时返回空数组而不是 null。
	data, _ = svc.Pool(ctx, "limit_down", "20260105", "20260105")
	if rows := data["rows"].([]map[string]any); len(rows) != 0 {
		t.Fatalf("limit_down = %v", rows)
	}

	if _, err := svc.Pool(ctx, "bad", "", ""); err == nil {
		t.Fatal("非法 kind 应 400")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 400 {
		t.Fatalf("err = %v", err)
	}
}

func TestDatabaseSizeWithFiles(t *testing.T) {
	svc, _ := newTestService(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "stock.db")
	if err := os.WriteFile(path, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+"-wal", []byte("de"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.store.SetDatabasePath(path)

	size := svc.store.DatabaseSize()
	if size["bytes"] != int64(5) || size["file"] != "stock.db" || size["dialect"] != "sqlite" {
		t.Fatalf("db_size = %v", size)
	}
}

func TestHealth(t *testing.T) {
	svc, db := newTestService(t)
	svc.now = func() time.Time { return time.Date(2026, 1, 9, 16, 0, 0, 0, timeutil.CN) }

	for _, stmt := range []string{
		`INSERT INTO trade_calendar(cal_date, is_open) VALUES
			('20260105',1), ('20260106',1), ('20260107',1), ('20260108',1), ('20260109',1)`,
		`INSERT INTO daily_kline(code, date, close) VALUES('600000','20260108',10)`,
		`INSERT INTO market_snapshot(date, code) VALUES('20251201','600000')`,
		`INSERT INTO kline_year_stat(year, dates, codes, rows, refreshed_at) VALUES('2025',2,1,2,'2026-01-01 00:00:00')`,
		`INSERT INTO stock_list(code, name, market) VALUES
			('600000','甲','sh'), ('688001','乙','sh'), ('830001','丙','bj')`,
		`INSERT INTO strategy_pick_perf(signal_date, strategy, code, status, untradable, n_oo) VALUES
			('20260105','ma-break','600000','done',0,NULL),
			('20260105','ma-break','600001','done',1,NULL),
			('20260106','ma-break','600002','pending',NULL,NULL)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	data, err := svc.Health(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data["ref_trading_day"] != "20260109" {
		t.Fatalf("ref = %v", data["ref_trading_day"])
	}
	if got := data["checked_at"].(string); !strings.HasSuffix(got, "+08:00") {
		t.Fatalf("checked_at = %s", got)
	}

	tableOf := func(name string) map[string]any {
		for _, row := range data["tables"].([]map[string]any) {
			if row["table"] == name {
				return row
			}
		}
		return nil
	}
	klTable := tableOf("daily_kline")
	if klTable["latest"] != "20260108" || klTable["lag_trading_days"] != 1 || klTable["stale"] != false {
		t.Fatalf("daily_kline = %v", klTable)
	}
	snap := tableOf("market_snapshot")
	if snap["stale"] != true {
		t.Fatalf("market_snapshot = %v", snap)
	}
	empty := tableOf("market_amount")
	if empty["latest"] != nil || empty["lag_trading_days"] != nil || empty["stale"] != false {
		t.Fatalf("market_amount = %v", empty)
	}

	stale := data["stale_tables"].([]string)
	foundSnap, foundKline := false, false
	for _, tname := range stale {
		if tname == "market_snapshot" {
			foundSnap = true
		}
		if tname == "daily_kline" {
			foundKline = true
		}
	}
	if !foundSnap || foundKline {
		t.Fatalf("stale_tables = %v", stale)
	}

	kline := data["kline"].(map[string]any)
	if kline["dates"] != 4 || kline["codes"] != 2 || kline["latest"] != "20260108" || kline["lag_trading_days"] != 1 {
		t.Fatalf("kline = %v", kline)
	}
	if len(kline["by_year"].([]map[string]any)) != 1 {
		t.Fatalf("by_year = %v", kline["by_year"])
	}
	// 2015~2026 中只有 2025 有数据 → 11 个空年。
	if gaps := kline["empty_years"].([]string); len(gaps) != 11 {
		t.Fatalf("empty_years = %v", gaps)
	}

	cal := data["calendar"].(map[string]any)
	if cal["has_today"] != true || cal["is_today_trading"] != true || cal["pool_latest"] != "20260106" {
		t.Fatalf("calendar = %v", cal)
	}

	stock := data["stock_list"].(map[string]any)
	if stock["total"] != 3 || stock["688"] != 1 || stock["non_sh_sz"] != 1 {
		t.Fatalf("stock_list = %v", stock)
	}

	pp := data["pick_perf"].(map[string]any)
	if pp["cost_backfill_pending"] != 1 || pp["cost_backfill_done"] != 2 ||
		pp["cost_backfill_total"] != 3 || pp["untradable_flag_missing"] != 1 {
		t.Fatalf("pick_perf = %v", pp)
	}
}

func TestTradingDaysBetween(t *testing.T) {
	now := time.Date(2026, 1, 6, 12, 0, 0, 0, timeutil.CN)
	days, err := TradingDaysBetween(now, "20260102", "20260106")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"20260102", "20260105", "20260106"}
	if len(days) != len(want) {
		t.Fatalf("days = %v", days)
	}
	for i := range want {
		if days[i] != want[i] {
			t.Fatalf("days = %v", days)
		}
	}
	// 结束日期晚于今天 → 截止今天。
	days, _ = TradingDaysBetween(now, "20260102", "20260120")
	if days[len(days)-1] != "20260106" {
		t.Fatalf("cap = %v", days)
	}
	if _, err := TradingDaysBetween(now, "bad", "20260106"); err == nil {
		t.Fatal("非法日期应报错")
	}
}

func TestToday(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	calls := 0
	svc.WithPoolFetcher(func(context.Context, string) (map[string]any, error) {
		calls++
		return map[string]any{"limit_up": 2, "break": 1}, nil
	})

	// 周末。
	svc.now = func() time.Time { return time.Date(2026, 1, 10, 16, 0, 0, 0, timeutil.CN) }
	if res, _ := svc.Today(ctx); res["status"] != "weekend" {
		t.Fatalf("weekend = %v", res)
	}
	// 盘中。
	svc.now = func() time.Time { return time.Date(2026, 1, 9, 10, 0, 0, 0, timeutil.CN) }
	if res, _ := svc.Today(ctx); res["status"] != "market_open" {
		t.Fatalf("open = %v", res)
	}
	// 收盘后抓取。
	svc.now = func() time.Time { return time.Date(2026, 1, 9, 16, 0, 0, 0, timeutil.CN) }
	res, err := svc.Today(ctx)
	if err != nil || res["status"] != "ok" || res["fetched"] != true || res["limit_up"] != 2 || calls != 1 {
		t.Fatalf("ok = %v, calls=%d", res, calls)
	}
	// 已有池 → cached。
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code) VALUES('20260109','600000')`); err != nil {
		t.Fatal(err)
	}
	if res, _ := svc.Today(ctx); res["status"] != "cached" {
		t.Fatalf("cached = %v", res)
	}
	// 非交易日。
	if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES('20260112',0)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 12, 16, 0, 0, 0, timeutil.CN) }
	if res, _ := svc.Today(ctx); res["status"] != "not_trading_day" {
		t.Fatalf("not trading = %v", res)
	}
}

func TestPoolFetchJob(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	calls := 0
	mgr := NewKlineJobManager(store.New(db), nil, 0)
	mgr.fetchDelay = 0
	mgr.WithPoolFetcher(func(context.Context, string) (map[string]any, error) {
		calls++
		return map[string]any{"limit_up": 1}, nil
	})

	waitJob := func(id string) map[string]any {
		deadline := time.Now().Add(5 * time.Second)
		for {
			view, err := mgr.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			if view["finished"] == true {
				return view
			}
			if time.Now().After(deadline) {
				t.Fatal("任务超时")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	job := mgr.StartPoolFetch([]string{"20260105", "20260106"})
	view := waitJob(job.JobID)
	if view["requested"] != 2 || view["fetched"] != 2 || view["done"] != 2 || calls != 2 {
		t.Fatalf("view = %v calls=%d", view, calls)
	}

	// 已有池的日期计 cached。
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code) VALUES('20260105','600000')`); err != nil {
		t.Fatal(err)
	}
	calls = 0
	job = mgr.StartPoolFetch([]string{"20260105", "20260106"})
	view = waitJob(job.JobID)
	if view["cached"] != 1 || view["fetched"] != 1 || calls != 1 {
		t.Fatalf("second = %v calls=%d", view, calls)
	}

	// 抓取失败计入 failed。
	mgr.WithPoolFetcher(func(context.Context, string) (map[string]any, error) {
		return nil, errors.New("upstream down")
	})
	job = mgr.StartPoolFetch([]string{"20260107"})
	view = waitJob(job.JobID)
	if view["failed_count"] != 1 || len(view["failed"].([]map[string]any)) != 1 {
		t.Fatalf("failed = %v", view)
	}
}

func TestSpotRowsFromRaw(t *testing.T) {
	mk := func(pct, fmv string) []string {
		f := make([]string, 46)
		f[1], f[2], f[3], f[6] = "甲", "600000", "10", "100"
		f[32], f[37], f[38], f[43], f[44], f[45] = pct, "200", "1.5", "3", fmv, "80"
		return f
	}
	rows := SpotRowsFromRaw(map[string][]string{
		"a": mk("5.0", "50"),
		"b": mk("4.4", "50"),  // 涨幅不足
		"c": mk("bad", "50"),  // 非法涨幅
		"d": mk("6.0", "0"),   // 市值 0 → nil
		"e": {"too", "short"}, // 字段不足
	})
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	var first map[string]any
	for _, r := range rows {
		if r["code"] == "600000" && r["float_mv"] != nil {
			first = r
		}
	}
	if first == nil {
		t.Fatalf("rows = %v", rows)
	}
	if first["price"] != 10.0 || first["pct"] != 5.0 || first["volume"] != 100.0 ||
		first["amount"] != 2e6 || first["turnover"] != 1.5 || first["amplitude"] != 3.0 ||
		first["float_mv"] != 50e8 || first["total_mv"] != 80e8 {
		t.Fatalf("row = %v", first)
	}
	for _, r := range rows {
		if r["float_mv"] == nil && r["pct"] != 6.0 {
			continue
		}
		if r["pct"] == 6.0 && r["float_mv"] != nil {
			t.Fatalf("市值 0 应为 nil: %v", r)
		}
	}
}

func TestEnsureSnapshot(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	calls := 0
	svc.WithSnapshotSource(func(context.Context) ([]map[string]any, error) {
		calls++
		return []map[string]any{
			{"code": "600000", "name": "甲", "pct": 5.0},
			{"code": "600001", "name": "乙", "pct": 6.0},
		}, nil
	})

	res, err := svc.EnsureSnapshot(ctx, "20260105")
	if err != nil {
		t.Fatal(err)
	}
	if res["status"] != "ok" || res["count"] != 2 {
		t.Fatalf("res = %v", res)
	}
	// 幂等：第二次走缓存，不再抓取。
	res, _ = svc.EnsureSnapshot(ctx, "20260105")
	if res["status"] != "cached" || calls != 1 {
		t.Fatalf("cached = %v calls=%d", res, calls)
	}

	// 空结果。
	svc.WithSnapshotSource(func(context.Context) ([]map[string]any, error) { return nil, nil })
	if res, _ := svc.EnsureSnapshot(ctx, "20260106"); res["status"] != "empty" {
		t.Fatalf("empty = %v", res)
	}

	// 抓取失败。
	svc.WithSnapshotSource(func(context.Context) ([]map[string]any, error) { return nil, errors.New("down") })
	res, _ = svc.EnsureSnapshot(ctx, "20260107")
	if res["status"] != "failed" || res["error"] == nil {
		t.Fatalf("failed = %v", res)
	}
}

func TestTodayFetchesSnapshot(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	svc.now = func() time.Time { return time.Date(2026, 1, 13, 16, 0, 0, 0, timeutil.CN) }
	svc.WithPoolFetcher(func(context.Context, string) (map[string]any, error) {
		return map[string]any{"limit_up": 1}, nil
	})
	svc.WithSnapshotSource(func(context.Context) ([]map[string]any, error) {
		return []map[string]any{{"code": "600000", "name": "甲", "pct": 5.0}}, nil
	})

	res, err := svc.Today(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res["status"] != "ok" {
		t.Fatalf("res = %v", res)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM market_snapshot WHERE date='20260113'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("snapshot rows = %d", n)
	}
}

func TestEnrichLimitUpReasons(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	svc.now = func() time.Time { return time.Date(2026, 1, 5, 16, 0, 0, 0, timeutil.CN) }
	svc.WithUpReasonSource(func(context.Context) (map[string]string, error) {
		return map[string]string{"600000": "测试原因"}, nil
	})

	// 当天：更新。
	svc.EnrichLimitUpReasons(ctx, "20260105")
	var reason *string
	if err := db.QueryRow(`SELECT up_reason FROM limit_up_pool WHERE date='20260105' AND code='600000'`).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason == nil || *reason != "测试原因" {
		t.Fatalf("reason = %v", reason)
	}

	// 非当天：不抓取、不更新。
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES('20260104','600000','甲')`); err != nil {
		t.Fatal(err)
	}
	svc.EnrichLimitUpReasons(ctx, "20260104")
	if err := db.QueryRow(`SELECT up_reason FROM limit_up_pool WHERE date='20260104' AND code='600000'`).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason != nil {
		t.Fatalf("非当天不应更新: %v", reason)
	}
}
