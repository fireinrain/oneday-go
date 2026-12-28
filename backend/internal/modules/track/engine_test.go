package track

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newEngineTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewService(store.New(db)), db
}

func TestPoolFromLimitUp(t *testing.T) {
	svc, db := newEngineTestService(t)
	ctx := context.Background()

	// A 合格；B 科创板；C ST；D 成交额不足；E 连板过高；F 合格但无日线。
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name, price, pct, amount, consecutive, industry) VALUES
		('20260102','600000','甲',10,10,300000000,1,'银行'),
		('20260102','688001','科创',10,10,300000000,1,'电子'),
		('20260102','000002','ST乙',10,10,300000000,1,'其他'),
		('20260102','000003','丙',10,10,100000000,1,'其他'),
		('20260102','000004','丁',10,10,300000000,4,'其他'),
		('20260102','000005','戊',5,10,300000000,2,'其他')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume) VALUES
		('600000','20260101',8.8,9.2,8.5,9,1000),
		('600000','20260102',9.5,10.2,9.2,10,2000)`); err != nil {
		t.Fatal(err)
	}

	n, err := svc.PoolFromLimitUp(ctx, "20260102")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("added = %d, want 2（A、F）", n)
	}

	row, err := svc.store.TrackByCodeZT(ctx, "600000", "20260102")
	if err != nil || row == nil {
		t.Fatalf("track row = %v, %v", row, err)
	}
	if dbval.OrZero(dbval.Float(row, "zt_close")) != 10 ||
		dbval.OrZero(dbval.Float(row, "zt_open")) != 9.5 ||
		dbval.OrZero(dbval.Float(row, "zt_low")) != 9.2 {
		t.Fatalf("zt 价格 = %v", row)
	}
	// 原实现取区间内**最早**一根的成交量作为 zt_volume。
	if dbval.OrZero(dbval.Float(row, "zt_volume")) != 1000 {
		t.Fatalf("zt_volume = %v", row["zt_volume"])
	}
	if dbval.OrZero(dbval.Float(row, "support_close")) != 10 ||
		dbval.OrZero(dbval.Float(row, "support_low")) != 9.2 {
		t.Fatalf("supports = %v", row)
	}
	if dbval.String(row, "status") != "watching" {
		t.Fatalf("status = %v", row["status"])
	}

	// 幂等。
	if n, _ := svc.PoolFromLimitUp(ctx, "20260102"); n != 0 {
		t.Fatalf("second added = %d, want 0", n)
	}
}

func TestAddManual(t *testing.T) {
	svc, db := newEngineTestService(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume) VALUES
		('600000','20260101',8.8,9.2,8.5,9,1000),
		('600000','20260102',9.5,10.2,9.2,10,2000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name, price, industry) VALUES
		('20260102','600000','甲',10,'银行')`); err != nil {
		t.Fatal(err)
	}

	id, err := svc.AddManual(ctx, "600000", "20260102")
	if err != nil || id == 0 {
		t.Fatalf("AddManual = %d, %v", id, err)
	}
	// 已存在。
	if id2, _ := svc.AddManual(ctx, "600000", "20260102"); id2 != 0 {
		t.Fatalf("duplicate = %d", id2)
	}
	// 无数据。
	if id3, _ := svc.AddManual(ctx, "999999", "20260102"); id3 != 0 {
		t.Fatalf("no data = %d", id3)
	}
}

func TestRefreshEnteredExits(t *testing.T) {
	svc, db := newEngineTestService(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO track_pool(id, code, zt_date, status, entry_price, entry_stop, meta_json) VALUES
		(20,'600000','20260102','entered',10,9.5,'{"entered_price":10,"entered_stop":9.5,"entered_at":"2026-01-02T15:00:00","peak_price":10}'),
		(21,'600001','20260102','entered',10,9.5,'{"entered_price":10,"entered_stop":9.5,"entered_at":"2026-01-02T15:00:00"}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close) VALUES
		('600000','20260103',10.0,10.2,9.8,10.1),
		('600000','20260105',10.5,11.2,10.8,11.0),
		('600001','20260103',9.8,9.9,9.4,9.5)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 6, 10, 0, 0, 0, timeutil.CN) }

	row, _ := svc.store.TrackByID(ctx, 20)
	if _, err := svc.RefreshEntered(ctx, row); err != nil {
		t.Fatal(err)
	}
	row, _ = svc.store.TrackByID(ctx, 20)
	if dbval.String(row, "status") != "exited" || dbval.String(row, "exit_reason") != "take_profit" ||
		dbval.String(row, "exit_date") != "20260105" {
		t.Fatalf("take profit = %v", row)
	}

	row, _ = svc.store.TrackByID(ctx, 21)
	if _, err := svc.RefreshEntered(ctx, row); err != nil {
		t.Fatal(err)
	}
	row, _ = svc.store.TrackByID(ctx, 21)
	if dbval.String(row, "exit_reason") != "stop_loss" || dbval.String(row, "exit_date") != "20260103" {
		t.Fatalf("stop loss = %v", row)
	}
}

func TestRefreshOneBrokenSupport(t *testing.T) {
	svc, db := newEngineTestService(t)
	ctx := context.Background()
	for _, d := range []string{"20260105", "20260106", "20260107"} {
		if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES(?, 'X', '占位')`, d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO track_pool(id, code, zt_date, zt_close, zt_volume, support_close, support_half, support_open, support_low, status) VALUES
		(30,'600000','20260105',10,100,10,9.8,9.6,9.2,'watching')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume) VALUES
		('600000','20260106',9.8,9.9,9.5,9.7,70),
		('600000','20260107',9.4,9.5,9.0,9.0,60)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 7, 16, 0, 0, 0, timeutil.CN) }

	row, _ := svc.store.TrackByID(ctx, 30)
	res, err := svc.RefreshOne(ctx, row)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := res["ready"].(bool); b {
		t.Fatalf("res = %v", res)
	}
	row, _ = svc.store.TrackByID(ctx, 30)
	if dbval.String(row, "status") != "exited" || dbval.String(row, "exit_reason") != "broken_support" {
		t.Fatalf("row = %v", row)
	}
	if dbval.String(row, "latest_date") != "20260107" {
		t.Fatalf("latest_date = %v", row["latest_date"])
	}
	daily, _ := svc.store.TrackDaily(ctx, 30)
	if len(daily) != 2 {
		t.Fatalf("track_daily = %d", len(daily))
	}
}

func TestCatchUpPool(t *testing.T) {
	svc, db := newEngineTestService(t)
	ctx := context.Background()
	for _, d := range []string{"20260105", "20260106"} {
		if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name, price, amount, consecutive) VALUES(?, '600000', '甲', 10, 300000000, 1)`, d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume) VALUES
		('600000','20260105',10,10,10,10,100),
		('600000','20260106',10,10,10,10,100)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 6, 16, 0, 0, 0, timeutil.CN) }

	out, err := svc.CatchUpPool(ctx, "", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if out["scanned"] != 2 || out["added"] != 2 || out["filled_total"] != 2 {
		t.Fatalf("catch up = %v", out)
	}
	// 已入池后再次补跑不再新增。
	out, _ = svc.CatchUpPool(ctx, "", "", 20)
	if out["added"] != 0 || out["missing_total"] != 0 {
		t.Fatalf("second catch up = %v", out)
	}
}

func TestRefreshEnteredBackwardAdjustsExDate(t *testing.T) {
	svc, db := newEngineTestService(t)
	ctx := context.Background()
	// 入场基准日 2026-01-02，入场价 10、止损 9.5；2026-01-05 每 10 股转增 10 股。
	if _, err := db.Exec(`INSERT INTO track_pool(id, code, zt_date, status, entry_price, entry_stop, meta_json)
		VALUES (30,'600010','20260102','entered',10,9.5,'{"entered_price":10,"entered_stop":9.5,"entered_at":"2026-01-02T15:00:00","basis_date":"20260102","peak_price":10}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, songzhuangu, qfq_mul, qfq_add, source) VALUES
		('600010','20260105',10,0.5,0,'test')`); err != nil {
		t.Fatal(err)
	}
	// 除权后原始最低 4.85 看似跌破 9.5，换算回基准日为 9.7，不应触发止损；收盘 5.2 对应 10.4。
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close) VALUES
		('600010','20260105',5.0,5.3,4.85,5.2)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 6, 10, 0, 0, 0, timeutil.CN) }
	row, _ := svc.store.TrackByID(ctx, 30)
	if _, err := svc.RefreshEntered(ctx, row); err != nil {
		t.Fatal(err)
	}
	row, _ = svc.store.TrackByID(ctx, 30)
	if dbval.String(row, "status") != "entered" {
		t.Fatalf("status = %v, exit_reason = %v（复权后不应假止损）", row["status"], row["exit_reason"])
	}
	meta := parseMeta(dbval.String(row, "meta_json"))
	if peak, _ := meta["peak_price"].(float64); peak < 10.59 || peak > 10.61 {
		t.Fatalf("peak_price = %v, want 10.6", meta["peak_price"])
	}
}
