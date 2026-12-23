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

func TestUpReasons(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sign") != reasonSign || r.URL.Query().Get("type") != "up_pool" {
			t.Errorf("params = %v", r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":200,"data":[
			{"secu_code":"sh600000","up_reason":" 银行 "},
			{"secu_code":"sz000001","up_reason":"证券"},
			{"secu_code":"","up_reason":"x"},
			{"secu_code":"sh600002","up_reason":""}
		]}`))
	}))
	defer srv.Close()

	src := New(time.Second)
	src.reasonURL = srv.URL
	got, err := src.UpReasons(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["600000"] != "银行" || got["000001"] != "证券" {
		t.Fatalf("reasons = %v", got)
	}
}

func TestUpReasonsUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":500,"data":null}`))
	}))
	defer srv.Close()
	src := New(time.Second)
	src.reasonURL = srv.URL
	got, err := src.UpReasons(context.Background())
	if err != nil || len(got) != 0 {
		t.Fatalf("got = %v, %v（上游异常应返回空表）", got, err)
	}
}
