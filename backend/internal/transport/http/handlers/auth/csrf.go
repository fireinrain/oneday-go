package auth

import (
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
	scheme := "http"
	if req.TLS != nil {
		scheme = "https"
	} else if proto := req.Header.Get("X-Forwarded-Proto"); proto != "" {
		first := strings.TrimSpace(strings.Split(proto, ",")[0])
		if strings.EqualFold(first, "https") {
			scheme = "https"
		}
	}
	return strings.EqualFold(u.Scheme, scheme) && strings.EqualFold(u.Host, req.Host)
}
