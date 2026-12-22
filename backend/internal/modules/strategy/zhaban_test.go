package strategy

import (
	"context"
	"fmt"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestPrevBoards(t *testing.T) {
	luCodesD := map[string]map[string]bool{
		"d1": {"A": true},
		"d2": {"A": true},
		"d3": {},
	}
	allIdx := map[string]int{"d1": 0, "d2": 1, "d3": 2}
	allDates := []string{"d1", "d2", "d3"}

	if got := prevBoards("A", "d3", luCodesD, allIdx, allDates); got != 2 {
		t.Errorf("prevBoards(A,d3) = %d, want 2", got)
	}
	if got := prevBoards("A", "d2", luCodesD, allIdx, allDates); got != 1 {
		t.Errorf("prevBoards(A,d2) = %d, want 1", got)
	}
	if got := prevBoards("B", "d3", luCodesD, allIdx, allDates); got != 0 {
		t.Errorf("prevBoards(B,d3) = %d, want 0", got)
	}
	if got := prevBoards("A", "d9", luCodesD, allIdx, allDates); got != 0 {
		t.Errorf("未知日期 = %d, want 0", got)
	}
}

func TestZhabanDipBuySignal(t *testing.T) {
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
	// 第三天：40 家涨停（发酵），其中 2 家属于「银行」提供板块共振。
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name, industry) VALUES
		('20260107','600010','银行甲','银行'), ('20260107','600011','银行乙','银行')`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 38; i++ {
		code := fmt.Sprintf("6002%02d", i)
		if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name, industry) VALUES('20260107', ?, '占位', '其他')`, code); err != nil {
			t.Fatal(err)
		}
	}
	// 炸板票：第三天，早封、单次炸板、换手 10%、成交额 3 亿、收盘 +8%。
	if _, err := db.Exec(`INSERT INTO break_pool(date, code, name, industry, pct, turnover, amount, break_count, first_seal, price)
		VALUES('20260107','600000','甲','银行',8,10,300000000,1,'093500',10)`); err != nil {
		t.Fatal(err)
	}

	bars := []struct {
		date                   string
		open, high, low, close float64
		volume, amount         float64
	}{
		{"20260105", 9.9, 10.2, 9.8, 10, 1000, 10000},
		{"20260106", 9.9, 10.2, 9.8, 10, 1000, 10000},
		{"20260107", 9.9, 10.5, 9.8, 10.3, 1000, 10000},
		{"20260108", 9.9, 10.2, 9.8, 10, 1000, 10000},
		{"20260109", 9.9, 10.2, 9.8, 10, 1000, 10000},
		{"20260112", 9.9, 10.2, 9.8, 10, 1000, 10000},
	}
	// 更早的历史 K 线，保证信号日下标 >= 5（真实库里本来就有）。
	for _, d := range []string{"20251218", "20251219", "20251222", "20251223", "20251224", "20251225", "20251226", "20251229", "20251230", "20251231"} {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume, amount)
			VALUES('600000', ?, 9.9, 10.2, 9.8, 10, 1000, 10000)`, d); err != nil {
			t.Fatal(err)
		}
	}
	for _, b := range bars {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume, amount)
			VALUES('600000', ?, ?, ?, ?, ?, ?, ?)`, b.date, b.open, b.high, b.low, b.close, b.volume, b.amount); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	signals, err := svc.RunStrategy(context.Background(), "zhaban-dip-buy", "20260107", "20260107", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 1 {
		t.Fatalf("signals = %d, want 1: %+v", len(signals), signals)
	}
	sig := signals[0]
	if sig.Code != "600000" || sig.Date != "20260107" {
		t.Fatalf("signal = %+v", sig)
	}
	if sig.Mode != "首板·炸板低吸" || sig.Score != 100 || !sig.Tradeable {
		t.Fatalf("mode=%s score=%v tradeable=%v", sig.Mode, sig.Score, sig.Tradeable)
	}
	for _, want := range []string{`"attempt":1`, `"peer_zt":2`, `"above_vwap":true`, `"env":"发酵"`} {
		if !containsStr(sig.MetaJSON, want) {
			t.Errorf("meta 缺少 %s: %s", want, sig.MetaJSON)
		}
	}
}
