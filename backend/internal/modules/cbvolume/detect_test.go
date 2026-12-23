package cbvolume

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestDetectVolume(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	svc := NewService(store.New(db))
	svc.now = func() time.Time { return time.Date(2026, 1, 12, 10, 0, 0, 0, timeutil.CN) }

	universe := []map[string]any{
		{"code": "110001", "name": "转债甲", "market": 1, "stock_code": "600000", "stock_name": "甲股", "stock_market": 1},
		{"code": "123001", "name": "转债乙", "market": 0, "stock_code": "000001", "stock_name": "乙股", "stock_market": 0},
	}
	klineCalls := map[string]int{}
	klines := func(_ context.Context, symbol, _ string) ([]map[string]any, error) {
		klineCalls[symbol]++
		rows := make([]map[string]any, 0, 12)
		for i := 0; i < 12; i++ {
			amount := 5e7
			if i == 10 {
				amount = 2e8 // 基线 5e7 的 4 倍，且 ≥1 亿
			}
			rows = append(rows, map[string]any{
				"date":   time.Date(2025, 12, 25, 0, 0, 0, 0, timeutil.CN).AddDate(0, 0, i).Format(timeutil.DateLayout),
				"close":  10.0 + float64(i),
				"volume": 100.0,
				"amount": amount,
				"pct":    1.0,
			})
		}
		return rows, nil
	}
	quotes := func(context.Context, []string) (map[string]CBQuote, error) {
		return map[string]CBQuote{
			"110001": {Name: "转债甲", Time: "20260109150000"},
			"123001": {Name: "转债乙", Time: "20260109090000"}, // 退市占位时间
		}, nil
	}
	svc.WithSources(
		func(context.Context) ([]map[string]any, error) { return universe, nil },
		klines, quotes,
	)

	events, err := svc.DetectVolume(context.Background(), 45)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %v", events)
	}
	e := events[0]
	if e["code"] != "110001" || e["ratio"] != 4.0 || e["date"] != "20260104" {
		t.Fatalf("event = %v", e)
	}
	// 不活跃券不应抓日线。
	if klineCalls["sz123001"] != 0 || klineCalls["sh110001"] != 1 {
		t.Fatalf("klineCalls = %v", klineCalls)
	}

	// 落库 + 清理。
	if _, err := db.Exec(`INSERT INTO cb_volume_pool(date, code) VALUES('20240101','110001')`); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Rescan(context.Background(), 45)
	if err != nil {
		t.Fatal(err)
	}
	if res["detected"] != 1 || res["saved"] != 1 || res["pruned"] != 1 {
		t.Fatalf("rescan = %v", res)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cb_volume_pool`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("rows = %d（旧行应被清理）", n)
	}

	// 重复重扫幂等。
	if _, err := svc.Rescan(context.Background(), 45); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM cb_volume_pool`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("rows = %d", n)
	}
}

func TestDetectVolumeEmptyUniverse(t *testing.T) {
	svc := NewService(nil)
	svc.WithSources(
		func(context.Context) ([]map[string]any, error) { return nil, nil },
		func(context.Context, string, string) ([]map[string]any, error) { return nil, nil },
		nil,
	)
	if _, err := svc.DetectVolume(context.Background(), 45); err == nil {
		t.Fatal("空转债列表应报错，拒绝写空池")
	}
}
