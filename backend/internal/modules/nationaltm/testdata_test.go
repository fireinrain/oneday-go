package nationaltm

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestGenerateTestData(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	svc := NewService(store.New(db))
	svc.now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, timeutil.CN) }

	res, err := svc.GenerateTestData(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res["stock_count"] != 15 || res["fund_rows"] != 15 || res["mode"] != "test" {
		t.Fatalf("res = %v", res)
	}
	if res["shareholder_rows"].(int) <= 0 || res["kline_rows"].(int) <= 0 {
		t.Fatalf("res = %v", res)
	}

	check := func(query string, want int) {
		t.Helper()
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Fatalf("%s = %d, want %d", query, n, want)
		}
	}
	check(`SELECT COUNT(*) FROM nt_shareholders`, res["shareholder_rows"].(int))
	check(`SELECT COUNT(*) FROM nt_market_data`, res["kline_rows"].(int))
	check(`SELECT COUNT(*) FROM nt_stock_fundamentals`, 15)

	var analysis int
	if err := db.QueryRow(`SELECT COUNT(*) FROM nt_positions_analysis`).Scan(&analysis); err != nil {
		t.Fatal(err)
	}
	if analysis <= 0 {
		t.Fatal("分析结果为空")
	}

	// 幂等：再跑一次不会重复累积主键行。
	before := res["shareholder_rows"].(int)
	if _, err := svc.GenerateTestData(context.Background()); err != nil {
		t.Fatal(err)
	}
	check(`SELECT COUNT(*) FROM nt_shareholders`, before)
}
