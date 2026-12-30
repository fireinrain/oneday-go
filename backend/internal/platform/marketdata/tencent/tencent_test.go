package tencent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func quoteLine(code, ts, amount string) string {
	f := make([]string, 40)
	f[2] = code
	f[30] = ts
	f[37] = amount
	return `v_` + code + `="` + strings.Join(f, "~") + `";`
}

func testServer(t *testing.T, body string) *Source {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(body))
		if err != nil {
			t.Errorf("encode gbk: %v", err)
			return
		}
		_, _ = w.Write(gbk)
	}))
	t.Cleanup(srv.Close)
	s := New(time.Second)
	s.quoteURL = srv.URL + "/q="
	return s
}

func TestMarketAmount(t *testing.T) {
	s := testServer(t, strings.Join([]string{
		quoteLine("000001", "20250609150001", "12345.6"), // 有效：收盘后
		quoteLine("399106", "20250609140000", "23456.7"), // 盘中：拒绝
	}, "\n"))

	got, err := s.MarketAmount(context.Background(), "20250609")
	if err != nil {
		t.Fatal(err)
	}
	if got.SH == nil || *got.SH != 1.23456 {
		t.Fatalf("SH = %v, want 1.23456 亿", got.SH)
	}
	if got.SZ != nil {
		t.Fatalf("SZ = %v, 盘中数据必须拒绝", *got.SZ)
	}
}

func TestMarketAmountDateMismatch(t *testing.T) {
	s := testServer(t, quoteLine("000001", "20250609150001", "12345.6"))
	got, err := s.MarketAmount(context.Background(), "20250610")
	if err != nil {
		t.Fatal(err)
	}
	if got.SH != nil || got.SZ != nil {
		t.Fatalf("日期不符必须全部拒绝: %+v", got)
	}
}

func TestSnapshotPEAndPB(t *testing.T) {
	fields := make([]string, 47)
	fields[1] = "贵州茅台"
	fields[2] = "600519"
	fields[3] = "1512.61"
	fields[39] = "23.01"
	fields[46] = "6.97"
	body := `v_sh600519="` + strings.Join(fields, "~") + `";`
	s := testServer(t, body)

	got, err := s.Snapshots(context.Background(), "600519")
	if err != nil {
		t.Fatal(err)
	}
	sn, ok := got["600519"]
	if !ok {
		t.Fatalf("缺少 600519: %v", got)
	}
	if sn.PE == nil || *sn.PE != 23.01 {
		t.Fatalf("PE = %v, want 23.01", sn.PE)
	}
	if sn.PB == nil || *sn.PB != 6.97 {
		t.Fatalf("PB = %v, want 6.97", sn.PB)
	}
}

func TestSnapshotPEAndPBMissing(t *testing.T) {
	body := quoteLine("600519", "20250609150001", "12345.6")
	s := testServer(t, body)
	got, err := s.Snapshots(context.Background(), "600519")
	if err != nil {
		t.Fatal(err)
	}
	sn := got["600519"]
	if sn.PE != nil || sn.PB != nil {
		t.Fatalf("缺失字段必须为 nil: PE=%v PB=%v", sn.PE, sn.PB)
	}
}

func TestTxSymbol(t *testing.T) {
	cases := map[string]string{
		"600000": "sh600000",
		"000001": "sz000001",
		"300001": "sz300001",
		"110001": "sh110001",
		"123001": "sz123001",
		"830001": "",
	}
	for in, want := range cases {
		if got := txSymbol(in); got != want {
			t.Errorf("txSymbol(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestIntraday(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("code") != "sh600000" {
			t.Errorf("code = %s", r.URL.Query().Get("code"))
		}
		_, _ = w.Write([]byte(`{"data":{"sh600000":{"data":{"date":"20260105","data":["0930 10.0 100 1000","0931 10.1 200 2020"]}}}}`))
	}))
	defer srv.Close()

	s := New(time.Second)
	s.minuteURL = srv.URL
	tr, err := s.Intraday(context.Background(), "600000")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Date != "20260105" || tr.PrePrice == nil || *tr.PrePrice != 10.0 {
		t.Fatalf("trend = %+v", tr)
	}
	if len(tr.Points) != 2 || tr.Points[1].Time != "0931" || *tr.Points[1].Price != 10.1 {
		t.Fatalf("points = %+v", tr.Points)
	}
	if tr.Points[0].Amount == nil || *tr.Points[0].Amount != 1000 {
		t.Fatalf("amount = %v", tr.Points[0].Amount)
	}
}

func TestUSQuotesKeysByTicker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := strings.TrimPrefix(r.URL.Path, "/q="); got != "usAAPL,usBRK.B" {
			t.Errorf("symbols = %s", got)
		}
		body := `v_usAAPL="200~Apple~AAPL.OQ~341.65~337.76~336.20";v_usBRK.B="200~Berkshire~BRK.B.N~1~2~3";`
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	src := New(time.Second)
	src.quoteURL = srv.URL + "/q="
	got, err := src.USQuotes(context.Background(), "AAPL", "BRK.B")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["AAPL"]; !ok {
		t.Fatalf("缺少 AAPL: %v", got)
	}
	if _, ok := got["BRK.B"]; !ok {
		t.Fatalf("缺少 BRK.B: %v", got)
	}
	if got["AAPL"][3] != "341.65" {
		t.Fatalf("fields = %v", got["AAPL"])
	}
}
