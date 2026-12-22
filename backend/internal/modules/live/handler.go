package live

import (
	"strconv"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
)

// Handler 是盘面动态 HTTP 处理器。
type Handler struct {
	svc *Service
}

// NewHandler 创建处理器。
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// THSChanges 处理 GET /api/live/ths/changes。
//
// 同花顺事件流依赖原生 thsdk，Go 版不可用；按决定返回 503
// （与原路由在上游不可用时的状态一致）。
func (h *Handler) THSChanges(c *echo.Context) error {
	return apperr.Unavailable("同花顺数据源在 Go 版不可用")
}

// THSPopularity 处理 GET /api/live/ths/popularity。
func (h *Handler) THSPopularity(c *echo.Context) error {
	return apperr.Unavailable("同花顺数据源在 Go 版不可用")
}

// Telegraph 处理 GET /api/live/telegraph?category=&before=&pages=。
func (h *Handler) Telegraph(c *echo.Context) error {
	category := c.QueryParam("category")
	if category == "" {
		category = "important"
	}
	switch category {
	case "all", "important", "company":
	default:
		return apperr.Validation("category: 必须是 all|important|company")
	}
	pages, err := intParam(c, "pages", 3, 1, 6)
	if err != nil {
		return err
	}
	res, err := h.svc.Telegraph(c.Request().Context(), category, c.QueryParam("before"), pages)
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// YesterdayZT 处理 GET /api/live/yesterday-zt?date=。
func (h *Handler) YesterdayZT(c *echo.Context) error {
	date := c.QueryParam("date")
	if date != "" && !isDate(date) {
		return apperr.Validation("date: 必须是 8 位日期 YYYYMMDD")
	}
	res, err := h.svc.YesterdayZT(c.Request().Context(), date)
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// Changes 处理 GET /api/live/changes?type=&filter_st=&limit=。
func (h *Handler) Changes(c *echo.Context) error {
	changeType := c.QueryParam("type")
	if changeType == "" {
		changeType = "8201"
	}
	filterST := true
	if raw := c.QueryParam("filter_st"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("filter_st: 必须是布尔值")
		}
		filterST = v
	}
	limit, err := intParam(c, "limit", 200, 1, 2000)
	if err != nil {
		return err
	}
	res, err := h.svc.Changes(c.Request().Context(), changeType, filterST, limit)
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// YesterdayZTStats 处理 GET /api/live/yesterday-zt/stats?days=。
func (h *Handler) YesterdayZTStats(c *echo.Context) error {
	days, err := intParam(c, "days", 60, 3, 500)
	if err != nil {
		return err
	}
	data, err := h.svc.YesterdayZTStats(c.Request().Context(), days)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// YesterdayZTDetail 处理 GET /api/live/yesterday-zt/detail?date=。
func (h *Handler) YesterdayZTDetail(c *echo.Context) error {
	date := c.QueryParam("date")
	if !isDate(date) {
		return apperr.Validation("date: 必须是 8 位日期 YYYYMMDD")
	}
	data, err := h.svc.YesterdayZTDetail(c.Request().Context(), date)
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

func isDate(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
