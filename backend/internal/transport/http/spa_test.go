package http

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/labstack/echo/v5"
)

func newSPATestServer(t *testing.T) *echo.Echo {
	t.Helper()
	fsys := fstest.MapFS{
		"index.html":      &fstest.MapFile{Data: []byte("<!doctype html><html><body>spa-shell</body></html>")},
		"assets/app.js":   &fstest.MapFile{Data: []byte(strings.Repeat("console.log('asset chunk');\n", 80))},
		"assets/logo.png": &fstest.MapFile{Data: []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}},
	}
	e := echo.New()
	e.RouteNotFound("/*", serveSPA(fsys))
	return e
}

func spaDo(t *testing.T, e *echo.Echo, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestSPAStaticCacheHeaders(t *testing.T) {
	e := newSPATestServer(t)

	// index.html：必须每次回源校验，避免旧壳引用已删除的旧资源。
	for _, p := range []string{"/", "/review", "/some/deep/route", "/index.html"} {
		rec := spaDo(t, e, http.MethodGet, p, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", p, rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q, want no-cache", p, cc)
		}
		if rec.Header().Get("ETag") == "" {
			t.Errorf("GET %s 缺少 ETag", p)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Errorf("GET %s Content-Type = %q", p, ct)
		}
	}

	// assets/*：带内容哈希的文件长期 immutable 缓存。
	rec := spaDo(t, e, http.MethodGet, "/assets/app.js", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("asset = %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != immutableCacheControl {
		t.Fatalf("asset Cache-Control = %q, want %q", cc, immutableCacheControl)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" || strings.HasPrefix(etag, "W/") {
		t.Fatalf("asset ETag = %q", etag)
	}
	if got := rec.Header().Get("Content-Length"); got == "" {
		t.Fatal("asset 缺少 Content-Length")
	}
	if body := rec.Body.String(); !strings.Contains(body, "console.log('asset chunk')") {
		t.Fatalf("asset body 不符: %.60s", body)
	}

	// If-None-Match 命中返回 304 且保留缓存头。
	rec = spaDo(t, e, http.MethodGet, "/assets/app.js", map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("304 = %d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != immutableCacheControl || rec.Header().Get("ETag") != etag {
		t.Fatalf("304 缓存头缺失: %v", rec.Header())
	}

	// index.html 同样支持 ETag 304。
	idx := spaDo(t, e, http.MethodGet, "/", nil)
	idxETag := idx.Header().Get("ETag")
	rec = spaDo(t, e, http.MethodGet, "/some/route", map[string]string{"If-None-Match": idxETag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("index 304 = %d", rec.Code)
	}
}

func TestSPAMissingStaticReturns404(t *testing.T) {
	e := newSPATestServer(t)

	// 缺失 JS/CSS 或任何带扩展名资源必须 404，不能回退 index.html 200。
	for _, p := range []string{
		"/assets/missing.js",
		"/assets/missing.css",
		"/assets/chunk-deadbeef.js",
		"/favicon.ico",
		"/missing.png",
		"/assets/",
		"/assets",
	} {
		rec := spaDo(t, e, http.MethodGet, p, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404 (body=%.80s)", p, rec.Code, rec.Body.String())
		}
		if strings.Contains(strings.ToLower(rec.Body.String()), "<html") {
			t.Errorf("GET %s 404 不应返回 index.html", p)
		}
	}

	// 无扩展名的前端路由仍回退 index.html。
	for _, p := range []string{"/review", "/watchlist", "/some/deep/route"} {
		rec := spaDo(t, e, http.MethodGet, p, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "spa-shell") {
			t.Errorf("GET %s = %d, want 200 SPA shell", p, rec.Code)
		}
	}
}

func TestSPAGzipAndHead(t *testing.T) {
	e := newSPATestServer(t)
	plain := spaDo(t, e, http.MethodGet, "/assets/app.js", nil)
	plainETag := plain.Header().Get("ETag")

	rec := spaDo(t, e, http.MethodGet, "/assets/app.js", map[string]string{"Accept-Encoding": "gzip, deflate"})
	if rec.Code != http.StatusOK {
		t.Fatalf("gzip = %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("Vary = %q", rec.Header().Get("Vary"))
	}
	zr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	got, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gzip read: %v", err)
	}
	_ = zr.Close()
	if string(got) != plain.Body.String() {
		t.Fatal("gzip 解压内容与原文件不一致")
	}
	gzipETag := rec.Header().Get("ETag")
	if gzipETag == "" || gzipETag == plainETag {
		t.Fatalf("gzip ETag = %q, plain ETag = %q, 应区分编码", gzipETag, plainETag)
	}
	if rec.Body.Len() >= plain.Body.Len() {
		t.Errorf("gzip 后体积未变小: %d >= %d", rec.Body.Len(), plain.Body.Len())
	}

	// q=0 显式拒绝 gzip 时不压缩。
	rec = spaDo(t, e, http.MethodGet, "/assets/app.js", map[string]string{"Accept-Encoding": "gzip;q=0"})
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("q=0 不应压缩: %q", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("ETag") != plainETag {
		t.Fatalf("q=0 ETag = %q, want %q", rec.Header().Get("ETag"), plainETag)
	}

	// gzip ETag 命中 304。
	rec = spaDo(t, e, http.MethodGet, "/assets/app.js", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": gzipETag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("gzip 304 = %d", rec.Code)
	}

	// HEAD 不返回 body，但保留头部。
	rec = spaDo(t, e, http.MethodHead, "/assets/app.js", nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HEAD = %d bodylen=%d", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get("Content-Length") == "" || rec.Header().Get("Cache-Control") != immutableCacheControl {
		t.Fatalf("HEAD 头部不完整: %v", rec.Header())
	}
}
