package hotrank

import (
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/modules/hotrank"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是热榜 HTTP 处理器（数据库类只读端点）。
type Handler struct {
	svc *hotrank.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *hotrank.Service) *Handler {
	return &Handler{svc: svc}
}

// Intraday 处理 GET /api/hot-rank/intraday?code=。
func (h *Handler) Intraday(c *echo.Context) error {
	data, err := h.svc.Intraday(c.Request().Context(), c.QueryParam("code"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Capture 处理 POST /api/hot-rank/capture?limit=。
//
// 原接口无鉴权；按迁移决策 D-015 在 Go 版要求 data:write 权限
// （由路由注册处附加中间件）。
func (h *Handler) Capture(c *echo.Context) error {
	limit, err := intParam(c, "limit", 12, 1, 50)
	if err != nil {
		return err
	}
	data, err := h.svc.Capture(c.Request().Context(), limit)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Live 处理 GET /api/hot-rank/live?limit=。
func (h *Handler) Live(c *echo.Context) error {
	limit, err := intParam(c, "limit", 12, 1, 50)
	if err != nil {
		return err
	}
	data, err := h.svc.Live(c.Request().Context(), limit)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Snapshots 处理 GET /api/hot-rank/snapshots。
func (h *Handler) Snapshots(c *echo.Context) error {
	data, err := h.svc.Snapshots(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// History 处理 GET /api/hot-rank/history?ts=。
func (h *Handler) History(c *echo.Context) error {
	data, err := h.svc.History(c.Request().Context(), c.QueryParam("ts"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Trend 处理 GET /api/hot-rank/trend?code=&source=&days=。
func (h *Handler) Trend(c *echo.Context) error {
	days, err := intParam(c, "days", 7, 1, 30)
	if err != nil {
		return err
	}
	data, err := h.svc.Trend(c.Request().Context(), c.QueryParam("code"), c.QueryParam("source"), days)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Evolution 处理 GET /api/hot-rank/evolution?source=&hours=。
func (h *Handler) Evolution(c *echo.Context) error {
	hours, err := intParam(c, "hours", 24, 2, 240)
	if err != nil {
		return err
	}
	source := c.QueryParam("source")
	if source == "" {
		source = hotrank.SourceTHS
	}
	data, err := h.svc.Evolution(c.Request().Context(), source, hours)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

func intParam(c *echo.Context, name string, def, min, max int) (int, error) {
	raw := c.QueryParam(name)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min || n > max {
		return 0, apperr.Validation(name + ": 必须在 " + strconv.Itoa(min) + "-" + strconv.Itoa(max) + " 之间")
	}
	return n, nil
}
