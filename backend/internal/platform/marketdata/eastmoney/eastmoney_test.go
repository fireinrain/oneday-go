package eastmoney

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/proxypool"
)

func TestIndexAmount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("secid") != "1.000001" {
			t.Errorf("secid = %s", r.URL.Query().Get("secid"))
		}
		_, _ = w.Write([]byte(`{"data":{"klines":["2025-06-09,1,2,3,4,5,1234500000.0"]}}`))
	}))
	defer srv.Close()

	s := New(time.Second)
	s.klineURL = srv.URL + "/kline"
	v, err := s.IndexAmount(context.Background(), "20250609", "1.000001")
	if err != nil {
		t.Fatal(err)
	}
	if v == nil || *v != 12.345 {
		t.Fatalf("amount = %v, want 12.345 亿", v)
	}
}

func TestIndexAmountEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"klines":[]}}`))
	}))
	defer srv.Close()

	s := New(time.Second)
	s.klineURL = srv.URL + "/kline"
	v, err := s.IndexAmount(context.Background(), "20250609", "0.399001")
	if err != nil || v != nil {
		t.Fatalf("v=%v err=%v", v, err)
	}
}

func TestIntraday(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("secid") != "0.000001" {
			t.Errorf("secid = %s", r.URL.Query().Get("secid"))
		}
		_, _ = w.Write([]byte(`{"data":{"prePrice":9.9,"trend":["2026-01-05 09:30,10.0,10.0,10.1,9.9,100,1000,10.0"]}}`))
	}))
	defer srv.Close()

	s := New(time.Second)
	s.trendsURL = srv.URL
	tr, err := s.Intraday(context.Background(), "000001")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Date != "20260105" || tr.PrePrice == nil || *tr.PrePrice != 9.9 {
		t.Fatalf("trend = %+v", tr)
	}
	if len(tr.Points) != 1 || *tr.Points[0].High != 10.1 || *tr.Points[0].Avg != 10.0 {
		t.Fatalf("points = %+v", tr.Points)
	}
}

func TestPools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "getTopicZTPool"):
			_, _ = w.Write([]byte(`{"rc":0,"data":{"tc":1,"pool":[{"c":"000555","n":"神州信息","p":11800,"zdp":9.97,"amount":208107290,"ltsz":11504019266.6,"tshare":11514138297.6,"hs":1.81,"lbc":2,"fbt":92500,"lbt":92500,"fund":251135860,"zbc":0,"hybk":"IT服务Ⅱ","zttj":{"days":6,"ct":3}}]}}`))
		case strings.HasSuffix(r.URL.Path, "getTopicZBPool"):
			_, _ = w.Write([]byte(`{"rc":0,"data":{"tc":1,"pool":[{"c":"002104","n":"恒宝股份","p":10230,"ztp":10420,"zdp":8.02,"amount":1511933024,"ltsz":6215969438.58,"tshare":7246422136.8,"hs":24.07,"fbt":92500,"zbc":4,"zf":4.43,"hybk":"通信设备"}]}}`))
		case strings.HasSuffix(r.URL.Path, "getTopicDTPool"):
			_, _ = w.Write([]byte(`{"rc":0,"data":{"tc":1,"pool":[{"c":"600691","n":"潞化科技","p":2220,"zdp":-10.12,"amount":174584755,"ltsz":5273800813.44,"tshare":5274679933.44,"hs":3.16,"fund":1234320,"lbt":150000,"oc":4,"hybk":"农化制品"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src := New(time.Second)
	src.push2exURL = srv.URL
	ctx := context.Background()

	zt, err := src.LimitUpPool(ctx, "20261204")
	if err != nil {
		t.Fatal(err)
	}
	if len(zt) != 1 || zt[0]["code"] != "000555" || numOf(zt[0]["price"]) != 11.8 ||
		zt[0]["first_seal"] != "092500" || zt[0]["up_count"] != "6/3" ||
		zt[0]["consecutive"] != 2 || zt[0]["industry"] != "IT服务Ⅱ" {
		t.Fatalf("limit up = %v", zt[0])
	}

	zb, err := src.BreakPool(ctx, "20261204")
	if err != nil {
		t.Fatal(err)
	}
	if numOf(zb[0]["limit_price"]) != 10.42 || zb[0]["break_count"] != 4 || numOf(zb[0]["amplitude"]) != 4.43 {
		t.Fatalf("break = %v", zb[0])
	}

	dt, err := src.LimitDownPool(ctx, "20261204")
	if err != nil {
		t.Fatal(err)
	}
	if numOf(dt[0]["price"]) != 2.22 || numOf(dt[0]["seal_amt"]) != 1234320.0 || dt[0]["seal_time"] != "150000" ||
		dt[0]["break_count"] != 4 {
		t.Fatalf("down = %v", dt[0])
	}
}

func numOf(v any) float64 {
	if p, ok := v.(*float64); ok && p != nil {
		return *p
	}
	return 0
}

func TestSectorFlowSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fs := r.URL.Query().Get("fs")
		if fs == "m:90+t:2+f:!50" {
			_, _ = w.Write([]byte(`{"data":{"diff":[
				{"f12":"BK0475","f14":"银行","f2":1234.5,"f3":1.2,"f62":100000000,"f184":3.4,"f66":50000000,"f72":20000000,"f78":10000000,"f84":-10000000,"f164":200000000,"f174":300000000},
				{"f12":"BK0476","f14":"证券","f2":1000,"f3":-0.5,"f62":-50000000,"f184":-2.0,"f66":null,"f72":null,"f78":null,"f84":null,"f164":null,"f174":null}]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"diff":[{"f12":"BK1000","f14":"概念甲","f2":900,"f3":2.0,"f62":30000000,"f184":1.1,"f66":null,"f72":null,"f78":null,"f84":null,"f164":null,"f174":null}]}}`))
	}))
	defer srv.Close()

	src := New(time.Second)
	src.clistURL = srv.URL
	rows, err := src.SectorFlowSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	first := rows[0]
	if first["biz"] != "industry" || first["code"] != "BK0475" || first["name"] != "银行" {
		t.Fatalf("first = %v", first)
	}
	if first["main_net"] != 1e8 || first["main_ratio"] != 3.4 || first["net_5d"] != 2e8 {
		t.Fatalf("mapping = %v", first)
	}
	if rows[1]["main_net"] != -5e7 || rows[1]["super_net"] != nil {
		t.Fatalf("second = %v", rows[1])
	}
	if rows[2]["biz"] != "concept" {
		t.Fatalf("third = %v", rows[2])
	}
}

func TestRealtimeCapitalFlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "getZJLKXData") {
			_, _ = w.Write([]byte(`{"data":{}}`))
			return
		}
		if r.URL.Query().Get("secid") != "1.000001" || r.URL.Query().Get("secid2") != "0.399001" {
			t.Errorf("params = %v", r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"data":{"klines":["2026-01-05 09:31,100,10,20,30,40"]}}`))
	}))
	defer srv.Close()

	src := New(time.Second)
	src.fflowMirrorURL = srv.URL + "/dc/ZJLX/getZJLKXData"
	src.fflowURL = srv.URL + "/api/qt/stock/fflow/kline/get"
	lines, err := src.RealtimeCapitalFlow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "2026-01-05 09:31") {
		t.Fatalf("lines = %v", lines)
	}
}

func TestFreeFloatShares(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("p") {
		case "1":
			_, _ = w.Write([]byte(`{"result":{"pages":2,"data":[
				{"SECURITY_CODE":"600000","FREELIQCI_SHARES":"1000"},
				{"SECURITY_CODE":"600000","FREELIQCI_SHARES":"900"},
				{"SECURITY_CODE":"bad","FREELIQCI_SHARES":"1"}]}}`))
		case "2":
			_, _ = w.Write([]byte(`{"result":{"pages":2,"data":[
				{"SECURITY_CODE":"000001","FREELIQCI_SHARES":2000}]}}`))
		default:
			_, _ = w.Write([]byte(`{"result":{"pages":2,"data":[]}}`))
		}
	}))
	defer srv.Close()

	src := New(time.Second)
	src.datacenterURL = srv.URL
	got, err := src.FreeFloatShares(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["600000"] != 1000 || got["000001"] != 2000 {
		t.Fatalf("shares = %v", got)
	}
}

func TestCBUniverseDatacenter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("reportName") != "RPT_BOND_CB_LIST" {
			t.Errorf("reportName = %s", r.URL.Query().Get("reportName"))
		}
		switch r.URL.Query().Get("pageNumber") {
		case "1":
			_, _ = w.Write([]byte(`{"result":{"pages":2,"data":[
				{"SECURITY_CODE":"110001","SECURITY_NAME_ABBR":"转债甲","CONVERT_STOCK_CODE":"600000","LISTING_DATE":"2021-01-05 00:00:00","CURRENT_BOND_PRICE":120},
				{"SECURITY_CODE":"123001","SECURITY_NAME_ABBR":"转债乙","CONVERT_STOCK_CODE":"000001","LISTING_DATE":"2022-02-01","CURRENT_BOND_PRICE":0},
				{"SECURITY_CODE":"110002","CONVERT_STOCK_CODE":"600001","LISTING_DATE":"2021-01-01","CURRENT_BOND_PRICE":100},
				{"SECURITY_CODE":"400001","CONVERT_STOCK_CODE":"600002","LISTING_DATE":"2021-01-01","CURRENT_BOND_PRICE":100},
				{"SECURITY_CODE":"110003","CONVERT_STOCK_CODE":"600003","LISTING_DATE":"None","CURRENT_BOND_PRICE":100}
			]}}`))
		case "2":
			_, _ = w.Write([]byte(`{"result":{"pages":2,"data":[
				{"SECURITY_CODE":"118001","SECURITY_NAME_ABBR":"转债丙","CONVERT_STOCK_CODE":"688001","LISTING_DATE":"2023-01-01","CURRENT_BOND_PRICE":110}
			]}}`))
		default:
			_, _ = w.Write([]byte(`{"result":{"pages":2,"data":[]}}`))
		}
	}))
	defer srv.Close()

	src := New(time.Second)
	src.datacenterDataURL = srv.URL
	rows, err := src.CBUniverseFromDatacenter(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// 123001 现价为 0、400001 非沪深转债、110003 无上市日期 → 均被过滤。
	if len(rows) != 3 {
		t.Fatalf("rows = %v", rows)
	}
	byCode := map[string]map[string]any{}
	for _, r := range rows {
		byCode[r["code"].(string)] = r
	}
	if byCode["110001"]["market"] != 1 || byCode["110001"]["stock_market"] != 1 {
		t.Fatalf("110001 = %v", byCode["110001"])
	}
	if byCode["118001"]["market"] != 1 || byCode["118001"]["stock_market"] != 1 {
		t.Fatalf("118001 = %v", byCode["118001"])
	}
}

func TestCBUniverseFallback(t *testing.T) {
	// clist 返回空 → 使用 datacenter。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/clist" {
			_, _ = w.Write([]byte(`{"data":{"total":0,"diff":[]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"result":{"pages":1,"data":[
			{"SECURITY_CODE":"110001","SECURITY_NAME_ABBR":"转债甲","CONVERT_STOCK_CODE":"600000","LISTING_DATE":"2021-01-05","CURRENT_BOND_PRICE":120}
		]}}`))
	}))
	defer srv.Close()

	src := New(time.Second)
	src.clistURL = srv.URL + "/clist"
	src.datacenterDataURL = srv.URL + "/datacenter"
	rows, err := src.CBUniverse(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["code"] != "110001" {
		t.Fatalf("rows = %v", rows)
	}
}

// targetTransport 把请求改写到测试代理服务器（模拟 SOCKS5 代理转发）。
type targetTransport struct{ base string }

func (t targetTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base, err := url.Parse(t.base)
	if err != nil {
		return nil, err
	}
	clone := req.Clone(req.Context())
	clone.URL.Scheme = base.Scheme
	clone.URL.Host = base.Host
	return http.DefaultTransport.RoundTrip(clone)
}

// TestRealtimeCapitalFlowProxyFallback 验证直连（镜像 + push2）全部失败后才会走
// socks5 代理池，且代理只用 urls[0]（与 Python proxy_pool 行为一致）。
func TestRealtimeCapitalFlowProxyFallback(t *testing.T) {
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway"))
	}))
	defer direct.Close()

	var proxyHits []string
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits = append(proxyHits, r.URL.Path)
		_, _ = w.Write([]byte(`{"data":{"klines":["2026-01-05 09:31,from-proxy"]}}`))
	}))
	defer proxySrv.Close()

	listSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("socks5://10.0.0.1:1080 #cn\n"))
	}))
	defer listSrv.Close()

	pool := proxypool.New(proxypool.Options{
		SourceURL:    listSrv.URL,
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		DirectClient: direct.Client(),
		ProxyClientFactory: func(node string) (*http.Client, error) {
			if node != "10.0.0.1:1080" {
				t.Errorf("proxy node = %s", node)
			}
			return &http.Client{Transport: targetTransport{base: proxySrv.URL}}, nil
		},
	})

	src := New(time.Second).WithProxyPool(pool)
	src.fflowMirrorURL = direct.URL + "/mirror"
	src.fflowURL = direct.URL + "/push2"
	lines, err := src.RealtimeCapitalFlow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || lines[0] != "2026-01-05 09:31,from-proxy" {
		t.Fatalf("lines = %v", lines)
	}
	if len(proxyHits) != 1 || proxyHits[0] != "/mirror" {
		t.Fatalf("proxyHits = %v（代理应只用 urls[0]）", proxyHits)
	}
}
