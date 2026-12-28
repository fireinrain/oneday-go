package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/config"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	authh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/auth"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestHealthRoutes(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()

	e := NewRouter(RouterDeps{
		Config: configPtr(),
		Log:    discardLogger(),
		DB:     db,
	})

	for _, path := range []string{"/api/health", "/api/ready"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, rec.Code)
		}
		var env struct {
			Code int            `json:"code"`
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("%s decode: %v", path, err)
		}
		if env.Code != 0 || env.Data["status"] == "" {
			t.Errorf("%s envelope = %+v", path, env)
		}
	}
}

func TestNotFoundEnvelope(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()

	e := NewRouter(RouterDeps{
		Config: configPtr(),
		Log:    discardLogger(),
		DB:     db,
	})

	req := httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Code != 404 || env.Message != "资源不存在" {
		t.Errorf("envelope = %+v", env)
	}
}

// TestAuthRoutes 验证路由前缀、游客身份与权限门禁在 Echo 中的实际行为。
func TestAuthRoutes(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()

	svc := auth.NewService(auth.NewSQLRepository(db), auth.Config{
		AdminEmail:    "admin@admin.com",
		AdminPassword: "admin123",
	})
	if err := svc.Init(context.Background()); err != nil {
		t.Fatalf("auth init: %v", err)
	}

	e := NewRouter(RouterDeps{
		Config: configPtr(),
		Log:    discardLogger(),
		DB:     db,
		Auth:   svc,
	})

	// 未登录 /me 返回 guest。
	rec := doJSON(t, e, http.MethodGet, "/api/auth/me", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"role":"guest"`) {
		t.Fatalf("me(guest) = %d %s", rec.Code, rec.Body.String())
	}

	// 未登录访问受保护路由 → 401。
	if rec := doJSON(t, e, http.MethodGet, "/api/users", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("users(anonymous) = %d", rec.Code)
	}

	// 登录：会话 token 只写入 HttpOnly Cookie，不出现在响应 JSON。
	rec = doJSON(t, e, http.MethodPost, "/api/auth/login", `{"email":"admin@admin.com","password":"admin123"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("login 响应不应暴露 token: %s", rec.Body.String())
	}
	ck := sessionCookieFrom(t, rec)
	if ck == nil || ck.Value == "" {
		t.Fatalf("login 未设置会话 Cookie: %s", rec.Body.String())
	}
	if !ck.HttpOnly || ck.Path != "/" || ck.MaxAge <= 0 || ck.SameSite != http.SameSiteLaxMode {
		t.Fatalf("Cookie 安全属性不符合要求: %+v", ck)
	}
	if ck.Secure {
		t.Fatalf("明文 HTTP 测试请求不应带 Secure: %+v", ck)
	}

	// 带 Cookie 访问用户列表 → 200 且分页结构存在。
	rec = doJSON(t, e, http.MethodGet, "/api/users?page=1&page_size=20", "", ck.Value)
	if rec.Code != http.StatusOK {
		t.Fatalf("users(admin) = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"pagination"`) {
		t.Fatalf("users 响应缺少分页: %s", rec.Body.String())
	}

	// 跨站 Origin 携带 Cookie 的写请求必须被 CSRF 校验拦截，且不影响原会话。
	evil := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	evil.Header.Set("Cookie", authh.SessionCookieName+"="+ck.Value)
	evil.Header.Set("Origin", "https://evil.example")
	evilRec := httptest.NewRecorder()
	e.ServeHTTP(evilRec, evil)
	if evilRec.Code != http.StatusForbidden {
		t.Fatalf("跨站 Cookie 写请求 = %d, want 403 (%s)", evilRec.Code, evilRec.Body.String())
	}
	if rec := doJSON(t, e, http.MethodGet, "/api/users", "", ck.Value); rec.Code != http.StatusOK {
		t.Fatalf("CSRF 拦截不应破坏会话: %d", rec.Code)
	}

	// 同源登出：清除 Cookie 并吊销服务端会话。
	rec = doJSON(t, e, http.MethodPost, "/api/auth/logout", "", ck.Value)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout = %d %s", rec.Code, rec.Body.String())
	}
	if cleared := sessionCookieFrom(t, rec); cleared == nil || cleared.MaxAge >= 0 || cleared.Value != "" {
		t.Fatalf("logout 应清除会话 Cookie: %+v", cleared)
	}
	if rec := doJSON(t, e, http.MethodGet, "/api/users", "", ck.Value); rec.Code != http.StatusUnauthorized {
		t.Fatalf("users(after logout) = %d", rec.Code)
	}
}

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func doJSON(t *testing.T, e *echo.Echo, method, path, body, session string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	if session != "" {
		// 浏览器主流程走 HttpOnly Cookie；写请求附带同源 Origin 以通过 CSRF 校验。
		req.Header.Set("Cookie", authh.SessionCookieName+"="+session)
		req.Header.Set("Origin", "http://example.com")
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func sessionCookieFrom(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == authh.SessionCookieName {
			return c
		}
	}
	return nil
}

func configPtr() *config.Config {
	cfg := config.Default()
	return &cfg
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// TestGlobalAuthRequired 验证「未登录不能访问任何业务服务」，同时登录与健康检查放行。
func TestGlobalAuthRequired(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()

	svc := auth.NewService(auth.NewSQLRepository(db), auth.Config{
		AdminEmail: "admin@admin.com", AdminPassword: "admin123",
	})
	if err := svc.Init(context.Background()); err != nil {
		t.Fatalf("auth init: %v", err)
	}
	protected := func(path string) RouteMount {
		return func(api *echo.Group) {
			api.GET(path, func(c *echo.Context) error {
				return httpx.Success(c, map[string]any{"ok": true})
			})
		}
	}
	e := NewRouter(RouterDeps{
		Config: configPtr(), Log: discardLogger(), DB: db, Auth: svc,
		Mounts: []RouteMount{
			protected("/review/dates"), protected("/strategies"),
			protected("/nationaltm/groups"), protected("/ff/dates"),
		},
	})

	// 公开路径。
	if rec := doJSON(t, e, http.MethodGet, "/api/health", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("health = %d", rec.Code)
	}
	if rec := doJSON(t, e, http.MethodGet, "/api/auth/me", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("me(guest) = %d", rec.Code)
	}

	// 业务接口未登录 → 401。
	for _, p := range []string{"/api/review/dates", "/api/strategies", "/api/nationaltm/groups", "/api/ff/dates"} {
		if rec := doJSON(t, e, http.MethodGet, p, "", ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s anonymous = %d, want 401", p, rec.Code)
		}
	}

	// 登录后可访问。
	rec := doJSON(t, e, http.MethodPost, "/api/auth/login",
		`{"email":"admin@admin.com","password":"admin123"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
	}
	ck := sessionCookieFrom(t, rec)
	if ck == nil || ck.Value == "" {
		t.Fatalf("login 未设置会话 Cookie: %s", rec.Body.String())
	}
	if rec := doJSON(t, e, http.MethodGet, "/api/review/dates", "", ck.Value); rec.Code != http.StatusOK {
		t.Fatalf("review dates with cookie = %d", rec.Code)
	}
}

func TestSPAFallback(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	e := NewRouter(RouterDeps{Config: configPtr(), Log: discardLogger(), DB: db})

	// 根路径与未知前端路由都回退到内嵌 index.html。
	//
	// 仓库内是占位页、发布构建后是真实产物，故只断言「返回 HTML 且是 index.html」，
	// 不绑定具体文案，避免本地构建过前端就跑不过。
	for _, p := range []string{"/", "/review", "/some/deep/route"} {
		rec := doJSON(t, e, http.MethodGet, p, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", p, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("%s content-type = %s", p, ct)
		}
		body := strings.ToLower(rec.Body.String())
		if !strings.Contains(body, "<!doctype html") || !strings.Contains(body, "<html") {
			t.Fatalf("%s 未回退到 index.html: %.60s", p, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s Cache-Control = %q, want no-cache", p, cc)
		}
		if rec.Header().Get("ETag") == "" {
			t.Errorf("%s 缺少 ETag", p)
		}
	}

	// 缺失静态资源必须 404，不能把 index.html 当 JS/CSS 返回 200。
	for _, p := range []string{"/assets/missing.js", "/assets/missing.css", "/favicon.ico"} {
		rec := doJSON(t, e, http.MethodGet, p, "", "")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, rec.Code)
		}
		if strings.Contains(strings.ToLower(rec.Body.String()), "<html") {
			t.Errorf("%s 404 不应返回 index.html", p)
		}
	}

	// /api 下的未知路径仍是 JSON 404，不会被 SPA 吞掉。
	rec := doJSON(t, e, http.MethodGet, "/api/nope", "", "")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"code":404`) {
		t.Fatalf("api 404 = %d %s", rec.Code, rec.Body.String())
	}
}

func TestCORSDisabledByDefault(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	e := NewRouter(RouterDeps{Config: configPtr(), Log: discardLogger(), DB: db})

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("默认不应放开跨域, got %q", got)
	}
}

func TestCORSConfigured(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	cfg := config.Default()
	cfg.CORS.AllowOrigins = []string{"http://good.example"}
	e := NewRouter(RouterDeps{Config: &cfg, Log: discardLogger(), DB: db})

	call := func(origin string) string {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Header().Get("Access-Control-Allow-Origin")
	}
	if got := call("http://good.example"); got != "http://good.example" {
		t.Fatalf("允许来源 = %q", got)
	}
	if got := call("http://evil.example"); got != "" {
		t.Fatalf("未授权来源 = %q", got)
	}
}

func TestHeatListProxyPathsAreNotPublic(t *testing.T) {
	// 原第三方全网热度列表代理已停用，不再为 iframe 子资源提供免登录白名单。
	for _, path := range []string{
		"/api/hot-rank/heat-list",
		"/api/hot-rank/heat-proxy/companys/api-proxy.php",
		"/api/hot-rank/heat-proxy/js/app.js",
		"/api/hot-rank/live",
	} {
		if isPublicAPIPath(path) {
			t.Errorf("%s must stay protected by login", path)
		}
	}
}

func TestAdminRoleCannotManageUsers(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	svc := auth.NewService(auth.NewSQLRepository(db), auth.Config{
		AdminEmail: "admin@admin.com", AdminPassword: "admin123",
	})
	if err := svc.Init(context.Background()); err != nil {
		t.Fatalf("auth init: %v", err)
	}
	if _, err := svc.CreateUser(context.Background(), auth.CreateUserInput{
		Username: "manager", Email: "manager@example.com", Password: "ManagerPass!1", Role: "admin",
	}); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	e := NewRouter(RouterDeps{Config: configPtr(), Log: discardLogger(), DB: db, Auth: svc})

	login := func(email, password string) *http.Cookie {
		rec := doJSON(t, e, http.MethodPost, "/api/auth/login",
			`{"email":"`+email+`","password":"`+password+`"}`, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("login %s = %d %s", email, rec.Code, rec.Body.String())
		}
		return sessionCookieFrom(t, rec)
	}

	adminCookie := login("manager@example.com", "ManagerPass!1")
	if rec := doJSON(t, e, http.MethodGet, "/api/users", "", adminCookie.Value); rec.Code != http.StatusForbidden {
		t.Fatalf("admin GET /api/users = %d, want 403 (%s)", rec.Code, rec.Body.String())
	}
	superCookie := login("admin@admin.com", "admin123")
	if rec := doJSON(t, e, http.MethodGet, "/api/users", "", superCookie.Value); rec.Code != http.StatusOK {
		t.Fatalf("super_admin GET /api/users = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
}
