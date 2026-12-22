package cls

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSectorFlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sign") == "" {
			t.Error("缺少 sign")
		}
		switch r.URL.Query().Get("type") {
		case "industry":
			_, _ = w.Write([]byte(`{"data":{"plate_data":[{"secu_code":"cls001","secu_name":"行业甲","change":0.0162,"main_fund_diff":123456}]}}`))
		default:
			_, _ = w.Write([]byte(`{"data":{"plate_data":[{"secu_code":"cls002","secu_name":"概念乙","change":-0.01,"main_fund_diff":-500}]}}`))
		}
	}))
	defer srv.Close()

	src := New(time.Second)
	src.url = srv.URL
	rows, err := src.SectorFlow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0]["biz"] != "industry" || rows[0]["code"] != "cls001" || !almost(rows[0]["pct"], 1.62) ||
		rows[0]["main_net"] != 123456.0 {
		t.Fatalf("row[0] = %v", rows[0])
	}
	if rows[1]["pct"] != -1.0 {
		t.Fatalf("row[1] = %v", rows[1])
	}
}

func almost(v any, want float64) bool {
	f, ok := v.(float64)
	if !ok {
		return false
	}
	d := f - want
	return d < 1e-9 && d > -1e-9
}
