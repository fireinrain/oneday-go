package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newAuthTestEcho(t *testing.T, cfg auth.Config) *echo.Echo {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	cfg.AdminEmail = "admin@admin.com"
	cfg.AdminPassword = "admin123"
	svc := auth.NewService(auth.NewSQLRepository(db), cfg)
	if err := svc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), svc)
	return e
}

func loginRecorder(t *testing.T, e *echo.Echo, extraHeaders map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login",
		strings.NewReader(`{"email":"admin@admin.com","password":"admin123"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
	}
	return rec
}

func findSessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName {
			return c
		}
	}
	return nil
}

func TestSessionCookieSecurity(t *testing.T) {
	e := newAuthTestEcho(t, auth.Config{})
	rec := loginRecorder(t, e, nil)
	if strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("登录响应不应暴露 token: %s", rec.Body.String())
	}
	ck := findSessionCookie(rec)
	if ck == nil || ck.Value == "" {
		t.Fatalf("登录未设置会话 Cookie: %s", rec.Body.String())
	}
	if !ck.HttpOnly || ck.Secure || ck.Path != "/" || ck.SameSite != http.SameSiteLaxMode || ck.MaxAge != auth.SessionDays*24*3600 {
		t.Fatalf("Cookie 属性不符合要求: %+v", ck)
	}

	// Cookie 可直接用于身份解析。
	req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.Header.Set("Cookie", SessionCookieName+"="+ck.Value)
	meRec := httptest.NewRecorder()
	e.ServeHTTP(meRec, req)
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"role":"super_admin"`) {
		t.Fatalf("me(cookie) = %d %s", meRec.Code, meRec.Body.String())
	}

	// HTTPS（反向代理头）自动附加 Secure。
	httpsRec := loginRecorder(t, e, map[string]string{"X-Forwarded-Proto": "https"})
	httpsCK := findSessionCookie(httpsRec)
	if httpsCK == nil || !httpsCK.Secure {
		t.Fatalf("HTTPS 登录 Cookie 应带 Secure: %+v", httpsCK)
	}

	// 同源登出：清 Cookie 并吊销会话。
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutReq.Header.Set("Cookie", SessionCookieName+"="+ck.Value)
	logoutReq.Header.Set("Origin", "http://example.com")
	logoutRec := httptest.NewRecorder()
	e.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("logout = %d %s", logoutRec.Code, logoutRec.Body.String())
	}
	cleared := findSessionCookie(logoutRec)
	if cleared == nil || cleared.Value != "" || cleared.MaxAge >= 0 || !cleared.HttpOnly {
		t.Fatalf("logout 应清除 Cookie: %+v", cleared)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.Header.Set("Cookie", SessionCookieName+"="+ck.Value)
	meRec = httptest.NewRecorder()
	e.ServeHTTP(meRec, req)
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"role":"guest"`) {
		t.Fatalf("logout 后旧 Cookie 应为 guest: %d %s", meRec.Code, meRec.Body.String())
	}
}

func TestSessionCookieSecureViaCloudflareVisitor(t *testing.T) {
	e := newAuthTestEcho(t, auth.Config{})
	rec := loginRecorder(t, e, map[string]string{
		// 生产链路常见情况：内层代理把 X-Forwarded-Proto 覆盖成 http，
		// 但 Cloudflare 的 CF-Visitor 仍记录浏览器侧为 https。
		"X-Forwarded-Proto": "http",
		"CF-Visitor":        `{"scheme":"https"}`,
	})
	ck := findSessionCookie(rec)
	if ck == nil || !ck.Secure {
		t.Fatalf("Cloudflare HTTPS 访问时应设置 Secure Cookie: %+v", ck)
	}
}

func TestCSRFGuard(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	handler := func(c *echo.Context) error { return c.NoContent(http.StatusOK) }
	mw := CSRFGuard("https://allowed.example")
	e.GET("/get", handler, mw)
	e.POST("/write", handler, mw)

	cases := []struct {
		name    string
		method  string
		path    string
		cookie  string
		headers map[string]string
		want    int
	}{
		{"no cookie no origin", http.MethodPost, "/write", "", nil, http.StatusOK},
		{"cookie missing origin", http.MethodPost, "/write", "x", nil, http.StatusForbidden},
		{"cookie forged origin", http.MethodPost, "/write", "x", map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"cookie same origin", http.MethodPost, "/write", "x", map[string]string{"Origin": "http://example.com"}, http.StatusOK},
		{"cookie same origin referer", http.MethodPost, "/write", "x", map[string]string{"Referer": "http://example.com/watchlist"}, http.StatusOK},
		{"cookie https proxy", http.MethodPost, "/write", "x", map[string]string{"Origin": "https://example.com", "X-Forwarded-Proto": "https"}, http.StatusOK},
		{"cookie cloudflare https over internal http", http.MethodPost, "/write", "x", map[string]string{"Origin": "https://example.com", "X-Forwarded-Proto": "http", "CF-Visitor": `{"scheme":"https"}`}, http.StatusOK},
		{"cookie cloudflare http mismatch", http.MethodPost, "/write", "x", map[string]string{"Origin": "https://example.com", "CF-Visitor": `{"scheme":"http"}`}, http.StatusForbidden},
		{"cookie cloudflare forged origin", http.MethodPost, "/write", "x", map[string]string{"Origin": "https://evil.example", "CF-Visitor": `{"scheme":"https"}`}, http.StatusForbidden},
		{"cookie allowed cors origin", http.MethodPost, "/write", "x", map[string]string{"Origin": "https://allowed.example"}, http.StatusOK},
		{"bearer bypass", http.MethodPost, "/write", "x", map[string]string{"Origin": "https://evil.example", "Authorization": "Bearer abc"}, http.StatusOK},
		{"safe method cookie", http.MethodGet, "/get", "x", map[string]string{"Origin": "https://evil.example"}, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.cookie != "" {
				req.Header.Set("Cookie", SessionCookieName+"="+tc.cookie)
			}
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d, body=%s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}
