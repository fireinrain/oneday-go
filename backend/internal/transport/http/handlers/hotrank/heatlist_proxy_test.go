package hotrank

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
)

func TestHeatListProxyPageRewritesAndRemovesEmbeddingHeaders(t *testing.T) {
	var gotPath, gotQuery, gotOrigin, gotReferer, gotCookie string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotOrigin = r.Header.Get("Origin")
		gotReferer = r.Header.Get("Referer")
		gotCookie = r.Header.Get("Cookie")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		_, _ = io.WriteString(w, `<base href="/companys/"><script src="/js/app.js"></script><script src="/companys/js/mobile-controller.js"></script><script>fetch("/companys/api-proxy.php?ch=feed")</script>`)
	}))
	defer upstream.Close()

	e := echo.New()
	RegisterHeatListProxy(e.Group("/api"), &HeatListProxy{
		client:       upstream.Client(),
		targetOrigin: upstream.URL,
		pagePath:     "/companys/page.html",
	})

	req := httptest.NewRequest(http.MethodGet, "/api/hot-rank/heat-list", nil)
	req.Header.Set("Cookie", "auth_token=secret")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotPath != "/companys/page.html" || gotQuery != "" {
		t.Fatalf("upstream path = %q?%q", gotPath, gotQuery)
	}
	if gotCookie != "" {
		t.Fatalf("proxy leaked Cookie to upstream: %q", gotCookie)
	}
	if gotOrigin == "" || gotReferer == "" {
		t.Fatalf("proxy did not set Origin/Referer: origin=%q referer=%q", gotOrigin, gotReferer)
	}
	if rec.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("X-Frame-Options leaked: %q", rec.Header().Get("X-Frame-Options"))
	}
	body := rec.Body.String()
	for _, want := range []string{
		`href="/api/hot-rank/heat-proxy/companys/"`,
		`src="/api/hot-rank/heat-proxy/js/app.js"`,
		`src="/api/hot-rank/heat-proxy/companys/js/mobile-controller.js"`,
		`"/api/hot-rank/heat-proxy/companys/api-proxy.php?ch=feed"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rewritten page missing %q:\n%s", want, body)
		}
	}
}

func TestHeatListProxyResourceAndPostWhitelist(t *testing.T) {
	var gotMethod, gotPath, gotQuery, gotBody, gotContentType string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotContentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		if strings.HasSuffix(r.URL.Path, ".js") {
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, `var url="/companys/api-proxy.php";`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	e := echo.New()
	RegisterHeatListProxy(e.Group("/api"), &HeatListProxy{
		client:       upstream.Client(),
		targetOrigin: upstream.URL,
		pagePath:     "/companys/page.html",
	})

	// GET 静态 JS，带 query，应被改写并转发。
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/hot-rank/heat-proxy/companys/app.js?v=1", nil))
	if rec.Code != http.StatusOK || gotPath != "/companys/app.js" || gotQuery != "v=1" {
		t.Fatalf("js proxy = %d path=%q query=%q", rec.Code, gotPath, gotQuery)
	}
	if !strings.Contains(rec.Body.String(), `/api/hot-rank/heat-proxy/companys/api-proxy.php`) {
		t.Fatalf("js not rewritten: %s", rec.Body.String())
	}

	// POST 数据接口被允许，并转发 body。
	req := httptest.NewRequest(http.MethodPost, "/api/hot-rank/heat-proxy/companys/api-proxy.php?ch=feed&act=rank", strings.NewReader(`{"codes":["000001"]}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotMethod != http.MethodPost || gotPath != "/companys/api-proxy.php" || gotQuery != "ch=feed&act=rank" {
		t.Fatalf("post proxy = %d method=%q path=%q query=%q", rec.Code, gotMethod, gotPath, gotQuery)
	}
	if gotBody != `{"codes":["000001"]}` || gotContentType != "application/json" {
		t.Fatalf("post body/content-type = %q / %q", gotBody, gotContentType)
	}

	// 白名单外路径拒绝；非 api-proxy.php 的 POST 拒绝。
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/hot-rank/heat-proxy/secret/x", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disallowed path status = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/hot-rank/heat-proxy/js/app.js", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("disallowed POST status = %d, want 405", rec.Code)
	}
}
