package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newTestHandler(t *testing.T, withCache bool) *echo.Echo {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	seed(t, db)

	var c *cache.Cache
	if withCache {
		mr := miniredis.RunT(t)
		cfg := cache.DefaultConfig()
		cfg.Addr = mr.Addr()
		c = cache.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		t.Cleanup(func() { c.Close() })
	}

	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), NewHandler(store.New(db), c))
	return e
}

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES
		('20260105',1), ('20260106',1), ('20260107',0), ('20260108',1), ('20260112',0)`); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, e *echo.Echo, path string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s decode: %v (%s)", path, err, rec.Body.String())
	}
	return rec.Code, body
}

func TestTradingDay(t *testing.T) {
	e := newTestHandler(t, false)

	cases := []struct {
		path string
		want bool
	}{
		{"/api/trading-day?date=20260105", true},
		{"/api/trading-day?date=20260107", false},
		{"/api/trading-day?date=20260109", false}, // 已收录年份无记录即休市（不能按周五近似）
		{"/api/trading-day?date=20260110", false},
		{"/api/trading-day?date=20270104", true},  // 整年未收录：周一按工作日近似
		{"/api/trading-day?date=20270102", false}, // 整年未收录：周六
	}
	for _, tc := range cases {
		code, body := get(t, e, tc.path)
		if code != http.StatusOK {
			t.Fatalf("%s status = %d", tc.path, code)
		}
		data := body["data"].(map[string]any)
		if data["is_trading_day"] != tc.want {
			t.Errorf("%s is_trading_day = %v, want %v", tc.path, data["is_trading_day"], tc.want)
		}
	}
}

func TestTradingDayInvalid(t *testing.T) {
	e := newTestHandler(t, false)
	if code, _ := get(t, e, "/api/trading-day?date=2026-01-05"); code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
}

func TestTradeCalendar(t *testing.T) {
	e := newTestHandler(t, false)
	code, body := get(t, e, "/api/trade-calendar?year=2026")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	data := body["data"].(map[string]any)
	if data["count"].(float64) != 3 {
		t.Fatalf("count = %v, want 3", data["count"])
	}
	days := data["trading_days"].([]any)
	if len(days) != 3 || days[0] != "20260105" || days[2] != "20260108" {
		t.Fatalf("trading_days = %v", days)
	}
}

func TestTradeCalendarCached(t *testing.T) {
	e := newTestHandler(t, true)
	code, body := get(t, e, "/api/trade-calendar?year=2026")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	data := body["data"].(map[string]any)
	// 缓存往返后数组变为 []any、数字为 float64，但内容必须一致。
	if data["count"].(float64) != 3 {
		t.Fatalf("count = %v", data["count"])
	}
	if code2, body2 := get(t, e, "/api/trade-calendar?year=2026"); code2 != http.StatusOK ||
		body2["data"].(map[string]any)["count"].(float64) != 3 {
		t.Fatalf("cached response mismatch: %d %v", code2, body2)
	}
}

func TestEnsureYearFetchesOnce(t *testing.T) {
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

	calls := 0
	h := NewHandler(st, nil).WithCalendarFetcher(func(context.Context) ([]string, error) {
		calls++
		return []string{"20260105", "20260106"}, nil
	})

	h.ensureYear(ctx, 2026)
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
	days, err := st.CalendarYear(ctx, 2026)
	if err != nil || len(days) != 2 {
		t.Fatalf("days = %v, %v", days, err)
	}

	// 已有该年日历 → 不再抓取。
	h.ensureYear(ctx, 2026)
	if calls != 1 {
		t.Fatalf("重复抓取: calls = %d", calls)
	}

	// 抓取失败 → 不写入，也不报错。
	h2 := NewHandler(st, nil).WithCalendarFetcher(func(context.Context) ([]string, error) {
		return nil, errors.New("upstream down")
	})
	h2.ensureYear(ctx, 2027)
	if exists, _ := st.CalendarYearExists(ctx, 2027); exists {
		t.Fatal("失败时不应写入")
	}
}

func TestUntilEndOfDayCN(t *testing.T) {
	cases := []struct {
		now  time.Time
		want time.Duration
	}{
		{time.Date(2026, 12, 28, 23, 30, 0, 0, timeutil.CN), 30 * time.Minute},
		{time.Date(2026, 12, 28, 0, 0, 0, 0, timeutil.CN), 24 * time.Hour},
		{time.Date(2026, 12, 28, 12, 15, 30, 0, timeutil.CN), 11*time.Hour + 44*time.Minute + 30*time.Second},
	}
	for _, tc := range cases {
		if got := untilEndOfDayCN(tc.now); got != tc.want {
			t.Errorf("untilEndOfDayCN(%s) = %s, want %s", tc.now, got, tc.want)
		}
	}
}

func TestTradingDayCachedWithinDay(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	seed(t, db)

	mr := miniredis.RunT(t)
	cfg := cache.DefaultConfig()
	cfg.Addr = mr.Addr()
	c := cache.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { c.Close() })

	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), NewHandler(store.New(db), c))

	code, body := get(t, e, "/api/trading-day?date=20260105")
	if code != http.StatusOK || body["data"].(map[string]any)["is_trading_day"] != true {
		t.Fatalf("first response = %d %v", code, body)
	}

	// 当天缓存应命中：即使底层日历随后变化，也不再回源。
	if _, err := db.Exec(`UPDATE trade_calendar SET is_open = 0 WHERE cal_date = '20260105'`); err != nil {
		t.Fatal(err)
	}
	code, body = get(t, e, "/api/trading-day?date=20260105")
	if code != http.StatusOK || body["data"].(map[string]any)["is_trading_day"] != true {
		t.Fatalf("cached response = %d %v", code, body)
	}
}
