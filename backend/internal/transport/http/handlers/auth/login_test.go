package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestLoginRateLimitHTTP(t *testing.T) {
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
		AdminEmail: "admin@admin.com", AdminPassword: "admin123",
		LoginMaxFails: 2, LoginIPMaxFails: 100, LoginWindow: time.Minute,
	})
	if err := svc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), svc)

	post := func(ip, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		req.Header.Set("X-Forwarded-For", ip+", 127.0.0.1")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}

	for i := 0; i < 2; i++ {
		if rec := post("1.2.3.4", `{"email":"admin@admin.com","password":"bad"}`); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password #%d = %d", i+1, rec.Code)
		}
	}
	rec := post("1.2.3.4", `{"email":"admin@admin.com","password":"admin123"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("limited = %d %s", rec.Code, rec.Body.String())
	}
	var env httpx.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Code != 429 ||
		!strings.Contains(env.Message, "登录尝试过多") {
		t.Fatalf("envelope = %+v", env)
	}
	// 其它 IP 不受影响。
	if rec := post("5.6.7.8", `{"email":"admin@admin.com","password":"admin123"}`); rec.Code != http.StatusOK {
		t.Fatalf("other ip = %d %s", rec.Code, rec.Body.String())
	}
}
