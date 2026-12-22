package strategy

import (
	"context"
	"fmt"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestLimitUpPullbackSignal(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	dates := []string{"20260105", "20260106", "20260107", "20260108", "20260109", "20260112"}
	for _, d := range dates {
		if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES(?, '000099', '占位')`, d); err != nil {
			t.Fatal(err)
		}
	}
	// 第一天：A 涨停（成交额 3 亿、换手 5、首封 09:30、首板）。
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name, amount, turnover, consecutive, first_seal)
		VALUES('20260105', '600000', '甲', 300000000, 5, 1, '093000')`); err != nil {
		t.Fatal(err)
	}
	// 第三天制造「发酵」环境（≥35 家涨停）。
	for i := 0; i < 40; i++ {
		code := fmt.Sprintf("6001%02d", i)
		if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES('20260107', ?, '占位')`, code); err != nil {
			t.Fatal(err)
		}
	}

	// A 的日线：涨停日 10/1000，随后缩量回调。
	bars := []struct {
		date                   string
		open, high, low, close float64
		volume                 float64
	}{
		{"20260105", 10, 10, 9.3, 10, 1000},
		{"20260106", 9.8, 9.9, 9.5, 9.6, 500},
		{"20260107", 9.6, 9.7, 9.4, 9.5, 400},
		{"20260108", 9.5, 9.6, 9.4, 9.5, 400},
		{"20260109", 9.5, 9.6, 9.4, 9.5, 400},
		{"20260112", 9.5, 9.6, 9.4, 9.5, 400},
	}
	for _, b := range bars {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume)
			VALUES('600000', ?, ?, ?, ?, ?, ?)`, b.date, b.open, b.high, b.low, b.close, b.volume); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	signals, err := svc.RunStrategy(context.Background(), "limit-up-pullback",
		"20260105", "20260107", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 1 {
		t.Fatalf("signals = %d, want 1: %+v", len(signals), signals)
	}
	sig := signals[0]
	if sig.Date != "20260107" || sig.Code != "600000" {
		t.Fatalf("signal = %+v", sig)
	}
	if sig.Mode != "首板·缩量回调·企稳" {
		t.Fatalf("mode = %s", sig.Mode)
	}
	if sig.Score != 100 || !sig.Tradeable {
		t.Fatalf("score=%v tradeable=%v", sig.Score, sig.Tradeable)
	}
	if !containsStr(sig.MetaJSON, `"ref_date":"20260105"`) || !containsStr(sig.MetaJSON, `"env":"发酵"`) {
		t.Fatalf("meta = %s", sig.MetaJSON)
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		indexOfStr(s, sub) >= 0)
}

func indexOfStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
