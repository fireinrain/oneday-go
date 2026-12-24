package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

func newTestAuthService(t *testing.T, db *sql.DB) *auth.Service {
	t.Helper()
	svc := auth.NewService(auth.NewSQLRepository(db), auth.Config{
		AdminEmail: "admin@admin.com", AdminPassword: "admin123",
	})
	if err := svc.Init(context.Background()); err != nil {
		t.Fatalf("auth init: %v", err)
	}
	return svc
}

func TestAPIDocsEndpoints(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	e := NewRouter(RouterDeps{
		Config: configPtr(),
		Log:    discardLogger(),
		DB:     db,
		Auth:   newTestAuthService(t, db),
		Mounts: []RouteMount{func(api *echo.Group) {
			api.GET("/things/:id", func(c *echo.Context) error {
				return httpx.Success(c, map[string]any{"id": c.Param("id")})
			})
		}},
	})

	rec := doJSON(t, e, http.MethodGet, "/api/openapi.json", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("openapi status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("content-type = %s", ct)
	}
	var doc struct {
		OpenAPI    string                               `json:"openapi"`
		Info       map[string]any                       `json:"info"`
		Paths      map[string]map[string]map[string]any `json:"paths"`
		Components struct {
			SecuritySchemes map[string]any `json:"securitySchemes"`
			Schemas         map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.") || doc.Info["title"] == "" {
		t.Fatalf("doc header = %+v", doc.OpenAPI)
	}
	for _, p := range []string{"/api/health", "/api/auth/login", "/api/docs", "/api/openapi.json", "/api/things/{id}"} {
		if _, ok := doc.Paths[p]; !ok {
			t.Fatalf("缺少路径 %s", p)
		}
	}
	if _, ok := doc.Paths["/*"]; ok {
		t.Fatal("不应把 SPA 兜底路径写入文档")
	}
	op := doc.Paths["/api/things/{id}"]["get"]
	if op == nil {
		t.Fatalf("缺少 GET /api/things/{id}: %+v", doc.Paths["/api/things/{id}"])
	}
	params, _ := op["parameters"].([]any)
	if len(params) != 1 || params[0].(map[string]any)["name"] != "id" ||
		params[0].(map[string]any)["in"] != "path" {
		t.Fatalf("parameters = %+v", op["parameters"])
	}
	if op["security"] == nil {
		t.Fatal("受保护接口应带 security")
	}
	health := doc.Paths["/api/health"]["get"]
	if health["security"] != nil {
		t.Fatalf("公开接口不应带 security: %+v", health)
	}
	docsOp := doc.Paths["/api/docs"]["get"]
	if docsOp["security"] != nil {
		t.Fatalf("文档接口应公开: %+v", docsOp)
	}
	if doc.Components.SecuritySchemes["bearerAuth"] == nil || doc.Components.Schemas["Envelope"] == nil {
		t.Fatalf("components = %+v", doc.Components)
	}

	// /api/docs 返回 Swagger UI 页面（指向 /api/openapi.json）。
	rec = doJSON(t, e, http.MethodGet, "/api/docs", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("docs status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("docs content-type = %s", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/api/openapi.json") || !strings.Contains(body, "SwaggerUIBundle") {
		t.Fatalf("docs body = %s", body[:120])
	}
}

// 认证开启时文档端点仍公开，受保护接口仍 401。
func TestAPIDocsPublicWithAuth(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	svc := newTestAuthService(t, db)
	e := NewRouter(RouterDeps{
		Config: configPtr(), Log: discardLogger(), DB: db, Auth: svc,
		Mounts: []RouteMount{func(api *echo.Group) {
			api.GET("/protected", func(c *echo.Context) error {
				return httpx.Success(c, map[string]any{"ok": true})
			})
		}},
	})
	if rec := doJSON(t, e, http.MethodGet, "/api/openapi.json", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("openapi anonymous = %d", rec.Code)
	}
	if rec := doJSON(t, e, http.MethodGet, "/api/docs", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("docs anonymous = %d", rec.Code)
	}
	if rec := doJSON(t, e, http.MethodGet, "/api/protected", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("protected anonymous = %d", rec.Code)
	}
}
