package portfolio

import (
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/modules/portfolio"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是组合模拟 HTTP 处理器。
type Handler struct {
	svc *portfolio.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *portfolio.Service) *Handler {
	return &Handler{svc: svc}
}

// New 处理 POST /api/portfolio/new。
func (h *Handler) New(c *echo.Context) error {
	var in portfolio.NewInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.New(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// List 处理 GET /api/portfolio/list。
func (h *Handler) List(c *echo.Context) error {
	page, pageSize := 1, 10
	if raw := c.QueryParam("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("page: 必须是整数")
		}
		page = n
	}
	if raw := c.QueryParam("page_size"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("page_size: 必须是整数")
		}
		pageSize = n
	}
	items, total, pages, err := h.svc.List(c.Request().Context(), page, pageSize)
	if err != nil {
		return err
	}
	if page < 1 {
		page = 1
	}
	if page > pages {
		page = pages
	}
	if pageSize < 1 {
		pageSize = 1
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return httpx.Success(c, httpx.Paginated(items, total, page, pageSize))
}

// Search 处理 GET /api/portfolio/search。
func (h *Handler) Search(c *echo.Context) error {
	limit := 12
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("limit: 必须是整数")
		}
		limit = n
	}
	items, err := h.svc.Search(c.Request().Context(), c.QueryParam("q"), limit)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"items": items})
}

// Detail 处理 GET /api/portfolio/:pid。
func (h *Handler) Detail(c *echo.Context) error {
	pid, err := pathID(c, "pid")
	if err != nil {
		return err
	}
	data, err := h.svc.Detail(c.Request().Context(), pid)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Rename 处理 PUT /api/portfolio/:pid。
func (h *Handler) Rename(c *echo.Context) error {
	pid, err := pathID(c, "pid")
	if err != nil {
		return err
	}
	var in portfolio.RenameInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.Rename(c.Request().Context(), pid, in.Name)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Trade 处理 POST /api/portfolio/:pid/trade。
func (h *Handler) Trade(c *echo.Context) error {
	pid, err := pathID(c, "pid")
	if err != nil {
		return err
	}
	var in portfolio.TradeInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.Trade(c.Request().Context(), pid, in)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Refresh 处理 POST /api/portfolio/:pid/refresh。
func (h *Handler) Refresh(c *echo.Context) error {
	pid, err := pathID(c, "pid")
	if err != nil {
		return err
	}
	data, err := h.svc.Refresh(c.Request().Context(), pid)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Delete 处理 DELETE /api/portfolio/:pid。
func (h *Handler) Delete(c *echo.Context) error {
	pid, err := pathID(c, "pid")
	if err != nil {
		return err
	}
	n, err := h.svc.Delete(c.Request().Context(), pid)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"deleted": n})
}

func pathID(c *echo.Context, name string) (int64, error) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.BadRequest(name + " 不合法")
	}
	return id, nil
}
