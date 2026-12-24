package xuanxue

import (
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/modules/xuanxue"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是玄学日历 HTTP 处理器。
type Handler struct {
	svc *xuanxue.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *xuanxue.Service) *Handler {
	return &Handler{svc: svc}
}

// Calendar 处理 GET /api/xuanxue/calendar?date=。
func (h *Handler) Calendar(c *echo.Context) error {
	data, err := h.svc.Calendar(c.QueryParam("date"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// CalendarMonth 处理 GET /api/xuanxue/calendar/month?month=。
func (h *Handler) CalendarMonth(c *echo.Context) error {
	data, err := h.svc.CalendarMonth(c.Request().Context(), c.QueryParam("month"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Daily 处理 GET /api/xuanxue/daily?date=。
func (h *Handler) Daily(c *echo.Context) error {
	data, err := h.svc.DailyByDate(c.Request().Context(), c.QueryParam("date"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// DailyByDate 处理 GET /api/xuanxue/daily/:date。
func (h *Handler) DailyByDate(c *echo.Context) error {
	data, err := h.svc.DailyByDate(c.Request().Context(), c.Param("date"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Industries 处理 GET /api/xuanxue/industries?wx=。
func (h *Handler) Industries(c *echo.Context) error {
	data, err := h.svc.Industries(c.QueryParam("wx"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// StockByDate 处理 GET /api/xuanxue/stock/:date?wx=。
func (h *Handler) StockByDate(c *echo.Context) error {
	data, err := h.svc.StockByDate(c.Request().Context(), c.Param("date"), c.QueryParam("wx"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Backtest 处理 GET /api/xuanxue/backtest?days=&end=。
func (h *Handler) Backtest(c *echo.Context) error {
	days := 60
	if raw := c.QueryParam("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("days: 必须是整数")
		}
		days = n
	}
	data, err := h.svc.Backtest(c.Request().Context(), days, c.QueryParam("end"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Predict 处理 GET /api/xuanxue/predict?date=。
func (h *Handler) Predict(c *echo.Context) error {
	data, err := h.svc.PredictDefault(c.Request().Context(), c.QueryParam("date"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Settle 处理 GET /api/xuanxue/settle?date=。
func (h *Handler) Settle(c *echo.Context) error {
	data, err := h.svc.SettleDefault(c.Request().Context(), c.QueryParam("date"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}
