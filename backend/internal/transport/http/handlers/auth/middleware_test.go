package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestPermissionMiddleware(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(auth.NewSQLRepository(db), auth.Config{
		AdminEmail: "admin@admin.com", AdminPassword: "admin123",
	})
	ctx := context.Background()
	if err := svc.Init(ctx); err != nil {
		t.Fatal(err)
	}

	viewer, err := svc.CreateUser(ctx, auth.CreateUserInput{
		Username: "viewer1", Email: "viewer1@example.com", Password: "secret1", Role: "viewer",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if viewer.Role != "viewer" {
		t.Fatalf("viewer = %+v", viewer)
	}

	viewerLogin, err := svc.Login(ctx, auth.LoginRequest{Username: "viewer1", Password: "secret1"})
	if err != nil {
		t.Fatal(err)
	}
	adminLogin, err := svc.Login(ctx, auth.LoginRequest{Email: "admin@admin.com", Password: "admin123"})
	if err != nil {
		t.Fatal(err)
	}

	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	e.GET("/protected", func(c *echo.Context) error { return c.String(200, "ok") },
		RequirePermission(svc, auth.PermUserManage))

	cases := []struct {
		name   string
		token  string
		status int
	}{
		{"anonymous", "", http.StatusUnauthorized},
		{"viewer", viewerLogin.Token, http.StatusForbidden},
		{"super_admin", adminLogin.Token, http.StatusOK},
		{"legacy", auth.LegacyToken("admin@admin.com", "admin123"), http.StatusOK},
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
