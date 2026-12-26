package cbvolume

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/cbvolume"
	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是 HTTP 处理器。
type Handler struct {
	svc   *cbvolume.Service
	cache *cache.Cache
}

// NewHandler 创建处理器；cache 可为 nil。
func NewHandler(svc *cbvolume.Service, c *cache.Cache) *Handler {
	return &Handler{svc: svc, cache: c}
}

// Pool 处理 GET /api/cb-volume/pool（缓存 300s）。
func (h *Handler) Pool(c *echo.Context) error {
	ctx := c.Request().Context()
	var (
		payload any
		err     error
	)
	if h.cache != nil {
		payload, err = h.cache.GetOrSetJSON(ctx, cache.Key("api", "cb_volume/pool", map[string]any{}),
			300*time.Second, func(ctx context.Context) (any, error) { return h.svc.Pool(ctx) })
	} else {
		payload, err = h.svc.Pool(ctx)
	}
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Backfill 处理 POST /api/cb-volume/backfill?days=&force=（成功后失效池缓存）。
func (h *Handler) Backfill(c *echo.Context) error {
	ctx := c.Request().Context()
	days := 45
	if raw := c.QueryParam("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.BadRequest("days: 必须是整数")
		}
		days = n
	}
	force := false
	switch c.QueryParam("force") {
	case "1", "true", "True":
		force = true
	}
	data, err := h.svc.Backfill(ctx, days, force)
	if err != nil {
		return err
	}
	cleared := 0
	if h.cache != nil {
		var ierr error
		cleared, ierr = h.cache.InvalidatePrefix(ctx, "api:cb_volume")
		if ierr != nil {
			slog.Default().Warn("可转债放量: 缓存失效失败", "error", ierr)
		}
	}
	data["cache_cleared"] = cleared
	return httpx.Success(c, data)
}

// Register 注册路由。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	g.GET("/cb-volume/pool", h.Pool, mw...)
	g.POST("/cb-volume/backfill", h.Backfill, mw...)
}
