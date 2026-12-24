package report

import (
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/modules/report"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是每日报告 HTTP 处理器。
type Handler struct {
	svc *report.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *report.Service) *Handler {
	return &Handler{svc: svc}
}

// Days 处理 GET /api/reports/days。
func (h *Handler) Days(c *echo.Context) error {
	data, err := h.svc.Days(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Day 处理 GET /api/reports/days/:date。
func (h *Handler) Day(c *echo.Context) error {
	data, err := h.svc.Day(c.Request().Context(), c.Param("date"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Content 处理 GET /api/reports/content?date=&name=。
func (h *Handler) Content(c *echo.Context) error {
	date, name := c.QueryParam("date"), c.QueryParam("name")
	if date == "" || name == "" {
		return apperr.Validation("date 与 name 必填")
	}
	data, err := h.svc.Content(c.Request().Context(), date, name)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Search 处理 GET /api/reports/search?q=&limit=。
func (h *Handler) Search(c *echo.Context) error {
	limit := 30
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("limit: 必须是整数")
		}
		limit = n
	}
	data, err := h.svc.Search(c.Request().Context(), c.QueryParam("q"), limit)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}
