package auth

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

type countingRepo struct {
	Repository
	sessions int32
	users    int32
}

func (r *countingRepo) GetSession(ctx context.Context, tokenHash string) (*Session, error) {
	atomic.AddInt32(&r.sessions, 1)
	return r.Repository.GetSession(ctx, tokenHash)
}

func (r *countingRepo) GetUser(ctx context.Context, id int64) (*User, error) {
	atomic.AddInt32(&r.users, 1)
	return r.Repository.GetUser(ctx, id)
}

// TestResolveTokenCacheAndInvalidation 断言：重复解析同一 token 只查一次库；
// 登出/改密/停用用户后缓存必须立即失效。
func TestResolveTokenCacheAndInvalidation(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	repo := &countingRepo{Repository: NewSQLRepository(db)}
	svc := NewService(repo, Config{AdminEmail: "admin@admin.com", AdminPassword: "admin123"})
	ctx := context.Background()
	if err := svc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Login(ctx, LoginRequest{Email: "admin@admin.com", Password: "admin123"})
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 3; i++ {
		p, err := svc.ResolveToken(ctx, res.Token)
		if err != nil || p == nil || p.Email != "admin@admin.com" {
			t.Fatalf("ResolveToken #%d = %+v, %v", i, p, err)
		}
	}
	if repo.sessions != 1 || repo.users != 1 {
		t.Fatalf("缓存命中应只查一次库: sessions=%d users=%d", repo.sessions, repo.users)
	}

	if err := svc.Logout(ctx, res.Token); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ResolveToken(ctx, res.Token); p != nil {
		t.Fatal("登出后缓存必须失效")
	}
	if repo.sessions != 2 {
		t.Fatalf("登出后应重新查库确认会话已删: sessions=%d", repo.sessions)
	}

	// 停用用户后其已有会话的主体缓存应立即失效。
	res2, err := svc.Login(ctx, LoginRequest{Email: "admin@admin.com", Password: "admin123"})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ResolveToken(ctx, res2.Token); p == nil {
		t.Fatal("登录后应能解析")
	}
	if _, err := svc.CreateUser(ctx, CreateUserInput{Username: "bob", Email: "bob@example.com", Password: "secret1", Role: "viewer"}); err != nil {
		t.Fatal(err)
	}
	bobRes, err := svc.Login(ctx, LoginRequest{Email: "bob@example.com", Password: "secret1"})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ResolveToken(ctx, bobRes.Token); p == nil || p.Username != "bob" {
		t.Fatalf("bob 应能解析: %+v", p)
	}
	u, err := repo.FindUserByAccount(ctx, "bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	disabled := "disabled"
	if _, err := svc.UpdateUser(ctx, u.ID, UpdateUserInput{Status: &disabled}); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ResolveToken(ctx, bobRes.Token); p != nil {
		t.Fatal("停用用户后缓存主体应立即失效")
	}
}
