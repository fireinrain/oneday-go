package dataadmin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestKlineJobManager(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO stock_list(code, name) VALUES('600000','甲'), ('000001','乙')`,
		`INSERT INTO trade_calendar(cal_date, is_open) VALUES
			('20260105',1), ('20260106',1), ('20260107',1), ('20260108',1), ('20260109',1)`,
		`INSERT INTO daily_kline(code, date, close) VALUES('000001','20260109',10)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	calls := 0
	fetch := func(_ context.Context, code, start, end string) ([]marketdata.DailyBar, error) {
		calls++
		if code != "600000" {
			t.Errorf("只应对缺数据的 600000 抓取，实际 %s", code)
		}
		if start != "20260105" || end != "20260109" {
			t.Errorf("区间 = %s~%s", start, end)
		}
		return []marketdata.DailyBar{{
			Code: code, Time: time.Date(2026, 1, 6, 0, 0, 0, 0, timeutil.CN),
			Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 100, Amount: 1000,
		}}, nil
	}
	mgr := NewKlineJobManager(store.New(db), fetch, 0)
	mgr.now = func() time.Time { return time.Date(2026, 1, 10, 12, 0, 0, 0, timeutil.CN) }

	res, err := mgr.Start(context.Background(), "20260105", "20260109")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res["job_id"].(string)
	if id == "" || res["total"] != 2 {
		t.Fatalf("start = %v", res)
	}

	var view map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for {
		view, err = mgr.Get(id)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if view["finished"] == true {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("任务超时")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if view["done"] != 2 || view["fetched"] != 1 || view["cached"] != 1 ||
		view["failed_count"] != 0 || view["requested"] != 2 {
		t.Fatalf("view = %v", view)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}

	var closePx float64
	if err := db.QueryRow(`SELECT close FROM daily_kline WHERE code='600000' AND date='20260106'`).Scan(&closePx); err != nil {
		t.Fatal(err)
	}
	if closePx != 10.5 {
		t.Fatalf("close = %v", closePx)
	}

	// 过期后自动清理。
	mgr.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, err := mgr.Get(id); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("expired: %v", err)
	}

	// 空股票池返回消息。
	if _, err := db.Exec(`DELETE FROM stock_list`); err != nil {
		t.Fatal(err)
	}
	res, err = mgr.Start(context.Background(), "20260105", "20260109")
	if err != nil || res["job_id"] != nil || res["message"] == nil {
		t.Fatalf("empty = %v, %v", res, err)
	}
}

func TestKlineJobFailure(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO stock_list(code, name) VALUES('600000','甲')`); err != nil {
		t.Fatal(err)
	}
	fetch := func(context.Context, string, string, string) ([]marketdata.DailyBar, error) {
		return nil, errors.New("upstream down")
	}
	mgr := NewKlineJobManager(store.New(db), fetch, 0)
	res, _ := mgr.Start(context.Background(), "20260105", "20260109")
	id := res["job_id"].(string)
	var view map[string]any
	for i := 0; i < 200; i++ {
		view, _ = mgr.Get(id)
		if view["finished"] == true {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if view["failed_count"] != 1 || len(view["failed"].([]map[string]any)) != 1 {
		t.Fatalf("view = %v", view)
	}
}

func TestRefreshIncremental(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO trade_calendar(cal_date, is_open) VALUES
			('20260105',1), ('20260106',1), ('20260107',1), ('20260108',1)`,
		`INSERT INTO daily_kline(code, date, close) VALUES
			('600000','20260105',10), ('000001','20260108',20)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	type call struct{ code, start, end string }
	var calls []call
	fetch := func(_ context.Context, code, start, end string) ([]marketdata.DailyBar, error) {
		calls = append(calls, call{code, start, end})
		if code == "600001" {
			return nil, errors.New("boom")
		}
		return []marketdata.DailyBar{{
			Code: code, Time: time.Date(2026, 1, 6, 0, 0, 0, 0, timeutil.CN),
			Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 100, Amount: 1000,
		}}, nil
	}
	mgr := NewKlineJobManager(store.New(db), fetch, 0)
	done, failed, err := mgr.RefreshIncremental(ctx,
		[]string{"600000", "000001", "600001"}, "20260101", "20260108")
	if err != nil {
		t.Fatal(err)
	}
	if done != 1 || failed != 1 {
		t.Fatalf("done=%d failed=%d", done, failed)
	}
	if len(calls) != 2 ||
		calls[0] != (call{"600000", "20260106", "20260108"}) ||
		calls[1] != (call{"600001", "20260101", "20260108"}) {
		t.Fatalf("calls = %+v", calls)
	}
	var closePx float64
	if err := db.QueryRow(`SELECT close FROM daily_kline WHERE code='600000' AND date='20260106'`).Scan(&closePx); err != nil {
		t.Fatal(err)
	}
	if closePx != 10.5 {
		t.Fatalf("close = %v", closePx)
	}
}
