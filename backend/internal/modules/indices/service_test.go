package indices

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

type fakeSource struct {
	minute    map[string]*MinuteData
	kline     map[string][]KlineRow
	minuteErr error
	klineErr  error
}

func (f *fakeSource) Minute(_ context.Context, symbol string) (*MinuteData, error) {
	if f.minuteErr != nil {
		return nil, f.minuteErr
	}
	if d, ok := f.minute[symbol]; ok {
		return d, nil
	}
	return nil, errors.New("no data")
}

func (f *fakeSource) Kline(_ context.Context, symbol string, _ int) ([]KlineRow, error) {
	if f.klineErr != nil {
		return nil, f.klineErr
	}
	return f.kline[symbol], nil
}

func f(v float64) *float64 { return &v }

func TestMarketStatus(t *testing.T) {
	at := func(h, m int, wd time.Weekday) time.Time {
		d := time.Date(2026, 1, 5, h, m, 0, 0, timeutil.CN)
		return d.AddDate(0, 0, int(wd-d.Weekday()))
	}
	cases := []struct {
		name string
		t    time.Time
		want string
	}{
		{"盘前", at(9, 0, time.Monday), "closed"},
		{"开盘", at(9, 20, time.Monday), "open"},
		{"午休", at(12, 0, time.Monday), "lunch"},
		{"下午", at(14, 0, time.Monday), "open"},
		{"收盘后", at(15, 30, time.Monday), "closed"},
		{"周末", at(10, 0, time.Saturday), "closed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := marketStatus(tc.t); got != tc.want {
				t.Fatalf("marketStatus = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMinuteAggregatesAndSkipsFailures(t *testing.T) {
	src := &fakeSource{minute: map[string]*MinuteData{
		"sh000001": {Price: f(3120), PrevClose: f(3100), Rows: []MinuteRow{{Time: "09:30", Price: f(3101)}, {Time: "09:31", Price: f(3120)}}},
		"sz399001": {Price: f(10000), PrevClose: f(10100), Rows: []MinuteRow{{Time: "09:30", Price: f(10050)}}},
	}}
	svc := NewService(src)
	svc.now = func() time.Time { return time.Date(2026, 1, 5, 10, 0, 0, 0, timeutil.CN) }

	out, err := svc.Minute(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out["market_status"] != "open" || out["date"] != "2026-01-05" {
		t.Fatalf("meta = %v", out)
	}
	items := out["items"].([]map[string]any)
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2（失败的指数应跳过）", len(items))
	}
	first := items[0]
	if *first["pct"].(*float64) != 0.65 { // (3120-3100)/3100 = 0.645 → 0.65
		t.Errorf("pct = %v", *first["pct"].(*float64))
	}
	rows := first["rows"].([]map[string]any)
	if *rows[0]["pct"].(*float64) != 0.03 { // (3101-3100)/3100 = 0.032 → 0.03
		t.Errorf("row pct = %v", *rows[0]["pct"].(*float64))
	}
}

func TestMinuteAllFail(t *testing.T) {
	svc := NewService(&fakeSource{minuteErr: errors.New("boom")})
	_, err := svc.Minute(context.Background())
	ae, ok := apperr.As(err)
	if !ok || ae.Status != 502 {
		t.Fatalf("err = %v, want 502", err)
	}
}

func TestKlineMapping(t *testing.T) {
	src := &fakeSource{kline: map[string][]KlineRow{
		"sh000001": {{Date: "20260105", Open: f(3100), Close: f(3120), High: f(3130), Low: f(3090), Volume: f(123), Amount: f(456)}},
	}}
	svc := NewService(src)
	out, err := svc.Kline(context.Background(), "000001", 240)
	if err != nil {
		t.Fatal(err)
	}
	rows := out["kline"].([]map[string]any)
	if len(rows) != 1 || rows[0]["date"] != "20260105" || *rows[0]["close"].(*float64) != 3120 {
		t.Fatalf("kline = %v", rows)
	}
}

func TestIndexWhitelist(t *testing.T) {
	for code, want := range map[string]string{"399001": "sz399001", "000001": "sh000001", "000688": "sh000688"} {
		idx, ok := findIndex(code)
		if !ok || idx.Symbol != want {
			t.Fatalf("findIndex(%s) = %+v, %v; want symbol %s", code, idx, ok, want)
		}
	}
	// 北证指数与非白名单指数必须拒绝。
	svc := NewService(&fakeSource{})
	for _, code := range []string{"899050", "830001", "999999"} {
		if _, err := svc.Kline(context.Background(), code, 30); err == nil {
			t.Fatalf("Kline(%s) 应被拒绝", code)
		}
	}
}

func TestTencentSourceParsing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/minute":
			_, _ = w.Write([]byte(`{"data":{"sh000001":{"qt":{"sh000001":["1","上证指数","000001","3123.45","3100.00"]},"data":{"data":["0930 3101.20 100","0931 3105.00 200"]}}}}`))
		case "/kline":
			_, _ = w.Write([]byte(`{"data":{"sh000001":{"qfqday":[["2026-01-05","3100.0","3120.0","3130.0","3090.0","123456","789012345.0"]]}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src := NewTencentSource(2*time.Second, 1)
	src.minuteURL = srv.URL + "/minute"
	src.klineURL = srv.URL + "/kline"
	ctx := context.Background()

	m, err := src.Minute(ctx, "sh000001")
	if err != nil {
		t.Fatal(err)
	}
	if *m.Price != 3123.45 || *m.PrevClose != 3100 {
		t.Fatalf("minute = %+v", m)
	}
	if len(m.Rows) != 2 || m.Rows[0].Time != "09:30" || *m.Rows[1].Price != 3105 {
		t.Fatalf("rows = %+v", m.Rows)
	}

	ks, err := src.Kline(ctx, "sh000001", 240)
	if err != nil {
		t.Fatal(err)
	}
	if len(ks) != 1 || ks[0].Date != "20260105" || *ks[0].Close != 3120 || *ks[0].Amount != 789012345 {
		t.Fatalf("kline = %+v", ks[0])
	}
	// 确保 JSON 数值/字符串两种类型都被正确转换。
	var raw [][]any
	if err := json.Unmarshal([]byte(`[["2026-01-05", 3100.0, "3120.0"]]`), &raw); err != nil {
		t.Fatal(err)
	}
	if *anyToFloat(raw[0][1]) != 3100 || *anyToFloat(raw[0][2]) != 3120 {
		t.Fatal("anyToFloat 应同时支持 number 与 string")
	}
}
