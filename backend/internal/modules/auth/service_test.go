package auth

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/migrations"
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

func TestLegacyTokenDisabledByDefault(t *testing.T) {
	svc, db := newTestService(t)
	defer db.Close()
	p, err := svc.ResolveToken(context.Background(), LegacyToken("admin@admin.com", "admin123"))
	if err != nil {
		t.Fatal(err)
	}
	if p != nil {
		t.Fatalf("默认不应接受旧版稳定令牌: %+v", p)
	}
}

func TestLegacyTokenBlockedWithDefaultPassword(t *testing.T) {
	base, db := newTestService(t)
	defer db.Close()
	svc := NewService(base.repo, Config{
		AdminEmail: "admin@admin.com", AdminPassword: DefaultAdminPassword, AllowLegacyToken: true,
	})
	p, err := svc.ResolveToken(context.Background(), LegacyToken("admin@admin.com", DefaultAdminPassword))
	if err != nil {
		t.Fatal(err)
	}
	if p != nil {
		t.Fatalf("默认密码下即使显式开启也不应启用: %+v", p)
	}
}

func TestLegacyTokenExplicitlyEnabled(t *testing.T) {
	cfg := Config{
		AdminEmail: "admin@admin.com", AdminPassword: "StrongPass!1", AllowLegacyToken: true,
	}
	svc := NewService(nil, cfg)
	p, err := svc.ResolveToken(context.Background(), LegacyToken(cfg.AdminEmail, cfg.AdminPassword))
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

func TestLoginGuardLimits(t *testing.T) {
	clock := time.Unix(1_700_000_000, 0)
	g := NewLoginGuard(3, 5, 60*time.Second)
	g.now = func() time.Time { return clock }

	for i := 0; i < 3; i++ {
		if wait := g.RetryAfter("1.1.1.1", "Alice"); wait != 0 {
			t.Fatalf("第 %d 次前不应限流: %v", i+1, wait)
		}
		g.Fail("1.1.1.1", "Alice")
	}
	if g.RetryAfter("1.1.1.1", "alice") == 0 {
		t.Fatal("同账号达到上限后应限流（大小写不敏感）")
	}
	if g.RetryAfter("1.1.1.1", "bob") != 0 || g.RetryAfter("2.2.2.2", "alice") != 0 {
		t.Fatal("其它账号/其它 IP 不应受影响")
	}
	clock = clock.Add(61 * time.Second)
	if g.RetryAfter("1.1.1.1", "alice") != 0 {
		t.Fatal("窗口过期后应放行")
	}

	// IP 维度：5 个不同账号各失败 1 次 → 同 IP 新账号被限流。
	for i := 0; i < 5; i++ {
		g.Fail("1.1.1.1", "user"+string(rune('a'+i)))
	}
	if g.RetryAfter("1.1.1.1", "newuser") == 0 {
		t.Fatal("同 IP 达到上限后应限流")
	}
	if g.RetryAfter("2.2.2.2", "newuser") != 0 {
		t.Fatal("其它 IP 不应受影响")
	}
}

func TestLoginGuardSuccessClearsAccountOnly(t *testing.T) {
	clock := time.Unix(1_700_000_000, 0)
	g := NewLoginGuard(2, 2, 60*time.Second)
	g.now = func() time.Time { return clock }
	g.Fail("1.1.1.1", "alice")
	g.Fail("1.1.1.1", "alice")
	if g.RetryAfter("1.1.1.1", "alice") == 0 {
		t.Fatal("应限流")
	}
	g.Success("1.1.1.1", "alice")
	// 账号桶已清，但 IP 桶仍记着 2 次失败。
	if g.RetryAfter("1.1.1.1", "alice") == 0 {
		t.Fatal("IP 桶应保留到窗口结束")
	}
	clock = clock.Add(61 * time.Second)
	if g.RetryAfter("1.1.1.1", "alice") != 0 {
		t.Fatal("窗口过期后应放行")
	}
}

func TestLoginWithLimitHTTP429(t *testing.T) {
	svc, db := newTestService(t)
	defer db.Close()
	// 每次测试从空白限流状态开始，窗口内最多 2 次失败。
	svc.loginGuard = NewLoginGuard(2, 100, time.Minute)
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		if _, err := svc.LoginWithLimit(ctx, LoginRequest{Email: "admin@admin.com", Password: "bad"}, "1.1.1.1"); err == nil {
			t.Fatal("错误密码应失败")
		}
	}
	if _, err := svc.LoginWithLimit(ctx, LoginRequest{Email: "admin@admin.com", Password: "admin123"}, "1.1.1.1"); err == nil {
		t.Fatal("超过上限后即使密码正确也应被限流")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != http.StatusTooManyRequests {
		t.Fatalf("err = %v, want 429", err)
	}
	// 另一个 IP 不受影响。
	res, err := svc.LoginWithLimit(ctx, LoginRequest{Email: "admin@admin.com", Password: "admin123"}, "2.2.2.2")
	if err != nil || res.Token == "" {
		t.Fatalf("其它 IP 登录 = %+v, %v", res, err)
	}
}

func TestDefaultAdminPasswordInUse(t *testing.T) {
	ctx := context.Background()
	svc, db := newTestService(t)
	defer db.Close()

	inUse, err := svc.DefaultAdminPasswordInUse(ctx)
	if err != nil || !inUse {
		t.Fatalf("默认初始化后应检测到默认管理员密码: inUse=%v err=%v", inUse, err)
	}

	admin, err := svc.repo.FindUserByAccount(ctx, "admin@admin.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ResetPassword(ctx, admin.ID, "StrongPass!1"); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	if inUse, err := svc.DefaultAdminPasswordInUse(ctx); err != nil || inUse {
		t.Fatalf("改密后不应再告警: inUse=%v err=%v", inUse, err)
	}

	// 使用强密码初始化的全新库不应告警。
	db2, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if err := database.Migrate(ctx, db2, migrations.FS); err != nil {
		t.Fatal(err)
	}
	strong := NewService(NewSQLRepository(db2), Config{
		AdminEmail: "root@example.com", AdminPassword: "StrongPass!1",
	})
	if err := strong.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if inUse, err := strong.DefaultAdminPasswordInUse(ctx); err != nil || inUse {
		t.Fatalf("强密码初始化不应告警: inUse=%v err=%v", inUse, err)
	}
}
