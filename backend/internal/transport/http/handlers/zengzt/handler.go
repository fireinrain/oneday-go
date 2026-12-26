package zengzt

import (
	"context"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/zengzt"
	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是 HTTP 处理器。
type Handler struct {
	svc   *zengzt.Service
	cache *cache.Cache
}

// NewHandler 创建处理器；cache 可为 nil。
func NewHandler(svc *zengzt.Service, c *cache.Cache) *Handler {
	return &Handler{svc: svc, cache: c}
}

// Pool 处理 GET /api/zengzt/pool（缓存 300s）。
func (h *Handler) Pool(c *echo.Context) error {
	ctx := c.Request().Context()
	var (
		payload any
		err     error
	)
	if h.cache != nil {
		payload, err = h.cache.GetOrSetJSON(ctx, cache.Key("api", "zengzt/pool", map[string]any{}),
			300*time.Second, func(ctx context.Context) (any, error) { return h.svc.Pool(ctx) })
	} else {
		payload, err = h.svc.Pool(ctx)
	}
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Register 注册路由。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	g.GET("/zengzt/pool", h.Pool, mw...)
}
