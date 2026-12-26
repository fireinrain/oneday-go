package usmarket

import (
	"context"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/usmarket"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是美股观察 HTTP 处理器。
type Handler struct {
	svc   *usmarket.Service
	cache *cache.Cache
}

// NewHandler 创建处理器；c 可为 nil。
func NewHandler(svc *usmarket.Service, c *cache.Cache) *Handler {
	return &Handler{svc: svc, cache: c}
}

// Snapshot 处理 GET /api/us-market/snapshot（缓存 15s）。
func (h *Handler) Snapshot(c *echo.Context) error {
	ctx := c.Request().Context()
	load := func(ctx context.Context) (any, error) { return h.svc.Snapshot(ctx), nil }
	if h.cache == nil {
		payload, err := load(ctx)
		if err != nil {
			return apperr.Internal(err)
		}
		return httpx.Success(c, payload)
	}
	payload, err := h.cache.GetOrSetJSON(ctx, cache.Key("api", "usmarket/snapshot", map[string]any{}),
		15*time.Second, load)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, payload)
}
