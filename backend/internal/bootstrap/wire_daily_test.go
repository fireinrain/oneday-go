package bootstrap

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newDailyTestDB(t *testing.T) (*sql.DB, *store.Store) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return db, store.New(db)
}

func TestCatchUpRecentPools(t *testing.T) {
	ctx := context.Background()
	db, st := newDailyTestDB(t)
	for _, d := range []string{"20260106", "20260107", "20260108", "20260109"} {
		if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES(?, 1)`, d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES('20260107','600000','甲')`); err != nil {
		t.Fatal(err)
	}

	var fetched []string
	d := &dailyDeps{
		in: &infra{store: st, log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		poolFetch: func(_ context.Context, date string) (map[string]any, error) {
			fetched = append(fetched, date)
			return map[string]any{}, nil
		},
	}
	d.catchUpRecentPools(ctx, "20260109", 10, d.in.log)

	// 20260107 已有池；20260106、20260108 缺失；20260109 是今天由主步骤处理。
	// RecentTradingDays 返回新 → 旧，所以顺序为 20260108、20260106。
	if len(fetched) != 2 || fetched[0] != "20260108" || fetched[1] != "20260106" {
		t.Fatalf("fetched = %v", fetched)
	}
}

func TestRelatedCodes(t *testing.T) {
	ctx := context.Background()
	db, st := newDailyTestDB(t)
	today := "20260109"
	stmts := []string{
		`INSERT INTO limit_up_pool(date, code, name) VALUES('20260109','600000','甲')`,
		`INSERT INTO break_pool(date, code, name) VALUES('20260109','000001','乙')`,
		`INSERT INTO market_snapshot(date, code, name) VALUES('20260109','300001','丙')`,
		`INSERT INTO track_pool(code, zt_date) VALUES('600000','20260109')`,
		`INSERT INTO portfolio(id, name, capital, cash, status) VALUES(1,'p',10000,10000,'active')`,
		`INSERT INTO portfolio_position(portfolio_id, code, name, kind, shares, avg_cost)
			VALUES(1, '600001', '丁', 'stock', 100, 10)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	d := &dailyDeps{in: &infra{store: st, log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	codes := d.relatedCodes(ctx, today)
	want := []string{"000001", "300001", "600000", "600001"}
	if len(codes) != len(want) {
		t.Fatalf("codes = %v, want %v", codes, want)
	}
	for i := range want {
		if codes[i] != want[i] {
			t.Fatalf("codes = %v, want %v", codes, want)
		}
	}
}

func TestShiftDateStr(t *testing.T) {
	if got := shiftDateStr("20260110", -400); got != "20241206" {
		t.Fatalf("shiftDateStr = %s", got)
	}
	if got := shiftDateStr("bad", -1); got != "bad" {
		t.Fatalf("shiftDateStr = %s", got)
	}
}
