package auth

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// principalKey 是请求上下文里的主体键（仅限单次请求生命周期）。
const principalKey = "auth.principal"

// SessionCookieName 是承载登录会话的 HttpOnly Cookie 名。
const SessionCookieName = "ffs_session"

// Handler 是认证与用户管理的 HTTP 处理器。
type Handler struct {
	svc *auth.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *auth.Service) *Handler {
	return &Handler{svc: svc}
}

// TokenFrom returns 从 Authorization 头读取 token，兼容 "Bearer <token>" 与裸 token。
func TokenFrom(authorization string) string {
	if authorization == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(authorization), "bearer ") {
		return strings.TrimSpace(authorization[7:])
	}
	return strings.TrimSpace(authorization)
}

// TokenFromRequest 优先读取显式 Authorization 头（API 客户端/测试），
// 否则读取 HttpOnly 会话 Cookie（浏览器主流程）。
func TokenFromRequest(c *echo.Context) string {
	if token := TokenFrom(c.Request().Header.Get(echo.HeaderAuthorization)); token != "" {
		return token
	}
	if cookie, err := c.Cookie(SessionCookieName); err == nil && cookie != nil {
		return strings.TrimSpace(cookie.Value)
	}
	return ""
}

// requestIsHTTPS 判断原始请求是否经 HTTPS 到达（直连 TLS 或反向代理头）。
func requestIsHTTPS(req *http.Request) bool {
	if req.TLS != nil {
		return true
	}
	if proto := req.Header.Get("X-Forwarded-Proto"); proto != "" {
		first := strings.TrimSpace(strings.Split(proto, ",")[0])
		return strings.EqualFold(first, "https")
	}
	return false
}

func (h *Handler) cookieSecure(c *echo.Context) bool {
	return h.svc.CookieSecure() || requestIsHTTPS(c.Request())
}

func (h *Handler) setSessionCookie(c *echo.Context, token string) {
	maxAge := auth.SessionDays * 24 * 3600
	c.SetCookie(&http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		Expires:  time.Now().Add(time.Duration(auth.SessionDays) * 24 * time.Hour),
		HttpOnly: true,
		Secure:   h.cookieSecure(c),
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearSessionCookie(c *echo.Context) {
	c.SetCookie(&http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   h.cookieSecure(c),
		SameSite: http.SameSiteLaxMode,
	})
}

// ClientIP 解析客户端 IP：优先反向代理写入的 X-Forwarded-For 第一段，
// 其次 X-Real-IP，最后 RemoteAddr 的主机部分（与 Python 的 client_ip 一致）。
func ClientIP(c *echo.Context) string {
	req := c.Request()
	if xff := req.Header.Get("X-Forwarded-For"); xff != "" {
		if first := strings.TrimSpace(strings.Split(xff, ",")[0]); first != "" {
			return first
		}
	}
	if rip := strings.TrimSpace(req.Header.Get("X-Real-IP")); rip != "" {
		return rip
	}
	if host, _, err := net.SplitHostPort(req.RemoteAddr); err == nil {
		return host
	}
	return req.RemoteAddr
}

// Login 处理 POST /api/auth/login（含登录失败限流，超限返回 429）。
func (h *Handler) Login(c *echo.Context) error {
	var req auth.LoginRequest
	if err := c.Bind(&req); err != nil {
		return apperr.BadRequest("请求体格式错误")
	}
	res, err := h.svc.LoginWithLimit(c.Request().Context(), req, ClientIP(c))
	if err != nil {
		return err
	}
	// 会话 token 只写入 HttpOnly Cookie，不通过 JSON 暴露给前端脚本。
	h.setSessionCookie(c, res.Token)
	res.Token = ""
	return httpx.Success(c, res)
}

// Logout 处理 POST /api/auth/logout。
func (h *Handler) Logout(c *echo.Context) error {
	token := TokenFromRequest(c)
	h.clearSessionCookie(c)
	if err := h.svc.Logout(c.Request().Context(), token); err != nil {
		return err
	}
	return httpx.SuccessWithMessage(c, "已退出登录", nil)
}

// Me 处理 GET /api/auth/me：未登录返回 guest 身份而不是 401。
func (h *Handler) Me(c *echo.Context) error {
	token := TokenFromRequest(c)
	p, err := h.svc.ResolveToken(c.Request().Context(), token)
	if err != nil {
		return err
	}
	if p == nil {
		return httpx.Success(c, auth.GuestPayload())
	}
	return httpx.Success(c, p.Payload())
}

// ListUsers 处理 GET /api/users。
func (h *Handler) ListUsers(c *echo.Context) error {
	page, pageSize, err := paginationParams(c)
	if err != nil {
		return err
	}
	items, total, err := h.svc.ListUsers(c.Request().Context(), page, pageSize)
	if err != nil {
		return err
	}
	start := (page - 1) * pageSize
	if start > len(items) {
		start = len(items)
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	return httpx.Success(c, httpx.Paginated(items[start:end], total, page, pageSize))
}

// RoleOptions 处理 GET /api/users/options/roles。
func (h *Handler) RoleOptions(c *echo.Context) error {
	opts, err := h.svc.RoleOptions()
	if err != nil {
		return err
	}
	return httpx.Success(c, opts)
}

// CreateUser 处理 POST /api/users。
func (h *Handler) CreateUser(c *echo.Context) error {
	var in auth.CreateUserInput
	if err := c.Bind(&in); err != nil {
		return apperr.BadRequest("请求体格式错误")
	}
	v, err := h.svc.CreateUser(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, v)
}

// UpdateUser 处理 PUT /api/users/:uid。
func (h *Handler) UpdateUser(c *echo.Context) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	var in auth.UpdateUserInput
	if err := c.Bind(&in); err != nil {
		return apperr.BadRequest("请求体格式错误")
	}
	v, err := h.svc.UpdateUser(c.Request().Context(), id, in)
	if err != nil {
		return err
	}
	return httpx.Success(c, v)
}

// DeleteUser 处理 DELETE /api/users/:uid。
func (h *Handler) DeleteUser(c *echo.Context) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	var actor *auth.Principal
	if p, ok := c.Get(principalKey).(*auth.Principal); ok {
		actor = p
	}
	if err := h.svc.DeleteUser(c.Request().Context(), id, actor); err != nil {
		return err
	}
	return httpx.SuccessWithMessage(c, "已删除", nil)
}

// ResetPassword 处理 PUT /api/users/:uid/password。
func (h *Handler) ResetPassword(c *echo.Context) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	var in auth.PasswordInput
	if err := c.Bind(&in); err != nil {
		return apperr.BadRequest("请求体格式错误")
	}
	if err := h.svc.ResetPassword(c.Request().Context(), id, in.Password); err != nil {
		return err
	}
	return httpx.SuccessWithMessage(c, "密码已重置，该用户需重新登录", nil)
}

// RequirePermission 返回「必须具备权限点」的中间件：未登录 401，缺权限 403。
func RequirePermission(svc *auth.Service, perm auth.Permission) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			token := TokenFromRequest(c)
			p, err := svc.ResolveToken(c.Request().Context(), token)
			if err != nil {
				return err
			}
			if p == nil {
				return apperr.Unauthorized("")
			}
			if !p.Has(perm) {
				return apperr.Forbidden("")
			}
			c.Set(principalKey, p)
			return next(c)
		}
	}
}

func pathID(c *echo.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("uid"), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.BadRequest("用户 ID 不合法")
	}
	return id, nil
}

func paginationParams(c *echo.Context) (int, int, error) {
	page, pageSize := 1, 20
	if raw := c.QueryParam("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return 0, 0, apperr.Validation("page 必须是正整数")
		}
		page = n
	}
	if raw := c.QueryParam("page_size"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			return 0, 0, apperr.Validation("page_size 必须在 1-200 之间")
		}
		pageSize = n
	}
	return page, pageSize, nil
}

// RequireUser 要求已登录（任意角色）。skip 返回 true 的路径放行（登录、健康检查等）。
func RequireUser(svc *auth.Service, skip func(path string) bool) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if skip != nil && skip(c.Request().URL.Path) {
				return next(c)
			}
			token := TokenFromRequest(c)
			p, err := svc.ResolveToken(c.Request().Context(), token)
			if err != nil {
				return err
			}
			if p == nil {
				return apperr.Unauthorized("")
			}
			c.Set(principalKey, p)
			return next(c)
		}
	}
}

// PrincipalFrom 返回当前请求的主体；未登录为 nil。
func PrincipalFrom(c *echo.Context) *auth.Principal {
	p, _ := c.Get(principalKey).(*auth.Principal)
	return p
}

// HasPermission 判断当前请求是否具备权限点。
func HasPermission(c *echo.Context, perm auth.Permission) bool {
	return PrincipalFrom(c).Has(perm)
}
