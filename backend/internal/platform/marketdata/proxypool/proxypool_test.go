package proxypool

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type memCache struct {
	mu   sync.Mutex
	data map[string][]byte
	ttls map[string]time.Duration
}

func newMemCache() *memCache {
	return &memCache{data: map[string][]byte{}, ttls: map[string]time.Duration{}}
}

func (m *memCache) GetJSON(_ context.Context, key string, dst any) bool {
	m.mu.Lock()
	raw, ok := m.data[key]
	m.mu.Unlock()
	if !ok {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

func (m *memCache) SetJSON(_ context.Context, key string, v any, ttl time.Duration) {
	raw, _ := json.Marshal(v)
	m.mu.Lock()
	m.data[key] = raw
	m.ttls[key] = ttl
	m.mu.Unlock()
}

func discardLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func proxyListServer(t *testing.T, nodes ...string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		for _, n := range nodes {
			b.WriteString("socks5://" + n + " #cn\n")
		}
		_, _ = w.Write([]byte(b.String()))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func dataServer(t *testing.T, status int, body string, hits *[]string, mu *sync.Mutex) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			mu.Lock()
			*hits = append(*hits, r.URL.Path)
			mu.Unlock()
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// redirectTransport 把请求重定向到测试代理服务器（模拟 SOCKS5 代理转发到原目标 URL）。
type redirectTransport struct{ target string }

func (t redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base, err := url.Parse(t.target)
	if err != nil {
		return nil, err
	}
	clone := req.Clone(req.Context())
	clone.URL.Scheme = base.Scheme
	clone.URL.Host = base.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func TestParseProxies(t *testing.T) {
	text := strings.Join([]string{
		"socks5://1.2.3.4:1080 #cn",
		"socks5://5.6.7.8:1080#CN",
		"socks5://9.9.9.9:1080 #us",
		"http://10.0.0.1:8080 #cn",
		"socks5://1.2.3.4:1080 #cn",
		"junk line",
	}, "\n")
	got := ParseProxies(text)
	if len(got) != 2 || got[0] != "1.2.3.4:1080" || got[1] != "5.6.7.8:1080" {
		t.Fatalf("ParseProxies = %v", got)
	}
}

func TestFetchCapitalFlowDirectSuccessNoProxy(t *testing.T) {
	ctx := context.Background()
	nodes := proxyListServer(t, "10.0.0.1:1080")
	directHits, mu := []string{}, &sync.Mutex{}
	direct := dataServer(t, 200, `{"data":{"klines":["2026-01-05 09:30,1,2,3,4,5"]}}`, &directHits, mu)
	u2, hits2mu := []string{}, &sync.Mutex{}
	direct2 := dataServer(t, 200, `{"data":{"klines":["from-u2"]}}`, &u2, hits2mu)

	proxyCalled := false
	pool := New(Options{
		SourceURL: nodes.URL, Log: discardLog(),
		DirectClient: direct.Client(),
		ProxyClientFactory: func(string) (*http.Client, error) {
			proxyCalled = true
			return nil, errors.New("should not be called")
		},
	})
	data, err := pool.FetchCapitalFlow(ctx, []string{direct.URL, direct2.URL}, url.Values{"klt": {"1"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if proxyCalled {
		t.Fatal("直连成功时不应调用代理")
	}
	if lines, _ := data["klines"].([]any); len(lines) != 1 || lines[0] != "2026-01-05 09:30,1,2,3,4,5" {
		t.Fatalf("data = %v", data)
	}
	if len(u2) != 0 {
		t.Fatalf("第一个直连 URL 成功后不应再试第二个: %v", u2)
	}
}

func TestFetchCapitalFlowDirectSecondURLSuccess(t *testing.T) {
	ctx := context.Background()
	nodes := proxyListServer(t, "10.0.0.1:1080")
	direct1 := dataServer(t, 502, `bad gateway`, nil, &sync.Mutex{})
	direct2 := dataServer(t, 200, `{"data":{"klines":["from-u2"]}}`, nil, &sync.Mutex{})

	proxyCalled := false
	pool := New(Options{
		SourceURL: nodes.URL, Log: discardLog(),
		DirectClient: direct1.Client(),
		ProxyClientFactory: func(string) (*http.Client, error) {
			proxyCalled = true
			return nil, errors.New("should not be called")
		},
	})
	data, err := pool.FetchCapitalFlow(ctx, []string{direct1.URL, direct2.URL}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if proxyCalled {
		t.Fatal("第二个直连 URL 成功时不应调用代理")
	}
	if lines, _ := data["klines"].([]any); len(lines) != 1 || lines[0] != "from-u2" {
		t.Fatalf("data = %v", data)
	}
}

func TestFetchCapitalFlowFallbackToProxy(t *testing.T) {
	ctx := context.Background()
	nodes := proxyListServer(t, "10.0.0.1:1080")
	directHits, mu := []string{}, &sync.Mutex{}
	direct := dataServer(t, 502, `bad gateway`, &directHits, mu)
	proxyHits, pmu := []string{}, &sync.Mutex{}
	proxySrv := dataServer(t, 200, `{"data":{"klines":["from-proxy"]}}`, &proxyHits, pmu)
	proxyClient := &http.Client{Transport: redirectTransport{target: proxySrv.URL}}

	var proxyNodes []string
	pool := New(Options{
		SourceURL: nodes.URL, Log: discardLog(),
		DirectClient: direct.Client(),
		ProxyClientFactory: func(node string) (*http.Client, error) {
			proxyNodes = append(proxyNodes, node)
			return proxyClient, nil
		},
	})
	data, err := pool.FetchCapitalFlow(ctx, []string{direct.URL + "/mirror", direct.URL + "/push2"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(proxyNodes) != 1 || proxyNodes[0] != "10.0.0.1:1080" {
		t.Fatalf("proxyNodes = %v", proxyNodes)
	}
	// 直连试完两个 URL；代理只用 urls[0]
	if len(directHits) != 2 {
		t.Fatalf("directHits = %v", directHits)
	}
	if len(proxyHits) != 1 || proxyHits[0] != "/mirror" {
		t.Fatalf("proxyHits = %v（代理应只用 urls[0]）", proxyHits)
	}
	if lines, _ := data["klines"].([]any); len(lines) != 1 || lines[0] != "from-proxy" {
		t.Fatalf("data = %v", data)
	}
	if pool.sticky != "10.0.0.1:1080" {
		t.Fatalf("sticky = %q", pool.sticky)
	}
}

func TestFetchCapitalFlowAllFail(t *testing.T) {
	ctx := context.Background()
	nodes := proxyListServer(t, "10.0.0.1:1080")
	direct := dataServer(t, 200, `{"data":{}}`, nil, &sync.Mutex{})
	proxySrv := dataServer(t, 500, `err`, nil, &sync.Mutex{})
	pool := New(Options{
		SourceURL: nodes.URL, Log: discardLog(),
		DirectClient: direct.Client(),
		ProxyClientFactory: func(string) (*http.Client, error) {
			return proxySrv.Client(), nil
		},
	})
	_, err := pool.FetchCapitalFlow(ctx, []string{direct.URL}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "fund flow 全候选失败") {
		t.Fatalf("err = %v", err)
	}
	// 失败节点进入冷却
	pool.mu.Lock()
	_, cooling := pool.cooldown["10.0.0.1:1080"]
	pool.mu.Unlock()
	if !cooling {
		t.Fatal("失败节点应进入冷却")
	}
}

func TestCandidatesStickyAndCooldown(t *testing.T) {
	clock := time.Unix(1_700_000_000, 0)
	pool := New(Options{
		SourceURL: proxyListServer(t, "10.0.0.1:1080", "10.0.0.2:1080").URL,
		Log:       discardLog(),
		Now:       func() time.Time { return clock },
	})
	if n := pool.RefreshProxies(context.Background()); n != 2 {
		t.Fatalf("refresh = %d", n)
	}
	// 直连 → 1 → 2
	got := pool.candidates()
	if len(got) != 3 || got[0] != "" || got[1] != "10.0.0.1:1080" || got[2] != "10.0.0.2:1080" {
		t.Fatalf("candidates = %v", got)
	}
	pool.markOK("10.0.0.1:1080")
	pool.markFail("10.0.0.2:1080")
	got = pool.candidates()
	if len(got) != 2 || got[1] != "10.0.0.1:1080" {
		t.Fatalf("candidates = %v", got)
	}
	// sticky 过期后不再前置；且与 Python 一致：当前 sticky 节点在列表中仍被跳过，
	// 只剩直连与其它未冷却节点。
	clock = clock.Add(2 * time.Hour)
	pool.mu.Lock()
	pool.cooldown = map[string]time.Time{}
	pool.mu.Unlock()
	got = pool.candidates()
	if len(got) != 2 || got[1] != "10.0.0.2:1080" {
		t.Fatalf("candidates = %v", got)
	}
}

func TestAllCoolingDownResetsOnce(t *testing.T) {
	clock := time.Unix(1_700_000_000, 0)
	pool := New(Options{
		SourceURL: proxyListServer(t, "10.0.0.1:1080", "10.0.0.2:1080").URL,
		Log:       discardLog(),
		Now:       func() time.Time { return clock },
	})
	if n := pool.RefreshProxies(context.Background()); n != 2 {
		t.Fatal(n)
	}
	pool.markFail("10.0.0.1:1080")
	pool.markFail("10.0.0.2:1080")
	got := pool.candidates()
	if len(got) != 3 {
		t.Fatalf("全部冷却时应重置一次并返回全部候选: %v", got)
	}
}

func TestRefreshRedisAndTryLoad(t *testing.T) {
	ctx := context.Background()
	clock := time.Unix(1_700_000_000, 0)
	mc := newMemCache()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte("socks5://1.1.1.1:1080 #cn\n"))
	}))
	defer srv.Close()

	pool := New(Options{SourceURL: srv.URL, Cache: mc, Log: discardLog(), Now: func() time.Time { return clock }})
	if n := pool.RefreshProxies(ctx); n != 1 {
		t.Fatalf("refresh = %d", n)
	}
	if len(mc.data[DefaultRedisKey]) == 0 || mc.ttls[DefaultRedisKey] != DefaultRefreshInterval*4 {
		t.Fatalf("redis = %v ttl=%v", string(mc.data[DefaultRedisKey]), mc.ttls[DefaultRedisKey])
	}

	// 新实例：TryLoad 从 Redis 读取，不再请求源
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("不应重新请求源")
	})
	pool2 := New(Options{SourceURL: srv.URL, Cache: mc, Log: discardLog(), Now: func() time.Time { return clock }})
	if n := pool2.TryLoad(ctx); n != 1 {
		t.Fatalf("tryLoad = %d", n)
	}
	if pool2.LastRefreshTS().IsZero() {
		t.Fatal("TryLoad 应记录刷新时间")
	}
	// 刷新间隔内不再请求
	clock = clock.Add(time.Hour)
	if n := pool2.TryLoad(ctx); n != 1 {
		t.Fatalf("tryLoad = %d", n)
	}
}

type trackingTransport struct {
	target string
	mu     sync.Mutex
	closed int
}

func (t *trackingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return http.DefaultTransport.RoundTrip(req)
}

func (t *trackingTransport) CloseIdleConnections() {
	t.mu.Lock()
	t.closed++
	t.mu.Unlock()
}

func TestRefreshProxiesClosesStaleClients(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	lines := "socks5://1.1.1.1:1080 #cn\nsocks5://2.2.2.2:1080 #cn\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		body := lines
		mu.Unlock()
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	clients := map[string]*trackingTransport{}
	pool := New(Options{
		SourceURL: srv.URL,
		Log:       discardLog(),
		ProxyClientFactory: func(node string) (*http.Client, error) {
			tr := &trackingTransport{}
			clients[node] = tr
			return &http.Client{Transport: tr}, nil
		},
	})
	if n := pool.RefreshProxies(ctx); n != 2 {
		t.Fatalf("refresh = %d", n)
	}
	if c, err := pool.clientFor("1.1.1.1:1080"); err != nil || c == nil {
		t.Fatalf("clientFor: %v", err)
	}
	if c, err := pool.clientFor("2.2.2.2:1080"); err != nil || c == nil {
		t.Fatalf("clientFor: %v", err)
	}

	mu.Lock()
	lines = "socks5://2.2.2.2:1080 #cn\n"
	mu.Unlock()
	if n := pool.RefreshProxies(ctx); n != 1 {
		t.Fatalf("refresh = %d", n)
	}
	pool.mu.Lock()
	_, keptStale := pool.proxyClients["1.1.1.1:1080"]
	_, keptNew := pool.proxyClients["2.2.2.2:1080"]
	pool.mu.Unlock()
	if keptStale || !keptNew {
		t.Fatalf("proxyClients stale=%v new=%v", keptStale, keptNew)
	}
	if clients["1.1.1.1:1080"].closed == 0 {
		t.Fatal("被移除的代理客户端应关闭空闲连接")
	}
	if clients["2.2.2.2:1080"].closed != 0 {
		t.Fatal("仍在使用的代理客户端不应被关闭")
	}
}

func TestDisabledSourceUsesRedisAndDoesNotFetch(t *testing.T) {
	ctx := context.Background()
	mc := newMemCache()
	mc.SetJSON(ctx, DefaultRedisKey, []string{"3.3.3.3:1080"}, time.Hour)
	pool := New(Options{Cache: mc, Log: discardLog()})
	if n := pool.RefreshProxies(ctx); n != 1 {
		t.Fatalf("refresh = %d", n)
	}
	if got := pool.ListCNProxies(); len(got) != 1 || got[0] != "3.3.3.3:1080" {
		t.Fatalf("proxies = %v", got)
	}
	if pool.LastRefreshTS().IsZero() {
		t.Fatal("禁用源也应在刷新后记录时间，避免每轮重复尝试")
	}
	// 再刷一次仍不报错、不丢节点。
	if n := pool.RefreshProxies(ctx); n != 1 {
		t.Fatalf("refresh = %d", n)
	}
}
