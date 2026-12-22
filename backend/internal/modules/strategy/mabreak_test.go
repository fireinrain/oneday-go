package strategy

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestMABreakSignal(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	const n = 30
	dates := make([]string, n)
	for i := 0; i < n; i++ {
		dates[i] = time.Date(2026, 1, 1, 0, 0, 0, 0, timeutil.CN).AddDate(0, 0, i).Format(timeutil.DateLayout)
	}
	// 每天一条占位涨停记录，建立 trading_dates。
	for _, d := range dates {
		if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES(?, '000099', '占位')`, d); err != nil {
			t.Fatal(err)
		}
	}
	upDay := dates[26]
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES(?, '600000', '甲')`, upDay); err != nil {
		t.Fatal(err)
	}

	for i, d := range dates {
		open, closePx, volume := 10.0, 10.0, 100.0
		switch i {
		case 25:
			closePx = 9.0
		case 26:
			closePx, volume = 11.0, 400.0
		case 27:
			open, closePx, volume = 11.0, 11.2, 50.0
		case 28:
			closePx = 11.3
		case 29:
			closePx = 11.4
		}
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume)
			VALUES('600000', ?, ?, ?, ?, ?, ?)`, d, open, closePx, open, closePx, volume); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	signals, err := svc.RunStrategy(context.Background(), "ma-break", dates[0], dates[n-1], nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 1 {
		t.Fatalf("signals = %d, want 1", len(signals))
	}
	sig := signals[0]
	if sig.Code != "600000" || sig.Date != dates[27] || sig.Mode != maModeStrong {
		t.Fatalf("signal = %+v", sig)
	}
	if sig.Score != 72 || sig.Price != 11.2 || !sig.Tradeable {
		t.Fatalf("signal = %+v", sig)
	}
	if !strings.Contains(sig.MetaJSON, `"break_date":"`+upDay+`"`) || !strings.Contains(sig.MetaJSON, `"pull_days":1`) {
		t.Fatalf("meta = %s", sig.MetaJSON)
	}

	if _, err := svc.RunStrategy(context.Background(), "nope", dates[0], dates[n-1], nil); err == nil {
		t.Fatal("未知策略应报错")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 400 {
		t.Fatalf("err = %v", err)
	}
}
