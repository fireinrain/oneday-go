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

func TestSyncAllAndIncremental(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO stock_list(code, name) VALUES('600000','浦发银行')`); err != nil {
		t.Fatal(err)
	}

	fp := func(v float64) *float64 { return &v }
	svc := NewService(store.New(db)).
		WithHolderFetcher(func(context.Context, string) ([]map[string]any, error) {
			return []map[string]any{{
				"HOLDER_NAME": "中央汇金", "END_DATE": "20260105", "HOLD_NUM": 100,
				"HOLD_RATIO": 1.5, "_report_type": "TOP10",
			}}, nil
		}).
		WithKlineFetcher(func(context.Context, string, string, string) ([]KlineBar, error) {
			bars := make([]KlineBar, 0, 100)
			for i := 0; i < 100; i++ {
				d := time.Date(2025, 10, 1, 0, 0, 0, 0, timeutil.CN).AddDate(0, 0, i)
				bars = append(bars, KlineBar{
					Date: d.Format(timeutil.DateLayout), Open: 11, High: 12, Low: 10.5,
					Close: 12, Volume: 1e4, Amount: 1e7,
				})
			}
			return bars, nil
		}).
		WithSpotFetcher(func(context.Context, []string) (map[string]SpotQuote, error) {
			return map[string]SpotQuote{"600000": {Price: fp(12), TotalMV: fp(1e10)}}, nil
		})
	svc.now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, timeutil.CN) }

	res, err := svc.SyncAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res["target_codes"] != 1 || res["nt_hit"] != 1 || res["kline_ok"] != 1 || res["fund_ok"] != 1 {
		t.Fatalf("sync = %v", res)
	}

	count := func(query string) int {
		t.Helper()
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT COUNT(*) FROM nt_shareholders`); n != 1 {
		t.Fatalf("shareholders = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM nt_market_data`); n != 100 {
		t.Fatalf("market data = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM nt_stock_fundamentals`); n != 1 {
		t.Fatalf("fundamentals = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM nt_positions_analysis`); n == 0 {
		t.Fatal("分析结果为空")
	}

	inc, err := svc.SyncIncremental(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if inc["total_codes"] != 1 || inc["kline_ok"] != 1 || inc["fund_ok"] != 1 {
		t.Fatalf("incremental = %v", inc)
	}
}

func TestSyncIncrementalWithoutHoldings(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	svc := NewService(store.New(db))
	res, err := svc.SyncIncremental(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res["skipped"] != true {
		t.Fatalf("res = %v", res)
	}
}
