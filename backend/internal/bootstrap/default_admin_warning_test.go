package bootstrap

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestWarnDefaultAdminPassword(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(auth.NewSQLRepository(db), auth.Config{
		AdminEmail: "admin@admin.com", AdminPassword: auth.DefaultAdminPassword,
	})
	if err := svc.Init(ctx); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	warnDefaultAdminPassword(ctx, svc, log)
	if !strings.Contains(buf.String(), "默认密码") {
		t.Fatalf("默认密码启动告警日志缺失: %s", buf.String())
	}
	if strings.Contains(buf.String(), auth.DefaultAdminPassword) {
		t.Fatalf("告警日志不应输出密码明文: %s", buf.String())
	}

	u, err := auth.NewSQLRepository(db).FindUserByAccount(ctx, "admin@admin.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ResetPassword(ctx, u.ID, "StrongPass!1"); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	warnDefaultAdminPassword(ctx, svc, log)
	if strings.Contains(buf.String(), "默认密码") {
		t.Fatalf("改密后不应再输出默认密码告警: %s", buf.String())
	}
}
