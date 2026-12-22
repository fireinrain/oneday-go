package strategy

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestTrendResonanceUptrend(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	const n = 260
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	dates := make([]string, n)
	for i := 0; i < n; i++ {
		dates[i] = start.AddDate(0, 0, i).Format("20060102")
		// 占位涨停行：让 trading_dates 覆盖完整历史。
		if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES(?, '000099', '占位')`, dates[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO stock_list(code, name) VALUES('600000','趋势股')`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		closePx := 100 + float64(i)*0.2
		vol := 1000.0
		if i == n-1 {
			vol = 1500
		}
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume, amount)
			VALUES('600000', ?, ?, ?, ?, ?, ?, 200000000)`,
			dates[i], closePx-0.5, closePx+0.4, closePx-0.6, closePx, vol); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	last := dates[n-1]
	signals, err := svc.RunStrategy(context.Background(), "trend-resonance", last, last, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 1 {
		t.Fatalf("signals = %d, want 1: %+v", len(signals), signals)
	}
	sig := signals[0]
	if sig.Code != "600000" || sig.Name != "趋势股" {
		t.Fatalf("signal = %+v", sig)
	}
	if sig.Mode != "回踩20均线企稳" {
		t.Fatalf("mode = %s", sig.Mode)
	}
	if sig.Score != 95 {
		t.Fatalf("score = %v, want 95", sig.Score)
	}
}
