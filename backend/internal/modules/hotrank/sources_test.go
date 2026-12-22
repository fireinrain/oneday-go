package hotrank

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestFetcher(t *testing.T, quotes QuoteProvider) *Fetcher {
	t.Helper()
	return NewFetcher(time.Second, 1, quotes, discardLogger())
}

func jsonServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTHSFetch(t *testing.T) {
	srv := jsonServer(t, `{"data":{"stock_list":[
		{"code":"600000","name":" 浦发银行 ","rate":123,"rise_and_fall":"1.5","order":1,"hot_rank_chg":3},
		{"code":"","name":"skip"},
		{"code":"000001","name":"平安银行","rate":null,"rise_and_fall":null,"display_order":5}
	]}}`)
	f := newTestFetcher(t, nil)
	f.thsURL = srv.URL

	rows, err := f.THS(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0].Rank != 1 || rows[0].Name != "浦发银行" || rows[0].Rate == nil || *rows[0].Rate != "123" {
		t.Fatalf("row[0] = %+v", rows[0])
	}
	if rows[0].Pct == nil || *rows[0].Pct != 1.5 || rows[0].HotRankChg == nil || *rows[0].HotRankChg != 3 {
		t.Fatalf("row[0] = %+v", rows[0])
	}
	if rows[1].Rank != 5 || rows[1].Rate != nil {
		t.Fatalf("row[1] = %+v", rows[1])
	}

	// limit 截断在原始列表上（与 Python 的 lst[:limit] 一致）。
	one, err := f.THS(context.Background(), 1)
	if err != nil || len(one) != 1 {
		t.Fatalf("limit=1 rows=%d err=%v", len(one), err)
	}
}

func TestDFCFFetch(t *testing.T) {
	srv := jsonServer(t, `{"data":[
		{"sc":"SH600000","rk":1,"rc":2},
		{"sc":"SZ000001","rk":2,"hisRc":-1},
		{"sc":"bad"}
	]}`)
	f := newTestFetcher(t, nil)
	f.dfcfURL = srv.URL

	rows, err := f.DFCF(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0].Code != "600000" || rows[0].RankChg != 2 {
		t.Fatalf("row[0] = %+v", rows[0])
	}
	if rows[1].Code != "000001" || rows[1].RankChg != -1 {
		t.Fatalf("row[1] = %+v", rows[1])
	}
	if rows[0].Name != "" || rows[0].Rate != nil {
		t.Fatalf("东财行不应有名称/热度: %+v", rows[0])
	}
}

func TestTGBFetch(t *testing.T) {
	srv := jsonServer(t, `{"status":true,"dto":[
		{"fullCode":"sh600630","stockName":"龙头股份","ranking":1,"popularValue":88,"continuenum":2},
		{"fullCode":"sz301251","stockName":"","ranking":2}
	]}`)
	f := newTestFetcher(t, nil)
	f.tgbURL = srv.URL

	rows, err := f.TGB(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d（空名称应跳过）", len(rows))
	}
	if rows[0].Code != "600630" || rows[0].Name != "龙头股份" || *rows[0].Rate != "88" {
		t.Fatalf("row[0] = %+v", rows[0])
	}
}

func TestTGBFetchError(t *testing.T) {
	srv := jsonServer(t, `{"status":false,"errorMessage":"denied"}`)
	f := newTestFetcher(t, nil)
	f.tgbURL = srv.URL
	if _, err := f.TGB(context.Background(), 10); err == nil {
		t.Fatal("status=false 应报错")
	}
}

func TestEnrich(t *testing.T) {
	f := newTestFetcher(t, func(_ context.Context, codes []string) (map[string]Quote, error) {
		price, pct := 10.5, 3.2
		return map[string]Quote{"600000": {Name: "浦发银行", Price: &price, Pct: &pct}}, nil
	})
	rows := []RankRow{{Code: "600000"}, {Code: "000001"}}
	got := f.enrich(context.Background(), rows)
	if got[0].Name != "浦发银行" || got[0].Price == nil || *got[0].Price != 10.5 || *got[0].Pct != 3.2 {
		t.Fatalf("enriched = %+v", got[0])
	}
	if got[1].Name != "" || got[1].Price != nil {
		t.Fatalf("未命中行情应保持原样: %+v", got[1])
	}
}

func TestLiveFromDB(t *testing.T) {
	svc, _ := newTestService(t)
	// 让当前 25 分钟档命中已入库的 202601051025。
	svc.now = func() time.Time { return time.Date(2026, 1, 5, 10, 26, 0, 0, timeutil.CN) }

	data, err := svc.Live(context.Background(), 12)
	if err != nil {
		t.Fatal(err)
	}
	if data["ts"] != "202601051025" || data["prev_ts"] != "202601051000" {
		t.Fatalf("meta = %v", data)
	}
	sources := data["sources"].([]map[string]any)
	if len(sources) != 3 || sources[0]["from_db"] != true {
		t.Fatalf("sources = %v", sources)
	}
	rows := sources[0]["rows"].([]map[string]any)
	if len(rows) != 2 || rows[0]["code"] != "B" || rows[0]["rank_delta"] != -1 {
		t.Fatalf("rows = %v", rows)
	}
}

func TestCapturePersists(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	if _, err := db.Exec(`DELETE FROM hot_rank_snapshot`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 6, 10, 0, 0, 0, timeutil.CN) }

	ths := jsonServer(t, `{"data":{"stock_list":[{"code":"600000","name":"浦发","rate":1,"order":1}]}}`)
	dfcf := jsonServer(t, `{"data":[{"sc":"SH600000","rk":1}]}`)
	tgb := jsonServer(t, `{"status":true,"dto":[{"fullCode":"sh600000","stockName":"浦发","ranking":1,"popularValue":5}]}`)

	f := newTestFetcher(t, nil)
	f.thsURL, f.dfcfURL, f.tgbURL = ths.URL, dfcf.URL, tgb.URL
	svc.fetcher = f

	data, err := svc.Capture(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if data["ts"] != "202601061000" || data["ths"] != 1 || data["dfcf"] != 1 || data["tgb"] != 1 {
		t.Fatalf("capture = %v", data)
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM hot_rank_snapshot WHERE snap_ts = '202601061000'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("rows = %d, want 3", n)
	}

	// 同一时间档重复抓取是幂等覆盖。
	if _, err := svc.Capture(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM hot_rank_snapshot WHERE snap_ts = '202601061000'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("rows after recapture = %d, want 3", n)
	}
}

func TestIntradayFallback(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	// 两个源都失败/为空 → 502。
	svc.WithIntraday(
		func(context.Context, string) (marketdata.IntradayTrend, error) {
			return marketdata.IntradayTrend{}, errors.New("tx down")
		},
		func(context.Context, string) (marketdata.IntradayTrend, error) {
			return marketdata.IntradayTrend{}, nil
		},
	)
	if _, err := svc.Intraday(ctx, "600000"); err == nil {
		t.Fatal("空结果应 502")
	}

	// 主源失败，兜底源有数据。
	price := 10.2
	svc.WithIntraday(
		func(context.Context, string) (marketdata.IntradayTrend, error) {
			return marketdata.IntradayTrend{}, errors.New("tx down")
		},
		func(context.Context, string) (marketdata.IntradayTrend, error) {
			return marketdata.IntradayTrend{Date: "20260105", Points: []marketdata.IntradayPoint{{Time: "0930", Price: &price}}}, nil
		},
	)
	data, err := svc.Intraday(ctx, "600000")
	if err != nil {
		t.Fatal(err)
	}
	points := data["points"].([]map[string]any)
	if len(points) != 1 || data["date"] != "20260105" {
		t.Fatalf("data = %v", data)
	}

	// 缺 code → 400。
	if _, err := svc.Intraday(ctx, ""); err == nil {
		t.Fatal("缺 code 应 400")
	}
}
