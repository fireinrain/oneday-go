package xuanxue

import (
	"context"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestCalendarMonth(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code) VALUES
		('20260105','000001'), ('20260105','600000'), ('20260106','000001')`); err != nil {
		t.Fatal(err)
	}

	svc := NewService(store.New(db))
	data, err := svc.CalendarMonth(context.Background(), "202601")
	if err != nil {
		t.Fatal(err)
	}
	if data["month"] != "202601" {
		t.Fatalf("month = %v", data["month"])
	}
	days := data["days"].([]map[string]any)
	if len(days) != 31 {
		t.Fatalf("days = %d, want 31", len(days))
	}
	if days[0]["ymd"] != "20260101" || days[30]["ymd"] != "20260131" {
		t.Fatalf("首尾 = %v ~ %v", days[0]["ymd"], days[30]["ymd"])
	}
	if days[4]["zt_count"] != 2 || days[5]["zt_count"] != 1 || days[6]["zt_count"] != 0 {
		t.Fatalf("zt_count = %v/%v/%v", days[4]["zt_count"], days[5]["zt_count"], days[6]["zt_count"])
	}
	if days[0]["day_ganzhi"] == "" || days[0]["jianchu"] == "" {
		t.Fatalf("缺少日历要素: %v", days[0])
	}
}

func TestCalendarValidation(t *testing.T) {
	svc := NewService(nil)
	if _, err := svc.Calendar("2026-01-05"); err == nil {
		t.Fatal("非法 date 应 422")
	}
	if _, err := svc.CalendarMonth(context.Background(), "2026"); err == nil {
		t.Fatal("非法 month 应 422")
	}
	if _, err := svc.CalendarMonth(context.Background(), "202613"); err == nil {
		t.Fatal("13 月应 422")
	}
	if _, err := svc.CalendarMonth(context.Background(), "202602"); err != nil {
		t.Fatalf("nil store 也应可用: %v", err)
	}
}
