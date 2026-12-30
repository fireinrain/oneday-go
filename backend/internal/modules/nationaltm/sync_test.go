package nationaltm

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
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
				"HOLDER_NAME": "中央汇金", "END_DATE": "2026-01-05 00:00:00", "HOLD_NUM": 1000000,
				"HOLD_RATIO": 1.5, "HOLD_NUM_CHANGE": 500000, "_report_type": "TOP10_FLOAT",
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
			return map[string]SpotQuote{"600000": {
				Price: fp(12), TotalMV: fp(1e10), PE: fp(23.01), PB: fp(6.97),
			}}, nil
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
	// 股东数据标准化：日期 YYYYMMDD、持股/变动为万股、公告日沿用报告期、防重键字段一致。
	var (
		endDate, annDate, holder string
		holdAmount, chgAmount    float64
		reportType               string
	)
	if err := db.QueryRow(`SELECT end_date, ann_date, report_type, holder_name, hold_amount, chg_amount
		FROM nt_shareholders WHERE ts_code='600000'`).Scan(
		&endDate, &annDate, &reportType, &holder, &holdAmount, &chgAmount); err != nil {
		t.Fatal(err)
	}
	if endDate != "20260105" || annDate != "20260105" || reportType != "TOP10_FLOAT" ||
		holder != "中央汇金" || holdAmount != 100 || chgAmount != 50 {
		t.Fatalf("shareholder = %s %s %s %s %v %v",
			endDate, annDate, reportType, holder, holdAmount, chgAmount)
	}
	if n := count(`SELECT COUNT(*) FROM nt_market_data`); n != 100 {
		t.Fatalf("market data = %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM nt_stock_fundamentals`); n != 1 {
		t.Fatalf("fundamentals = %d", n)
	}
	var peTTM, pb *float64
	if err := db.QueryRow(`SELECT pe_ttm, pb FROM nt_stock_fundamentals WHERE ts_code='600000'`).Scan(&peTTM, &pb); err != nil {
		t.Fatal(err)
	}
	if peTTM == nil || *peTTM != 23.01 || pb == nil || *pb != 6.97 {
		t.Fatalf("基本面 PE/PB = %v/%v, want 23.01/6.97", peTTM, pb)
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
