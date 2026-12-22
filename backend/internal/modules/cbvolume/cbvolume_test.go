package cbvolume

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
	svc := NewService(store.New(db))
	svc.now = func() time.Time { return time.Date(2026, 1, 9, 16, 0, 0, 0, timeutil.CN) }
	return svc, db
}

func TestPoolEmpty(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.Pool(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data["as_of"] != nil || len(data["items"].([]map[string]any)) != 0 {
		t.Fatalf("data = %v", data)
	}
}

func TestPoolSlots(t *testing.T) {
	svc, db := newTestService(t)
	for _, d := range []string{"20260105", "20260106", "20260108", "20260109"} {
		if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES(?, 1)`, d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO cb_volume_pool(date, code, name, stock_code, stock_name, amount, ratio) VALUES
		('20260109','110001','转债甲','600000','正股甲',1000,3.5),
		('20260107','110001','转债甲','600000','正股甲',900,3.1),
		('20260108','110002','转债乙','600001','正股乙',1200,4.0),
		('20260107','110003','转债丙','600002','正股丙',800,2.9)`); err != nil {
		t.Fatal(err)
	}

	data, err := svc.Pool(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	items := data["items"].([]map[string]any)
	if len(items) != 3 {
		t.Fatalf("items = %d", len(items))
	}
	byCode := map[string]map[string]any{}
	for _, it := range items {
		byCode[it["code"].(string)] = it
	}
	a := byCode["110001"]
	if a["slot"] != 0 || a["times"] != 2 || a["days_ago"] != 0 {
		t.Fatalf("110001 = %v", a)
	}
	if a["stock_code"] != "600000" || a["stock_name"] != "正股甲" {
		t.Fatalf("正股映射 = %v", a)
	}
	if byCode["110002"]["slot"] != 1 {
		t.Fatalf("110002 = %v", byCode["110002"])
	}
	if byCode["110003"]["slot"] != recentSlots || byCode["110003"]["days_ago"] != nil {
		t.Fatalf("日历空洞 = %v", byCode["110003"])
	}
}
