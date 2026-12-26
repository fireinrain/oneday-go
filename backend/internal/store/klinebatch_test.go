package store

import (
	"context"
	"testing"
)

func seedKlines(t *testing.T, s *Store) {
	t.Helper()
	rows := []map[string]any{
		{"code": "000001", "date": "20260105", "open": 10.0, "close": 11.0, "high": 11.5, "low": 9.8, "volume": 100.0, "amount": 1100.0},
		{"code": "000001", "date": "20260106", "open": 11.2, "close": 12.0, "high": 12.5, "low": 11.0, "volume": 120.0, "amount": 1400.0},
		{"code": "000002", "date": "20260105", "open": 5.0, "close": 5.5, "high": 5.6, "low": 4.9, "volume": 50.0, "amount": 260.0},
		{"code": "000002", "date": "20260107", "open": 5.6, "close": 6.0, "high": 6.1, "low": 5.5, "volume": 60.0, "amount": 350.0},
	}
	if n, err := s.SaveDailyKline(context.Background(), rows); err != nil || n != len(rows) {
		t.Fatalf("SaveDailyKline = %d, %v", n, err)
	}
}

func TestKlineBatchQueries(t *testing.T) {
	s, _ := newTestStore(t)
	seedKlines(t, s)
	ctx := context.Background()

	got, err := s.KlineCloseAndNext(ctx, []string{"000001", "000002", "000003"}, "20260105")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("KlineCloseAndNext len = %d", len(got))
	}
	a := got["000001"]
	if a.Close == nil || *a.Close != 11.0 || a.NextDate == nil || *a.NextDate != "20260106" ||
		a.NextOpen == nil || *a.NextOpen != 11.2 {
		t.Fatalf("000001 = %+v", a)
	}
	b := got["000002"]
	if b.Close == nil || *b.Close != 5.5 || b.NextDate == nil || *b.NextDate != "20260107" ||
		b.NextOpen == nil || *b.NextOpen != 5.6 {
		t.Fatalf("000002 = %+v（应跳过停牌日取下一根真实日线）", b)
	}

	d, err := s.KlineMaxDate(ctx, "000001")
	if err != nil || d != "20260106" {
		t.Fatalf("KlineMaxDate = %q, %v", d, err)
	}
	if d, err := s.KlineMaxDate(ctx, "999999"); err != nil || d != "" {
		t.Fatalf("无数据 KlineMaxDate = %q, %v", d, err)
	}

	recent, err := s.KlineRecent(ctx, "000001", 1)
	if err != nil || len(recent) != 1 || recent[0]["date"] != "20260106" {
		t.Fatalf("KlineRecent(1) = %v, %v", recent, err)
	}

	latest, err := s.LatestKlineMany(ctx, []string{"000001", "000002", "000003"})
	if err != nil {
		t.Fatal(err)
	}
	if len(latest) != 2 || latest["000001"]["close"] != 12.0 || latest["000002"]["date"] != "20260107" {
		t.Fatalf("LatestKlineMany = %v", latest)
	}
}

// TestSaveDailyKlineUpsert 确认重写后的批量写入仍是 (code,date) 幂等 upsert。
func TestSaveDailyKlineUpsert(t *testing.T) {
	s, _ := newTestStore(t)
	seedKlines(t, s)
	ctx := context.Background()

	rows := []map[string]any{
		{"code": "000001", "date": "20260106", "open": 11.2, "close": 13.0, "high": 13.5, "low": 11.0, "volume": 130.0, "amount": 1500.0},
		{"code": "000003", "date": "20260106", "open": 1.0, "close": 1.1, "high": 1.1, "low": 1.0, "volume": 10.0, "amount": 11.0},
	}
	if n, err := s.SaveDailyKline(ctx, rows); err != nil || n != 2 {
		t.Fatalf("SaveDailyKline = %d, %v", n, err)
	}
	d, err := s.KlineMaxDate(ctx, "000001")
	if err != nil || d != "20260106" {
		t.Fatalf("max date = %q, %v", d, err)
	}
	recent, err := s.KlineRecent(ctx, "000001", 2)
	if err != nil || len(recent) != 2 || recent[1]["close"] != 13.0 {
		t.Fatalf("upsert 后最新收盘应为 13.0: %v, %v", recent, err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM daily_kline WHERE code='000001'`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("重写应保持幂等: count=%d err=%v", count, err)
	}
}

// TestNextOpenDaysMapMatchesPerDate 确认批量推导与逐日调用 NextOpenDays 完全一致。
func TestNextOpenDaysMapMatchesPerDate(t *testing.T) {
	s, db := newTestStore(t)
	seed(t, db)
	ctx := context.Background()
	dates := []string{"20260102", "20260105", "20260106", "20260108", "20260109"}

	got, err := s.NextOpenDaysMap(ctx, dates)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dates {
		nxt, err := s.NextOpenDays(ctx, d, 1)
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		if len(nxt) > 0 {
			want = nxt[0]
		}
		if got[d] != want {
			t.Errorf("NextOpenDaysMap[%s] = %q, 逐日调用 = %q", d, got[d], want)
		}
	}
	if got["20260105"] != "20260106" || got["20260106"] != "20260108" {
		t.Fatalf("got = %v", got)
	}
}
