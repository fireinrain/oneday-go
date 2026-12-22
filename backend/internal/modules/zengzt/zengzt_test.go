package zengzt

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

func TestPoolSlotsAndTimes(t *testing.T) {
	svc, db := newTestService(t)
	for _, d := range []string{"20260105", "20260106", "20260108", "20260109"} {
		if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES(?, 1)`, d); err != nil {
			t.Fatal(err)
		}
	}
	// 窗口 = 20260105..20260109；20260107 刻意不在日历（模拟空洞）。
	if _, err := db.Exec(`INSERT INTO break_pool(date, code, name, pct) VALUES
		('20260109','A','甲',9.0),
		('20260107','A','甲',8.0),
		('20260108','B','乙',7.0),
		('20260107','D','丁',6.0)`); err != nil {
		t.Fatal(err)
	}

	data, err := svc.Pool(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data["as_of"] != "20260109" {
		t.Fatalf("as_of = %v", data["as_of"])
	}
	items := data["items"].([]map[string]any)
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3", len(items))
	}
	// 排序：slot 升序。
	byCode := map[string]map[string]any{}
	for _, it := range items {
		byCode[it["code"].(string)] = it
	}
	a := byCode["A"]
	if a["slot"] != 0 || a["times"] != 2 || a["days_ago"] != 0 {
		t.Fatalf("A = %v", a)
	}
	if b := byCode["B"]; b["slot"] != 1 {
		t.Fatalf("B = %v", b)
	}
	d := byCode["D"]
	if d["slot"] != recentSlots || d["days_ago"] != nil {
		t.Fatalf("日历空洞应落更早档: %v", d)
	}

	slots := data["slots"].([]map[string]any)
	if slots[0]["count"] != 1 || slots[1]["count"] != 1 || slots[recentSlots]["count"] != 1 {
		t.Fatalf("slots = %v", slots)
	}
}

func TestPoolEmptyCalendar(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.Pool(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data["as_of"] != nil || len(data["items"].([]map[string]any)) != 0 {
		t.Fatalf("data = %v", data)
	}
	if len(data["slots"].([]map[string]any)) != len(slotLabels) {
		t.Fatalf("slots = %v", data["slots"])
	}
}
