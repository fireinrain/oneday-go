package auth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
)

// CSRFGuard 防御 Cookie 会话带来的跨站请求伪造：
//   - 安全方法（GET/HEAD/OPTIONS/TRACE）直接放行；
//   - 使用显式 Authorization 头的请求不依赖环境凭证，直接放行；
//   - 未携带会话 Cookie 的请求没有可被利用的登录态，放行（由后续登录校验返回 401）；
//   - 携带会话 Cookie 的写请求必须携带同源 Origin（或 Referer），否则 403。
//
// 配合 SameSite=Lax 的 HttpOnly Cookie 使用；allowedOrigins 来自 cors.allow_origins，
// 仅用于显式配置的跨源前端（同源部署默认为空）。
func CSRFGuard(allowedOrigins ...string) echo.MiddlewareFunc {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if norm := normalizeOrigin(o); norm != "" {
			allowed[norm] = true
		}
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			req := c.Request()
			switch req.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
				return next(c)
			}
			if TokenFrom(req.Header.Get(echo.HeaderAuthorization)) != "" {
				return next(c)
			}
			if _, err := req.Cookie(SessionCookieName); err != nil {
				return next(c)
			}
			origin := req.Header.Get("Origin")
			if origin == "" {
				if ref := req.Header.Get("Referer"); ref != "" {
					if u, err := url.Parse(ref); err == nil {
						origin = u.Scheme + "://" + u.Host
					}
				}
			}
			if origin == "" {
				return apperr.Forbidden("跨站请求校验失败：缺少 Origin/Referer")
			}
			if !originAllowed(req, origin, allowed) {
				return apperr.Forbidden("跨站请求校验失败：来源不受信任")
			}
			return next(c)
		}
	}
}

func normalizeOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(strings.TrimRight(raw, "/")))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

func originAllowed(req *http.Request, origin string, allowed map[string]bool) bool {
	norm := normalizeOrigin(origin)
	if norm == "" || norm == "null" {
		return false
	}
	if allowed[norm] {
		return true
	}
	u, err := url.Parse(norm)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Scheme, requestScheme(req)) && strings.EqualFold(u.Host, req.Host)
}

// requestScheme 推断浏览器侧实际使用的协议。
// 优先级：直连 TLS → Cloudflare CF-Visitor → X-Forwarded-Proto → http。
// 双层反向代理（例如 Cloudflare/宿主机终止 TLS 后再交给容器内 Nginx）中，
// 内层若把 X-Forwarded-Proto 覆盖成自身的 http，会让 HTTPS 同源写请求被误判为跨站；
// CF-Visitor 由 Cloudflare 按客户端实际协议写入，优先采用可避免该误判。
func requestScheme(req *http.Request) string {
	if req.TLS != nil {
		return "https"
	}
	if scheme := cfVisitorScheme(req.Header.Get("CF-Visitor")); scheme != "" {
		return scheme
	}
	if proto := firstForwardedValue(req.Header.Get("X-Forwarded-Proto")); proto != "" {
		return proto
	}
	return "http"
}

func firstForwardedValue(raw string) string {
	if raw == "" {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(strings.Split(raw, ",")[0]))
}

func cfVisitorScheme(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var visitor struct {
		Scheme string `json:"scheme"`
	}
	if err := json.Unmarshal([]byte(raw), &visitor); err != nil {
		return ""
	}
	switch scheme := strings.ToLower(strings.TrimSpace(visitor.Scheme)); scheme {
	case "http", "https":
		return scheme
	default:
		return ""
	}
}
