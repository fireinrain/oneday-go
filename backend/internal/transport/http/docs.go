package http

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/labstack/echo/v5"
)

const (
	apiDocsTitle   = "日盈一个点 · 复盘与选股回测"
	apiDocsVersion = "1.0.0"
)

// apiDocsHTML 是 /api/docs 的 Swagger UI 页面，数据来自 /api/openapi.json。
// 与 Python FastAPI 默认文档页对齐（同样通过 CDN 加载 Swagger UI）。
const apiDocsHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>日盈一个点 · API 文档</title>
  <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = function () {
      window.ui = SwaggerUIBundle({
        url: '/api/openapi.json',
        dom_id: '#swagger-ui',
        deepLinking: true,
        presets: [SwaggerUIBundle.presets.apis],
      });
    };
  </script>
</body>
</html>
`

var docsMethods = map[string]bool{
	"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HEAD": true, "OPTIONS": true,
}

// registerAPIDocs 注册 /api/openapi.json 与 /api/docs（对应 Python FastAPI 自带文档端点）。
// 文档内容由 Router 实际注册的路由动态生成；必须在所有业务路由挂载后调用。
func registerAPIDocs(e *echo.Echo) {
	var (
		once sync.Once
		doc  []byte
	)
	build := func() []byte {
		once.Do(func() { doc = buildOpenAPI(e) })
		return doc
	}
	e.GET("/api/openapi.json", func(c *echo.Context) error {
		return c.Blob(http.StatusOK, "application/json; charset=utf-8", build())
	})
	e.GET("/api/docs", func(c *echo.Context) error {
		return c.HTML(http.StatusOK, apiDocsHTML)
	})
}

// buildOpenAPI 汇总所有已注册的 /api 路由，生成 OpenAPI 3.0.3 文档。
func buildOpenAPI(e *echo.Echo) []byte {
	paths := make(map[string]map[string]any)
	tags := make(map[string]bool)

	for _, r := range e.Router().Routes() {
		method := strings.ToUpper(r.Method)
		if !docsMethods[method] || !strings.HasPrefix(r.Path, "/api/") {
			continue
		}
		path := openAPIPath(r.Path)
		tag := tagOfPath(path)
		tags[tag] = true

		access := routeAccessFor(method, r.Path)
		desc := "认证：" + accessDescription(access) + "。"
		op := map[string]any{
			"tags":                  []string{tag},
			"summary":               method + " " + r.Path,
			"description":           desc,
			"operationId":           operationID(method, path),
			"x-required-permission": access.Permission,
			"responses":             responsesFor(method, r.Path),
		}
		if access.OptionalPermission != "" {
			op["x-optional-permission"] = access.OptionalPermission
		}
		if params := pathParameters(r.Path); len(params) > 0 {
			op["parameters"] = params
		}
		if access.Permission != "public" {
			op["security"] = []map[string][]string{
				{"cookieAuth": {}},
				{"bearerAuth": {}},
			}
		}
		if method == "POST" || method == "PUT" || method == "PATCH" || method == "DELETE" {
			if ref := requestSchemaFor(method, r.Path); ref != "" {
				op["requestBody"] = map[string]any{
					"required": true,
					"content": map[string]any{
						"application/json": map[string]any{
							"schema": map[string]any{"$ref": ref},
						},
					},
				}
			}
		}
		if paths[path] == nil {
			paths[path] = map[string]any{}
		}
		paths[path][strings.ToLower(method)] = op
	}

	tagList := make([]string, 0, len(tags))
	for t := range tags {
		tagList = append(tagList, t)
	}
	sort.Strings(tagList)
	tagObjs := make([]map[string]string, 0, len(tagList))
	for _, t := range tagList {
		tagObjs = append(tagObjs, map[string]string{"name": t})
	}

	doc := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       apiDocsTitle,
			"description": "日盈一个点 · A 股复盘与选股回测系统 API。所有 /api/* 接口（除健康检查、登录流程与本文档端点）都需要登录：浏览器使用登录接口下发的 HttpOnly 会话 Cookie（写请求需同源 Origin/Referer 防 CSRF）；API 客户端也可在 Authorization 头中携带 Bearer token。统一成功响应信封为 {code, message, data}，失败响应额外携带 request_id；分页 data 为 {items, pagination}。各接口的权限点见 operation 上的 x-required-permission；完整契约以仓库 docs/api/openapi.yaml 为准，本端点由同一生成器输出。",
			"version":     apiDocsVersion,
		},
		"servers": []map[string]string{{"url": "/"}},
		"tags":    tagObjs,
		"paths":   paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"cookieAuth": map[string]any{
					"type":        "apiKey",
					"in":          "cookie",
					"name":        "ffs_session",
					"description": "浏览器登录会话：POST /api/auth/login 成功后将 token 写入 HttpOnly Cookie，响应体不返回 token。写请求还需要同源 Origin/Referer（或显式允许的 CORS 来源）通过 CSRF 校验。",
				},
				"bearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "token",
					"description":  "API 客户端可选认证方式：Authorization: Bearer <session token>（会话 token 由登录接口写入 HttpOnly Cookie，不在响应体返回；测试/脚本可直接使用）。",
				},
			},
			"schemas": openAPISchemas(),
		},
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return []byte(`{"openapi":"3.0.3"}`)
	}
	return b
}

// openAPIPath 把 Echo 路径参数（:tid）转为 OpenAPI 形式（{tid}）。
func openAPIPath(path string) string {
	segs := strings.Split(path, "/")
	for i, seg := range segs {
		if strings.HasPrefix(seg, ":") {
			segs[i] = "{" + strings.TrimPrefix(seg, ":") + "}"
		}
	}
	return strings.Join(segs, "/")
}

func pathParameters(path string) []map[string]any {
	segs := strings.Split(path, "/")
	out := make([]map[string]any, 0)
	for _, seg := range segs {
		if !strings.HasPrefix(seg, ":") {
			continue
		}
		out = append(out, map[string]any{
			"name":     strings.TrimPrefix(seg, ":"),
			"in":       "path",
			"required": true,
			"schema":   map[string]any{"type": "string"},
		})
	}
	return out
}

func tagOfPath(path string) string {
	rest := strings.TrimPrefix(path, "/api/")
	if i := strings.Index(rest, "/"); i >= 0 {
		rest = rest[:i]
	}
	if rest == "" {
		return "api"
	}
	return rest
}

func operationID(method, path string) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(method))
	for _, seg := range strings.Split(path, "/") {
		if seg == "" {
			continue
		}
		seg = strings.Trim(seg, "{}")
		var clean strings.Builder
		for _, r := range seg {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				clean.WriteRune(r)
			} else {
				clean.WriteByte('_')
			}
		}
		b.WriteString("_")
		b.WriteString(clean.String())
	}
	return b.String()
}

func accessDescription(access routeAccess) string {
	switch access.Permission {
	case "public":
		return "公开，无需登录"
	case "authenticated":
		if access.OptionalPermission != "" {
			return "需要登录；拥有 " + access.OptionalPermission + " 时启用额外写操作（如补抓）"
		}
		return "需要登录，无额外权限点"
	default:
		return "需要登录且具备权限点 " + access.Permission
	}
}

func errorResponse(desc string) map[string]any {
	return map[string]any{
		"description": desc,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{"$ref": "#/components/schemas/ErrorEnvelope"},
			},
		},
	}
}

func responsesFor(method, path string) map[string]any {
	ok := map[string]any{
		"description": "成功（统一信封 {code:0, message, data}）",
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{"$ref": "#/components/schemas/Envelope"},
			},
		},
	}
	out := map[string]any{
		"200": ok,
		"400": errorResponse("参数错误或请求体格式错误"),
	}
	if !isPublicAPIPath(path) {
		out["401"] = errorResponse("未登录或会话失效")
		out["403"] = errorResponse("权限不足")
	}
	out["422"] = errorResponse("参数校验失败")
	out["429"] = errorResponse("请求过于频繁或任务队列已满")
	out["503"] = errorResponse("依赖不可用或服务正在关闭")
	return out
}
