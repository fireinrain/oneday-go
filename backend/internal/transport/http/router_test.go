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
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/config"
	"github.com/fireinrain/fight-for-stock/backend/internal/modules/auth"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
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

	// 登录。
	rec = doJSON(t, e, http.MethodPost, "/api/auth/login", `{"email":"admin@admin.com","password":"admin123"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
	}
	var login struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil || login.Data.Token == "" {
		t.Fatalf("login decode: %v %s", err, rec.Body.String())
	}

	// 带 token 访问用户列表 → 200 且分页结构存在。
	rec = doJSON(t, e, http.MethodGet, "/api/users?page=1&page_size=20", "", login.Data.Token)
	if rec.Code != http.StatusOK {
		t.Fatalf("users(admin) = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"pagination"`) {
		t.Fatalf("users 响应缺少分页: %s", rec.Body.String())
	}

	// 登出后 token 失效。
	if rec := doJSON(t, e, http.MethodPost, "/api/auth/logout", "", login.Data.Token); rec.Code != http.StatusOK {
		t.Fatalf("logout = %d", rec.Code)
	}
	if rec := doJSON(t, e, http.MethodGet, "/api/users", "", login.Data.Token); rec.Code != http.StatusUnauthorized {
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

func doJSON(t *testing.T, e *echo.Echo, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	if token != "" {
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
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
	e := NewRouter(RouterDeps{
		Config: configPtr(), Log: discardLogger(), DB: db,
		Auth: svc, Store: store.New(db),
	})

	// 公开路径。
	if rec := doJSON(t, e, http.MethodGet, "/api/health", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("health = %d", rec.Code)
	}
	if rec := doJSON(t, e, http.MethodGet, "/api/auth/me", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("me(guest) = %d", rec.Code)
	}

	// 业务接口未登录 → 401。
	for _, p := range []string{"/api/review/dates", "/api/strategies", "/api/nt/groups", "/api/ff/dates"} {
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
	var login struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil || login.Data.Token == "" {
		t.Fatalf("login decode: %v", err)
	}
	if rec := doJSON(t, e, http.MethodGet, "/api/review/dates", "", login.Data.Token); rec.Code != http.StatusOK {
		t.Fatalf("review dates with token = %d", rec.Code)
	}
}

func TestSPAFallback(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	e := NewRouter(RouterDeps{Config: configPtr(), Log: discardLogger(), DB: db})

	// 根路径与未知前端路由都返回内嵌前端（仓库内为占位页）。
	for _, p := range []string{"/", "/review", "/some/deep/route"} {
		rec := doJSON(t, e, http.MethodGet, p, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", p, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("%s content-type = %s", p, ct)
		}
		if !strings.Contains(rec.Body.String(), "前端尚未构建") {
			t.Fatalf("%s body = %s", p, rec.Body.String()[:60])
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

type fakeKlineRange struct{ calls int }

func (f *fakeKlineRange) DailyKlineRange(_ context.Context, code, _, _ string) ([]marketdata.DailyBar, error) {
	f.calls++
	return []marketdata.DailyBar{{
		Code: code, Time: time.Date(2026, 1, 6, 0, 0, 0, 0, timeutil.CN),
		Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 100, Amount: 1000,
	}}, nil
}

func TestKlineFetchRequiresDataWrite(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()

	authSvc := auth.NewService(auth.NewSQLRepository(db), auth.Config{
		AdminEmail: "admin@admin.com", AdminPassword: "admin123",
	})
	if err := authSvc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES('600000','20260105',10)`); err != nil {
		t.Fatal(err)
	}
	if _, err := authSvc.CreateUser(ctx, auth.CreateUserInput{
		Username: "viewer1", Email: "viewer1@example.com", Password: "secret1", Role: "viewer",
	}); err != nil {
		t.Fatal(err)
	}

	fake := &fakeKlineRange{}
	e := NewRouter(RouterDeps{
		Config: configPtr(), Log: discardLogger(), DB: db,
		Auth: authSvc, Store: store.New(db), KlineRange: fake,
	})

	login := func(account, password string) string {
		t.Helper()
		rec := doJSON(t, e, http.MethodPost, "/api/auth/login",
			`{"email":"`+account+`","password":"`+password+`"}`, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("login %s = %d", account, rec.Code)
		}
		var body struct {
			Data struct {
				Token string `json:"token"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Data.Token == "" {
			t.Fatalf("login decode: %v", err)
		}
		return body.Data.Token
	}

	const path = "/api/stock/600000/kline?start=20260101&end=20260106"
	adminToken := login("admin@admin.com", "admin123")
	if rec := doJSON(t, e, http.MethodGet, path, "", adminToken); rec.Code != http.StatusOK {
		t.Fatalf("admin kline = %d", rec.Code)
	}
	if fake.calls != 1 {
		t.Fatalf("管理员应触发补抓, calls = %d", fake.calls)
	}

	fake.calls = 0
	viewerToken := login("viewer1@example.com", "secret1")
	// 用一个仍未覆盖的结束日，确认观察员不会触发补抓。
	rec := doJSON(t, e, http.MethodGet, "/api/stock/600000/kline?start=20260101&end=20260107", "", viewerToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer kline = %d", rec.Code)
	}
	if fake.calls != 0 {
		t.Fatalf("只读观察员不应触发补抓, calls = %d", fake.calls)
	}
	if !strings.Contains(rec.Body.String(), "error") {
		t.Fatalf("应返回未覆盖提示: %s", rec.Body.String())
	}
}
