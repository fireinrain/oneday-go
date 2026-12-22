package backfill

import (
	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
)

// Handler 是回补管理 HTTP 处理器。
type Handler struct {
	svc *Service
}

// NewHandler 创建处理器。
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Status 处理 GET /api/admin/backfill?coverage=。
func (h *Handler) Status(c *echo.Context) error {
	coverage := false
	if c.QueryParam("coverage") != "" {
		v, err := parseBool(c.QueryParam("coverage"))
		if err != nil {
			return apperr.Validation("coverage: 必须是布尔值")
		}
		coverage = v
	}
	data, err := h.svc.Status(c.Request().Context(), coverage)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Delete 处理 POST /api/admin/backfill/delete。
func (h *Handler) Delete(c *echo.Context) error {
	var in struct {
		Year    int  `json:"year"`
		Confirm bool `json:"confirm"`
	}
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if in.Year <= 0 {
		return apperr.Validation("year: 必填")
	}
	data, err := h.svc.Delete(c.Request().Context(), in.Year)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// RebuildCoverage 处理 POST /api/admin/backfill/rebuild-coverage。
func (h *Handler) RebuildCoverage(c *echo.Context) error {
	data, err := h.svc.RebuildCoverage(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// MarketAmount 处理 POST /api/admin/backfill/market-amount。
func (h *Handler) MarketAmount(c *echo.Context) error {
	var in struct {
		Rows []MarketAmountRow `json:"rows"`
	}
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.ImportMarketAmount(c.Request().Context(), in.Rows)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

func parseBool(raw string) (bool, error) {
	switch raw {
	case "1", "true", "True", "TRUE":
		return true, nil
	case "0", "false", "False", "FALSE":
		return false, nil
	default:
		return false, echo.ErrBadRequest
	}
}
