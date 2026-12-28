package strategy

import (
	"context"
	"math"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestAdjustedStoreKlineSeries(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code,date,open,high,low,close,volume,amount) VALUES
		('603596','20261109',27.5,28,27,27.11,1000,27110),
		('603596','20261110',19.23,20,19,19.53,1420,27732)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO adjust_factor(code,date,songzhuangu,qfq_mul,qfq_add,source)
		VALUES('603596','20261110',4.2,0.7042253521126761,0,'test')`); err != nil {
		t.Fatal(err)
	}
	st := newAdjustedStore(store.New(db))
	out, err := st.KlineSeriesMany(ctx, []string{"603596"}, "20261101", "20261110")
	if err != nil {
		t.Fatal(err)
	}
	rows := out["603596"]
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if got := dbval.OrZero(dbval.Float(rows[0], "close")); math.Abs(got-19.091549) > 1e-4 {
		t.Fatalf("qfq close = %.6f", got)
	}
	if got := dbval.OrZero(dbval.Float(rows[0], "vwap")); math.Abs(got-19.091549) > 1e-4 {
		t.Fatalf("qfq vwap = %.6f", got)
	}
	if got := dbval.OrZero(dbval.Float(rows[1], "close")); math.Abs(got-19.53) > 1e-6 {
		t.Fatalf("latest close = %.6f", got)
	}
	// 真实单日涨跌幅：19.53 / 19.091549 - 1 = 2.297%，不是除权缺口。
	if got := dbval.OrZero(dbval.Float(rows[1], "day_pct")); math.Abs(got-2.297) > 0.002 {
		t.Fatalf("day_pct = %.3f", got)
	}
}
