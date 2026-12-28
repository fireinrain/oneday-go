package http

import (
	"database/sql"
	"log/slog"
	"strings"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"github.com/fireinrain/oneday-go/backend/internal/config"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	"github.com/fireinrain/oneday-go/backend/internal/transport/http/handler"
	authh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/auth"
	appmw "github.com/fireinrain/oneday-go/backend/internal/transport/http/middleware"
	"github.com/fireinrain/oneday-go/backend/internal/webdist"
)

// RouteMount 把一个业务模块的路由组挂载到 /api 分组。
// 具体 Handler / Service / Provider 由 bootstrap 在 Composition Root 中装配。
type RouteMount func(api *echo.Group)

// RouterDeps 是 HTTP 接入层需要的依赖：只包含协议、中间件与已经装配好的路由。
type RouterDeps struct {
	Config *config.Config
	Log    *slog.Logger
	DB     *sql.DB
	Auth   *auth.Service
	Mounts []RouteMount
}

// NewRouter 组装 Echo 实例：错误处理、中间件顺序、健康检查、认证路由、
// 已装配的业务路由与内嵌前端兜底。
//
// 中间件顺序（外层 → 内层）：
//  1. RequestID：最先执行，后续日志和错误响应都能带上请求 ID；
//  2. Recover：兜住 panic，交给统一错误处理器；
//  3. AccessLog：记录耗时与状态；
//  4. CORS：预检请求尽早返回（仅在显式配置允许来源时启用）；
//  5. BodyLimit：限制请求体大小；
//  6. RequireUser：全站默认需要登录。
func NewRouter(deps RouterDeps) *echo.Echo {
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{Log: deps.Log}).Handle

	e.Use(middleware.RequestID())
	e.Use(middleware.Recover())
	e.Use(appmw.AccessLog(deps.Log))
	// 默认同源部署，不挂 CORS；只有显式配置允许来源时才启用。
	// Cookie 会话需要浏览器携带凭证，因此显式允许来源时开启 AllowCredentials；
	// 配置校验禁止 "*" 与凭证混用，避免任意站点读取登录态。
	if deps.Config != nil && len(deps.Config.CORS.AllowOrigins) > 0 {
		e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
			AllowOrigins:     deps.Config.CORS.AllowOrigins,
			AllowCredentials: true,
			AllowMethods:     []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowHeaders:     []string{"Authorization", "Content-Type", "X-Request-Id"},
			MaxAge:           600,
		}))
	}
	// Cookie 会话的跨站写请求校验（同源 Origin/Referer 或显式允许的 CORS 来源）。
	var allowedOrigins []string
	if deps.Config != nil {
		allowedOrigins = deps.Config.CORS.AllowOrigins
	}
	e.Use(authh.CSRFGuard(allowedOrigins...))
	if deps.Config != nil && deps.Config.Server.BodyLimitBytes > 0 {
		e.Use(middleware.BodyLimit(deps.Config.Server.BodyLimitBytes))
	}
	// 全站默认需要登录：只有登录相关与健康检查放行。
	if deps.Auth != nil {
		e.Use(authh.RequireUser(deps.Auth, isPublicAPIPath))
	}

	api := e.Group("/api")

	health := &handler.Health{DB: deps.DB}
	api.GET("/health", health.Live)
	api.GET("/ready", health.Ready)

	if deps.Auth != nil {
		authh.Register(api, deps.Auth)
	}
	for _, mount := range deps.Mounts {
		if mount != nil {
			mount(api)
		}
	}
	// 文档端点：/api/openapi.json 与 /api/docs（由已注册路由动态生成）。
	registerAPIDocs(e)

	// 前端由二进制内嵌托管；未匹配的非 API 路径回退 index.html。
	e.RouteNotFound("/*", serveSPA(webdist.FS()))

	return e
}

// isPublicAPIPath 返回无需登录的路径（登录流程与运维探活）。
func isPublicAPIPath(path string) bool {
	if !strings.HasPrefix(path, "/api/") {
		return true // 静态前端本身公开，由前端路由引导到登录页
	}
	switch path {
	case "/api/health", "/api/ready", "/api/docs", "/api/openapi.json",
		"/api/auth/login", "/api/auth/logout", "/api/auth/me":
		return true
	}
	return false
}
