package auction

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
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
	for _, stmt := range []string{
		`INSERT INTO call_auction_snapshot
			(date, code, name, price, pre_close, gap_pct, vol, amount, float_mv, free_float_mv, captured_at) VALUES
			('20260105','A','甲',11,10,1.0,100,1000,1000,800,'2026-01-05 09:26:00'),
			('20260105','B','乙',10.2,10,2.0,200,2000,1000,800,'2026-01-05 09:26:00'),
			('20260105','C','丙',10.3,10,3.0,300,3000,1000,800,'2026-01-05 09:26:00'),
			('20260106','A','甲',10.2,10,2.0,150,1500,1000,800,'2026-01-06 09:26:00'),
			('20260106','B','乙',10.4,10,4.0,400,4000,1000,800,'2026-01-06 09:26:00'),
			('20260106','C','丙',9.9,10,-1.0,100,900,1000,800,'2026-01-06 09:26:00')`,
		`INSERT INTO stock_industry(code, industry, updated_at) VALUES
			('A','银行','2026-01-01'), ('B','银行','2026-01-01'), ('C','银行','2026-01-01')`,
		`INSERT INTO call_auction_daily_stat(date, count, avg_gap, gap_up, gap_down, total_amount, total_vol)
			VALUES('20260105',3,2.0,3,0,6000,600)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	return NewService(store.New(db)), db
}

func TestDates(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.Dates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	dates := data["dates"].([]string)
	if len(dates) != 2 || dates[0] != "20260105" || data["latest"] != "20260106" {
		t.Fatalf("dates = %v latest=%v", dates, data["latest"])
	}
}

func TestSnapshot(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.Snapshot(context.Background(), "20260106", "gap_pct", 2, "desc")
	if err != nil {
		t.Fatal(err)
	}
	if data["source"] != "snapshot" || data["prev_date"] != "20260105" {
		t.Fatalf("meta = %v", data)
	}
	if data["total"] != 3 {
		t.Fatalf("total = %v", data["total"])
	}
	items := data["items"].([]map[string]any)
	if len(items) != 2 || items[0]["code"] != "B" || items[1]["code"] != "A" {
		t.Fatalf("items = %v", items)
	}
	a := items[1]
	if a["prev_gap_pct"] != 1.0 || a["vol_chg_pct"] != 50.0 || a["amount_chg_pct"] != 50.0 {
		t.Fatalf("A prev = %v", a)
	}
	if a["gap_chg_pp"] != 1.0 || a["amount_mv_pct"] != 150.0 {
		t.Fatalf("A ratios = %v", a)
	}
	// 快照只返回前端展示/筛选/排序/说明用到的字段，旧字段不应再下发。
	for _, removed := range []string{
		"amount_ffmv_pct", "free_float_mv", "float_mv", "pre_close", "open",
		"captured_at", "date", "volume_ratio", "aqs_score_raw", "aqs_signal_max",
	} {
		if _, ok := a[removed]; ok {
			t.Fatalf("精简快照不应包含字段 %q: %v", removed, a)
		}
	}
	if a["vol_vs5"] != 1.5 || a["vol_vs5_n"] != 1 {
		t.Fatalf("A vol_vs5 = %v / %v", a["vol_vs5"], a["vol_vs5_n"])
	}
	if a["board_gap_pct"] != 2.0 || a["industry"] != "银行" || a["industry_gap_pct"] != 2.0 {
		t.Fatalf("A group = %v", a)
	}
	// AQS v2 已接入：缺历史 K 线时正向覆盖只有 60，不可排名。
	if _, ok := a["aqs_score"]; !ok {
		t.Fatalf("缺少 aqs_score: %v", a)
	}
	if a["aqs_rankable"] != false {
		t.Fatalf("aqs_rankable = %v（无历史 K 线应不可排名）", a["aqs_rankable"])
	}
	if a["aqs_pct"] != nil {
		t.Fatalf("不可排名 aqs_pct 应为 nil: %v", a["aqs_pct"])
	}

	stats := data["stats"].(map[string]any)
	if stats["count"] != 3 || stats["avg_gap"] != 1.67 || stats["gap_up"] != 2 ||
		stats["gap_down"] != 1 || stats["total_amount"] != 6400.0 || stats["total_vol"] != 650.0 {
		t.Fatalf("stats = %v", stats)
	}
	if data["market_env"] != nil {
		t.Fatalf("market_env = %v（无交易日历应为 nil）", data["market_env"])
	}
	avgDates := data["avg5_dates"].([]string)
	if len(avgDates) != 1 || avgDates[0] != "20260105" {
		t.Fatalf("avg5_dates = %v", avgDates)
	}
}

func TestSnapshotEmpty(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.Snapshot(context.Background(), "20260107", "gap_pct", 300, "desc")
	if err != nil {
		t.Fatal(err)
	}
	if data["source"] != "none" || data["total"] != 0 {
		t.Fatalf("data = %v", data)
	}
	stats := data["stats"].(map[string]any)
	if stats["count"] != 0 || stats["avg_gap"] != nil {
		t.Fatalf("stats = %v", stats)
	}
	if len(data["items"].([]map[string]any)) != 0 {
		t.Fatalf("items = %v", data["items"])
	}
}

func TestHistoryRebuildsMissing(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.History(context.Background(), 120)
	if err != nil {
		t.Fatal(err)
	}
	items := data["items"].([]map[string]any)
	if len(items) != 2 || items[0]["date"] != "20260105" || items[1]["date"] != "20260106" {
		t.Fatalf("items = %v", items)
	}
	if data["latest"] != "20260106" {
		t.Fatalf("latest = %v", data["latest"])
	}
	if dbval.Int(items[1], "count") != 3 {
		t.Fatalf("rebuild = %v", items[1])
	}
}

func capRow(code, ts string) map[string]any {
	return map[string]any{
		"code": code, "name": code, "open": 11.0, "pre_close": 10.0,
		"gap_pct": 10.0, "vol": 100.0, "amount": 1000.0, "float_mv": 1e8,
		"turnover": 1.0, "volume_ratio": 1.0, "ts": ts,
	}
}

func TestCaptureOK(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	svc.now = func() time.Time { return time.Date(2026, 1, 5, 9, 27, 0, 0, timeutil.CN) }
	svc.WithSpotSource(func(context.Context) ([]map[string]any, []string, int, error) {
		return []map[string]any{
			capRow("600000", "20260105092600"),
			capRow("600001", "20260105092630"),
		}, nil, 2, nil
	})
	ffsCalls := 0
	svc.WithFreeFloatShares(func(context.Context) (map[string]float64, error) {
		ffsCalls++
		return map[string]float64{"600000": 1000}, nil
	})

	res, err := svc.Capture(ctx, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if res["status"] != "ok" || res["count"] != 2 {
		t.Fatalf("res = %v", res)
	}
	if cov, ok := res["coverage"].(*float64); !ok || cov == nil || *cov != 1.0 {
		t.Fatalf("coverage = %v", res["coverage"])
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM call_auction_snapshot WHERE date='20260105'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	// 种子 3 行 + 本次采集 2 行。
	if n != 5 {
		t.Fatalf("snapshot rows = %d", n)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM call_auction_snapshot
		WHERE date='20260105' AND captured_at LIKE '202601050926%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("captured rows = %d", n)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM call_auction_daily_stat WHERE date='20260105' AND "count"=5`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("daily stat = %d", n)
	}
	if v, ok, _ := svc.store.GetFetchMeta(ctx, "20260105", "call_auction"); !ok || v == "" {
		t.Fatal("完成标记未写入")
	}

	if res["free_float_mv"] != 1 {
		t.Fatalf("free_float_mv 命中数 = %v", res["free_float_mv"])
	}
	var ffmv sql.NullFloat64
	if err := db.QueryRow(`SELECT free_float_mv FROM call_auction_snapshot
		WHERE date='20260105' AND code='600000'`).Scan(&ffmv); err != nil {
		t.Fatal(err)
	}
	if !ffmv.Valid || ffmv.Float64 != 11000 {
		t.Fatalf("free_float_mv = %v", ffmv)
	}

	// 第二次命中缓存。
	again, _ := svc.Capture(ctx, "", false)
	if again["status"] != "cached" {
		t.Fatalf("cached = %v", again)
	}
	// force 重跑，但股本按日缓存，不应再次抓取。
	if _, err := svc.Capture(ctx, "", true); err != nil {
		t.Fatal(err)
	}
	if ffsCalls != 1 {
		t.Fatalf("自由流通股本抓取 %d 次，应按日缓存", ffsCalls)
	}
}

func TestCaptureUnsupportedDate(t *testing.T) {
	svc, _ := newTestService(t)
	svc.now = func() time.Time { return time.Date(2026, 1, 5, 9, 27, 0, 0, timeutil.CN) }
	res, err := svc.Capture(context.Background(), "20260101", false)
	if err != nil || res["status"] != "unsupported" {
		t.Fatalf("res = %v, %v", res, err)
	}
}

func TestCaptureEmptyAndRetry(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	svc.now = func() time.Time { return time.Date(2026, 1, 5, 9, 27, 0, 0, timeutil.CN) }
	svc.WithSpotSource(func(context.Context) ([]map[string]any, []string, int, error) {
		return []map[string]any{capRow("600000", "20260105093100")}, nil, 1, nil
	})
	res, _ := svc.Capture(ctx, "", false)
	if res["status"] != "empty" || res["outside_window"] != 1 {
		t.Fatalf("res = %v", res)
	}
	if v, ok, _ := svc.store.GetMeta(ctx, "auction:retry:20260105"); !ok || v == "" {
		t.Fatal("应写入冷却时间")
	}
	second, _ := svc.Capture(ctx, "", false)
	if second["status"] != "retry_later" {
		t.Fatalf("second = %v", second)
	}
}

func TestCaptureDegradedReachesMaxAttempts(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	svc.now = func() time.Time { return time.Date(2026, 1, 5, 9, 27, 0, 0, timeutil.CN) }
	svc.WithSpotSource(func(context.Context) ([]map[string]any, []string, int, error) {
		return []map[string]any{capRow("600000", "20260105092600")}, nil, 4, nil
	})
	var res map[string]any
	for i := 0; i < 4; i++ {
		res, _ = svc.Capture(ctx, "", true)
	}
	if res["status"] != "degraded" || res["message"] != "已达重试上限，今日快照不完整（见覆盖率）" {
		t.Fatalf("res = %v", res)
	}
	if v, ok, _ := svc.store.GetFetchMeta(ctx, "20260105", "call_auction"); !ok || v == "" {
		t.Fatal("达上限应收尾写入完成标记")
	}
}

func TestSnapshotDayCache(t *testing.T) {
	svc, db := newTestService(t)
	mr := miniredis.RunT(t)
	cfg := cache.DefaultConfig()
	cfg.Addr = mr.Addr()
	svc.WithCache(cache.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil))))
	ctx := context.Background()

	first, err := svc.Snapshot(ctx, "20260106", "gap_pct", 300, "desc")
	if err != nil {
		t.Fatal(err)
	}
	if len(first["items"].([]map[string]any)) != 3 {
		t.Fatalf("first = %v", first["items"])
	}
	// 删掉当日明细：若仍返回 3 条，说明读的是 23h30m 的当日缓存。
	if _, err := db.Exec(`DELETE FROM call_auction_snapshot WHERE date='20260106'`); err != nil {
		t.Fatal(err)
	}
	second, err := svc.Snapshot(ctx, "20260106", "gap_pct", 300, "desc")
	if err != nil {
		t.Fatal(err)
	}
	if len(second["items"].([]map[string]any)) != 3 {
		t.Fatalf("second = %v", second["items"])
	}
	ttl := mr.TTL(auctionDayKey("20260106"))
	if ttl < 23*time.Hour || ttl > 23*time.Hour+30*time.Minute {
		t.Fatalf("ttl = %v", ttl)
	}
}
