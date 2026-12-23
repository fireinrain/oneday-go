package klinefill

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

type fakeRange struct {
	bars  []marketdata.DailyBar
	calls int
}

func (f *fakeRange) DailyKlineRange(context.Context, string, string, string) ([]marketdata.DailyBar, error) {
	f.calls++
	return f.bars, nil
}

func TestEnsure(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	st := store.New(db)
	ctx := context.Background()

	src := &fakeRange{bars: []marketdata.DailyBar{{
		Code: "600000", Time: time.Date(2026, 1, 6, 0, 0, 0, 0, timeutil.CN),
		Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 100, Amount: 1000,
	}}}
	ens := New(st, src)
	if err := ens.Ensure(ctx, "600000", "20260101", "20260106"); err != nil {
		t.Fatal(err)
	}
	if src.calls != 1 {
		t.Fatalf("calls = %d", src.calls)
	}
	rows, _ := st.KlineRange(ctx, "600000", "20260101", "20260106")
	if len(rows) != 1 || rows[0]["close"] != 10.5 {
		t.Fatalf("rows = %v", rows)
	}

	// 已覆盖 end → 不再请求。
	if err := ens.Ensure(ctx, "600000", "20260101", "20260106"); err != nil {
		t.Fatal(err)
	}
	if src.calls != 1 {
		t.Fatalf("重复抓取: calls = %d", src.calls)
	}

	// 未配置数据源 → 明确错误。
	if err := New(st, nil).Ensure(ctx, "600000", "20260101", "20260106"); err == nil {
		t.Fatal("应返回数据源未配置错误")
	}
}
