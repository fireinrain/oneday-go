package store

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newTestStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return New(db), db
}

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	stmts := []string{
		`INSERT INTO limit_up_pool(date, code) VALUES
			('20260105','000001'), ('20260105','600000'), ('20260106','000001')`,
		`INSERT INTO trade_calendar(cal_date, is_open) VALUES
			('20260105',1), ('20260106',1), ('20260107',0), ('20260108',1),
			('20260112',1), ('20260113',1)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
}

func TestPoolDates(t *testing.T) {
	s, db := newTestStore(t)
	seed(t, db)

	got, err := s.PoolDates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "20260105" || got[1] != "20260106" {
		t.Fatalf("PoolDates = %v", got)
	}
}

func TestTradeCalendarQueries(t *testing.T) {
	s, db := newTestStore(t)
	seed(t, db)
	ctx := context.Background()

	if v, err := s.IsTradingDay(ctx, "20260105"); err != nil || v == nil || !*v {
		t.Fatalf("20260105 open = %v, %v", v, err)
	}
	if v, err := s.IsTradingDay(ctx, "20260107"); err != nil || v == nil || *v {
		t.Fatalf("20260107 closed = %v, %v", v, err)
	}
	if v, err := s.IsTradingDay(ctx, "20260109"); err != nil || v == nil || *v {
		t.Fatalf("已收录年份的缺失日期应返回休市 false: %v, %v", v, err)
	}
	if v, err := s.IsTradingDay(ctx, "20270104"); err != nil || v != nil {
		t.Fatalf("整年未收录应返回 nil: %v, %v", v, err)
	}

	days, err := s.TradingDaysBetween(ctx, "20260104", "20260109")
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 3 || days[0] != "20260105" || days[2] != "20260108" {
		t.Fatalf("TradingDaysBetween = %v", days)
	}

	if d, _ := s.PrevTradingDay(ctx, "20260108"); d != "20260106" {
		t.Fatalf("PrevTradingDay = %q", d)
	}

	recent, err := s.RecentTradingDays(ctx, "20260108", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 2 || recent[0] != "20260108" || recent[1] != "20260106" {
		t.Fatalf("RecentTradingDays = %v", recent)
	}

	next, err := s.NextOpenDays(ctx, "20260108", 2)
	if err != nil || len(next) != 2 || next[0] != "20260112" || next[1] != "20260113" {
		t.Fatalf("NextOpenDays 应跨过缺失的休市日 = %v, %v", next, err)
	}
	nextMap, err := s.NextOpenDaysMap(ctx, []string{"20260108", "20260106"})
	if err != nil || nextMap["20260108"] != "20260112" || nextMap["20260106"] != "20260108" {
		t.Fatalf("NextOpenDaysMap = %v, %v", nextMap, err)
	}
}

func TestHolidayLengthUsesCoveredYearClosedDays(t *testing.T) {
	s, db := newTestStore(t)
	seed(t, db)
	ctx := context.Background()
	n, err := s.HolidayLengthWithin(ctx, 5, "20260105")
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("20260107 休市应识别为 1 天，实际 %d", n)
	}
}

func TestMeta(t *testing.T) {
	s, _ := newTestStore(t)
	ctx := context.Background()

	if _, ok, err := s.GetMeta(ctx, "missing"); err != nil || ok {
		t.Fatalf("missing meta: ok=%v err=%v", ok, err)
	}
	if err := s.SetMeta(ctx, "k", "v1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMeta(ctx, "k", "v2"); err != nil { // upsert
		t.Fatal(err)
	}
	if v, ok, _ := s.GetMeta(ctx, "k"); !ok || v != "v2" {
		t.Fatalf("meta = %q, %v", v, ok)
	}

	s.now = func() time.Time { return time.Date(2026, 1, 5, 12, 0, 0, 0, timeutil.CN) }
	if err := s.SetFetchMeta(ctx, "20260105", "daily"); err != nil {
		t.Fatal(err)
	}
	v, ok, err := s.GetFetchMeta(ctx, "20260105", "daily")
	if err != nil || !ok || v != "2026-01-05T12:00:00" {
		t.Fatalf("fetch meta = %q, %v, %v", v, ok, err)
	}
	if FetchMetaKey("daily", "20260105") != "fetch:daily:20260105" {
		t.Fatal("fetch meta key 格式必须与旧系统一致")
	}
}

func TestYesterdayZTPerf(t *testing.T) {
	s, db := newTestStore(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO yesterday_zt_perf(date, code, change_pct, open_ratio, amplitude) VALUES
		('20260105','B',-6.0,-1.0,4.0),
		('20260105','A',5.0,1.0,10.0),
		('20260106','A',10.0,2.0,8.0)`); err != nil {
		t.Fatal(err)
	}

	stats, err := s.YesterdayZTPerfStats(ctx, 60)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 2 || stats[0]["date"] != "20260105" || stats[1]["date"] != "20260106" {
		t.Fatalf("stats order = %v", stats)
	}
	d1 := stats[0]
	if d1["n"] != int64(2) || d1["red_pct"] != 50.0 || d1["promote_pct"] != 0.0 ||
		d1["gap_pct"] != 50.0 || d1["big_loss"] != int64(1) {
		t.Fatalf("20260105 = %+v", d1)
	}
	if stats[1]["red_pct"] != 100.0 || stats[1]["promote_pct"] != 100.0 {
		t.Fatalf("20260106 = %+v", stats[1])
	}

	items, err := s.GetYesterdayZTPerf(ctx, "20260105")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0]["code"] != "A" || items[1]["code"] != "B" {
		t.Fatalf("detail = %v", items)
	}
}

func TestConvertColumnValue(t *testing.T) {
	cases := []struct {
		in     any
		dbType string
		want   any
	}{
		{[]byte("5"), "INT", int64(5)},
		{[]byte("7.584"), "DOUBLE", 7.584},
		{[]byte("航天发展"), "VARCHAR", "航天发展"},
		{[]byte("20261204"), "DATE", "20261204"},
		{nil, "INT", nil},
		{int64(3), "INT", int64(3)},
		{[]byte("bad"), "INT", "bad"},
	}
	for _, tc := range cases {
		if got := convertColumnValue(tc.in, tc.dbType); got != tc.want {
			t.Errorf("convertColumnValue(%v, %s) = %#v, want %#v", tc.in, tc.dbType, got, tc.want)
		}
	}
}
