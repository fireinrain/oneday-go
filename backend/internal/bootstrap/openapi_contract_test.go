package bootstrap

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/fireinrain/oneday-go/backend/internal/config"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/klinefill"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	httptransport "github.com/fireinrain/oneday-go/backend/internal/transport/http"
)

const openAPIContractPath = "../../../docs/api/openapi.yaml"

// TestOpenAPIContract 校验签入的 docs/api/openapi.yaml 与完整路由装配生成的
// /api/openapi.json 完全一致：
//   - 新增/删除/修改路由后必须同步更新契约；
//   - 每个写路由必须显式建模请求体，或显式标记为无请求体（不能落入 JsonObject 占位）；
//   - 每个路由必须有权限声明（不能是 unclassified）。
//
// 更新契约：在 backend 下运行 `make openapi`（即 UPDATE_OPENAPI=1 go test ...）。
func TestOpenAPIContract(t *testing.T) {
	ctx := context.Background()
	cfg := config.Default()
	cfg.Data.Dir = t.TempDir()
	cfg.Cache.Enabled = false
	cfg.Scheduler.Enabled = false

	dbh, err := openDatabase(ctx, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dbh.DB.Close() }()

	authSvc := auth.NewService(auth.NewSQLRepository(dbh.DB), auth.Config{
		AdminEmail: "admin@admin.com", AdminPassword: "admin123",
	})
	if err := authSvc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	dataStore := store.New(dbh.DB)
	dataStore.SetDialect(dbh.Dialect)

	in := wireInfra(&cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), dbh.DB, dataStore, authSvc)
	fake := &fakeKlineRange{}
	in.klineRange = fake
	in.klineFill = klinefill.New(dataStore, fake)
	wiring := wireModules(in)
	e := httptransport.NewRouter(httptransport.RouterDeps{
		Config: &cfg, Log: in.log, DB: dbh.DB, Auth: authSvc, Mounts: wiring.routes,
	})

	rec := doJSON(t, e, http.MethodGet, "/api/openapi.json", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("openapi status = %d body=%s", rec.Code, rec.Body.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("解析 openapi.json: %v", err)
	}

	// 所有已注册 /api 路由都必须出现在文档中（SPA 兜底路径除外）。
	paths, _ := doc["paths"].(map[string]any)
	for _, r := range e.Router().Routes() {
		if !strings.HasPrefix(r.Path, "/api/") || strings.Contains(r.Path, "*") {
			continue
		}
		if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodPut &&
			r.Method != http.MethodPatch && r.Method != http.MethodDelete && r.Method != http.MethodHead &&
			r.Method != http.MethodOptions {
			continue
		}
		path := strings.ReplaceAll(r.Path, ":", "{")
		segs := strings.Split(path, "/")
		for i, seg := range segs {
			if strings.HasPrefix(seg, "{") && !strings.HasSuffix(seg, "}") {
				segs[i] = seg + "}"
			}
		}
		path = strings.Join(segs, "/")
		item, ok := paths[path].(map[string]any)
		if !ok {
			t.Fatalf("路由 %s 未出现在 OpenAPI paths 中", path)
		}
		if _, ok := item[strings.ToLower(r.Method)].(map[string]any); !ok {
			t.Fatalf("路由 %s %s 未出现在 OpenAPI 中", r.Method, path)
		}
	}

	// 每个 operation 必须有权限声明，写路由必须已显式建模请求体。
	for path, rawItem := range paths {
		item, _ := rawItem.(map[string]any)
		for methodKey, rawOp := range item {
			op, _ := rawOp.(map[string]any)
			method := strings.ToUpper(methodKey)
			perm, _ := op["x-required-permission"].(string)
			if perm == "" || perm == "unclassified" {
				t.Errorf("%s %s 缺少有效权限声明: %q", method, path, perm)
			}
			if method != "POST" && method != "PUT" && method != "PATCH" && method != "DELETE" {
				continue
			}
			if body, ok := op["requestBody"].(map[string]any); ok {
				ref := requestBodyRef(body)
				if ref == "" || ref == "#/components/schemas/JsonObject" {
					t.Errorf("%s %s 请求体未显式建模: %q", method, path, ref)
				}
			}
		}
	}

	out, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatalf("渲染 YAML: %v", err)
	}
	header := []byte("# 由 backend `make openapi` 自动生成，请勿手工编辑。\n" +
		"# 契约来源：Echo 实际注册路由 + transport/http OpenAPI 生成器；\n" +
		"# 校验：go test ./internal/bootstrap -run '^TestOpenAPIContract$'。\n")
	wantYAML := append(header, out...)

	if os.Getenv("UPDATE_OPENAPI") == "1" {
		if err := os.MkdirAll(filepath.Dir(openAPIContractPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(openAPIContractPath, wantYAML, 0o644); err != nil {
			t.Fatalf("写入 %s: %v", openAPIContractPath, err)
		}
		t.Logf("已更新 %s", openAPIContractPath)
		return
	}

	gotYAML, err := os.ReadFile(openAPIContractPath)
	if err != nil {
		t.Fatalf("读取 %s: %v；请运行 `make openapi` 生成契约", openAPIContractPath, err)
	}
	// YAML 与 JSON 都归一化为 JSON 后再做语义比较，避免格式/键顺序差异造成误报。
	gotDoc, err := normalizeYAML(t, gotYAML)
	if err != nil {
		t.Fatalf("解析 %s: %v", openAPIContractPath, err)
	}
	wantDoc, err := normalizeJSON(t, rec.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotDoc, wantDoc) {
		t.Errorf("%s 与运行时 /api/openapi.json 不一致；请在 backend 下运行 `make openapi` 更新契约", openAPIContractPath)
	}
}

func requestBodyRef(body map[string]any) string {
	content, _ := body["content"].(map[string]any)
	media, _ := content["application/json"].(map[string]any)
	schema, _ := media["schema"].(map[string]any)
	ref, _ := schema["$ref"].(string)
	return ref
}

func normalizeYAML(t *testing.T, src []byte) (any, error) {
	t.Helper()
	var doc any
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, err
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return normalizeJSON(t, b)
}

func normalizeJSON(t *testing.T, src []byte) (any, error) {
	t.Helper()
	var doc any
	if err := json.Unmarshal(src, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}
