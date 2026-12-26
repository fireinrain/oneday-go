package indices

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/indices"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是指数 HTTP 处理器。
type Handler struct {
	svc   *indices.Service
	cache *cache.Cache
}

// NewHandler 创建处理器；cache 可为 nil。
func NewHandler(svc *indices.Service, c *cache.Cache) *Handler {
	return &Handler{svc: svc, cache: c}
}

// Minute 处理 GET /api/indices/minute（缓存 5s）。
func (h *Handler) Minute(c *echo.Context) error {
	payload, err := h.cached(c.Request().Context(),
		cache.Key("api", "indices/minute", map[string]any{}),
		5*time.Second,
		func(ctx context.Context) (any, error) { return h.svc.Minute(ctx) })
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Kline 处理 GET /api/indices/kline?code=&days=（缓存 1h）。
func (h *Handler) Kline(c *echo.Context) error {
	code := c.QueryParam("code")
	if code == "" {
		code = "000001"
	}
	days := 240
	if raw := c.QueryParam("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 30 || n > 750 {
			return apperr.Validation("days 必须在 30-750 之间")
		}
		days = n
	}

	payload, err := h.cached(c.Request().Context(),
		cache.Key("api", "indices/kline", map[string]any{"code": code, "days": days}),
		time.Hour,
		func(ctx context.Context) (any, error) { return h.svc.Kline(ctx, code, days) })
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

func (h *Handler) cached(ctx context.Context, key string, ttl time.Duration, fn func(context.Context) (any, error)) (json.RawMessage, error) {
	if h.cache == nil {
		v, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	return h.cache.GetOrSetJSON(ctx, key, ttl, fn)
}
