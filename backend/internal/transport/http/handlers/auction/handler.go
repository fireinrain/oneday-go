package auction

import (
	"context"
	"strconv"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auction"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是竞价 HTTP 处理器。
type Handler struct {
	svc   *auction.Service
	cache *cache.Cache
}

// NewHandler 创建处理器。
func NewHandler(svc *auction.Service) *Handler { return &Handler{svc: svc} }

// WithCache 注入缓存（历史验证结果缓存 900s，失效前缀 api:auction）。
func (h *Handler) WithCache(c *cache.Cache) *Handler {
	h.cache = c
	return h
}

// Dates 处理 GET /api/auction/dates。
func (h *Handler) Dates(c *echo.Context) error {
	data, err := h.svc.Dates(c.Request().Context())
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, data)
}

// Snapshot 处理 GET /api/auction/snapshot。
func (h *Handler) Snapshot(c *echo.Context) error {
	limit := 300
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 6000 {
			return apperr.Validation("limit: 必须在 1-6000 之间")
		}
		limit = n
	}
	sortKey := c.QueryParam("sort")
	if sortKey == "" {
		sortKey = "gap_pct"
	}
	order := c.QueryParam("order")
	if order == "" {
		order = "desc"
	}
	data, err := h.svc.Snapshot(c.Request().Context(), c.QueryParam("date"), sortKey, limit, order)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, data)
}

// History 处理 GET /api/auction/history。
func (h *Handler) History(c *echo.Context) error {
	limit := 120
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			return apperr.Validation("limit: 必须在 1-500 之间")
		}
		limit = n
	}
	data, err := h.svc.History(c.Request().Context(), limit)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, data)
}

// validationTTL 是历史验证结果缓存时长。验证为纯计算、不落库，
// 15 分钟内复用可避免重复跑完整回测；需要立即看到最新数据时传 force=1 强制重算。
const validationTTL = 900 * time.Second

// Validation 处理 GET /api/auction/validation?max_dates=&force=（缓存 900s，force 跳过缓存）。
func (h *Handler) Validation(c *echo.Context) error {
	maxDates := 120
	if raw := c.QueryParam("max_dates"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("max_dates: 必须是整数")
		}
		maxDates = n
	}
	force := false
	if raw := c.QueryParam("force"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("force: 必须是布尔值")
		}
		force = v
	}
	ctx := c.Request().Context()
	load := func(ctx context.Context) (any, error) { return h.svc.Validation(ctx, maxDates) }
	if h.cache != nil {
		key := cache.Key("api", "auction/validation", map[string]any{"max_dates": maxDates})
		if force {
			// 跳过缓存直接重算，并把新结果覆盖写回，避免后续请求又读到旧值。
			// 不用 InvalidatePrefix：它是 SCAN 前缀匹配，传完整 key 会匹配到以该哈希为前缀的其它键。
			payload, err := load(ctx)
			if err != nil {
				return apperr.Internal(err)
			}
			h.cache.SetJSON(ctx, key, payload, validationTTL)
			return httpx.Success(c, payload)
		}
		payload, err := h.cache.GetOrSetJSON(ctx, key, validationTTL, load)
		if err != nil {
			return apperr.Internal(err)
		}
		return httpx.Success(c, payload)
	}
	data, err := load(ctx)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, data)
}

// Capture 处理 POST /api/auction/capture?date=&force=。
func (h *Handler) Capture(c *echo.Context) error {
	force := false
	if raw := c.QueryParam("force"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("force: 必须是布尔值")
		}
		force = v
	}
	data, err := h.svc.Capture(c.Request().Context(), c.QueryParam("date"), force)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}
