package auth

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

// 由 Python 的 hashlib.pbkdf2_hmac("sha256", "test1234", bytes.fromhex(salt), 200000) 生成。
const pythonVector = "pbkdf2_sha256$200000$00112233445566778899aabbccddeeff$8157d9615c81968762f5c0a53fbbefddd3e2397e7d03fbe3c96885ea216ed5fc"

func TestPasswordCompatibility(t *testing.T) {
	if !VerifyPassword("test1234", pythonVector) {
		t.Fatal("应能校验 Python 生成的 PBKDF2 哈希")
	}
	if VerifyPassword("wrong", pythonVector) {
		t.Fatal("错误密码不应通过")
	}
	if VerifyPassword("test1234", "plain$text") {
		t.Fatal("非法格式应按密码错误处理")
	}

	hash, err := HashPassword("test1234")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword("test1234", hash) {
		t.Fatal("自生成哈希应可通过校验")
	}
	if !strings.HasPrefix(hash, "pbkdf2_sha256$200000$") {
		t.Fatalf("哈希格式不兼容: %s", hash)
	}
}

func TestLegacyToken(t *testing.T) {
	svc := NewService(nil, Config{AdminEmail: "admin@admin.com", AdminPassword: "admin123"})
	p, err := svc.ResolveToken(context.Background(), LegacyToken("admin@admin.com", "admin123"))
	if err != nil {
		t.Fatal(err)
	}
	if p == nil || p.Role != "super_admin" || !p.IsLegacy || !p.Has(PermUserManage) {
		t.Fatalf("legacy token principal = %+v", p)
	}
}

func TestLoginSessionFlow(t *testing.T) {
	svc, db := newTestService(t)
	defer db.Close()
	ctx := context.Background()

	res, err := svc.Login(ctx, LoginRequest{Email: "admin@admin.com", Password: "admin123"})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if res.Token == "" || res.Role != "super_admin" || !res.IsSuperAdmin {
		t.Fatalf("login response = %+v", res)
	}

	p, err := svc.ResolveToken(ctx, res.Token)
	if err != nil || p == nil || p.Email != "admin@admin.com" {
		t.Fatalf("ResolveToken = %+v, %v", p, err)
	}

	if _, err := svc.Login(ctx, LoginRequest{Email: "admin@admin.com", Password: "bad"}); err == nil {
		t.Fatal("错误密码应返回 401")
	}

	if err := svc.Logout(ctx, res.Token); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if p, _ := svc.ResolveToken(ctx, res.Token); p != nil {
		t.Fatal("登出后 token 应失效")
	}

	// 过期会话。
	res2, err := svc.Login(ctx, LoginRequest{Email: "admin@admin.com", Password: "admin123"})
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	if p, _ := svc.ResolveToken(ctx, res2.Token); p != nil {
		t.Fatal("过期 token 应失效")
	}
}

func TestPermissionMiddleware(t *testing.T) {
	svc, db := newTestService(t)
	defer db.Close()
	ctx := context.Background()

	viewer, err := svc.CreateUser(ctx, CreateUserInput{
		Username: "viewer1", Email: "viewer1@example.com", Password: "secret1", Role: "viewer",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if viewer.Role != "viewer" {
		t.Fatalf("viewer = %+v", viewer)
	}

	viewerLogin, err := svc.Login(ctx, LoginRequest{Username: "viewer1", Password: "secret1"})
	if err != nil {
		t.Fatal(err)
	}
	adminLogin, err := svc.Login(ctx, LoginRequest{Email: "admin@admin.com", Password: "admin123"})
	if err != nil {
		t.Fatal(err)
	}

	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	e.GET("/protected", func(c *echo.Context) error { return c.String(200, "ok") },
		RequirePermission(svc, PermUserManage))

	cases := []struct {
		name   string
		token  string
		status int
	}{
		{"anonymous", "", http.StatusUnauthorized},
		{"viewer", viewerLogin.Token, http.StatusForbidden},
		{"super_admin", adminLogin.Token, http.StatusOK},
		{"legacy", LegacyToken("admin@admin.com", "admin123"), http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tc.token != "" {
				req.Header.Set(echo.HeaderAuthorization, "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d, body=%s", rec.Code, tc.status, rec.Body.String())
			}
		})
	}
}

func TestUserManagementGuards(t *testing.T) {
	svc, db := newTestService(t)
	defer db.Close()
	ctx := context.Background()

	admin, err := svc.repo.FindUserByAccount(ctx, "admin@admin.com")
	if err != nil {
		t.Fatal(err)
	}

	// 内置超级管理员不可降权、停用、删除。
	superRole := "viewer"
	if _, err := svc.UpdateUser(ctx, admin.ID, UpdateUserInput{Role: &superRole}); err == nil {
		t.Fatal("内置管理员降权应失败")
	}
	disabled := "disabled"
	if _, err := svc.UpdateUser(ctx, admin.ID, UpdateUserInput{Status: &disabled}); err == nil {
		t.Fatal("内置管理员停用应失败")
	}
	if err := svc.DeleteUser(ctx, admin.ID, &Principal{ID: 999}); err == nil {
		t.Fatal("内置管理员删除应失败")
	}
	if err := svc.DeleteUser(ctx, admin.ID, &Principal{ID: admin.ID}); err == nil {
		t.Fatal("删除当前登录用户应失败")
	}

	// 重置密码会吊销会话。
	login, err := svc.Login(ctx, LoginRequest{Email: "admin@admin.com", Password: "admin123"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ResetPassword(ctx, admin.ID, "newpass1"); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	if p, _ := svc.ResolveToken(ctx, login.Token); p != nil {
		t.Fatal("改密后旧会话应失效")
	}
	if _, err := svc.Login(ctx, LoginRequest{Email: "admin@admin.com", Password: "newpass1"}); err != nil {
		t.Fatalf("新密码登录: %v", err)
	}
}

func newTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	svc := NewService(NewSQLRepository(db), Config{
		AdminEmail:    "admin@admin.com",
		AdminPassword: "admin123",
	})
	if err := svc.Init(context.Background()); err != nil {
		t.Fatalf("init: %v", err)
	}
	return svc, db
}
