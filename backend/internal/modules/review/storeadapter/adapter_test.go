package storeadapter

import (
	"context"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/modules/review"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestAdapter(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO limit_up_pool(date, code, name) VALUES('20260105','000001','平安银行')`,
		`INSERT INTO break_pool(date, code, name) VALUES('20260105','000002','炸板')`,
		`INSERT INTO limit_down_pool(date, code, name) VALUES('20260105','000003','跌停')`,
		`INSERT INTO market_amount(date, sh_amount, sz_amount, total_amount) VALUES('20260105', 50.5, 60.5, 111.0)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	repo := New(store.New(db))

	dates, err := repo.PoolDates(ctx)
	if err != nil || len(dates) != 1 || dates[0] != "20260105" {
		t.Fatalf("dates = %v err = %v", dates, err)
	}
	cases := []struct {
		kind review.PoolKind
		code string
	}{
		{review.PoolLimitUp, "000001"},
		{review.PoolBreak, "000002"},
		{review.PoolLimitDown, "000003"},
	}
	for _, tc := range cases {
		rows, err := repo.PoolRows(ctx, tc.kind, "20260105", "20260105")
		if err != nil || len(rows) != 1 || rows[0]["code"] != tc.code {
			t.Fatalf("%s rows = %v err = %v", tc.kind, rows, err)
		}
	}
	if _, err := repo.PoolRows(ctx, review.PoolKind("unknown"), "20260105", "20260105"); err == nil {
		t.Fatal("未知池类型应报错")
	}

	amounts, err := repo.MarketAmounts(ctx, "20260105", "20260105")
	if err != nil || amounts["20260105"].TotalAmount == nil || *amounts["20260105"].TotalAmount != 111.0 {
		t.Fatalf("amounts = %v err = %v", amounts, err)
	}
}
