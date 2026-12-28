package xuanxue

import (
	"github.com/labstack/echo/v5"
)

// Register 注册玄学日历路由到 /api 分组（公开）。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	x := g.Group("/xuanxue", mw...)
	x.GET("/daily", h.Daily)
	x.GET("/daily/:date", h.DailyByDate)
	x.GET("/industries", h.Industries)
	x.GET("/stock/:date", h.StockByDate)
	x.GET("/backtest", h.Backtest)
	x.GET("/predict", h.Predict)
	x.GET("/settle", h.Settle)
	x.GET("/calendar", h.Calendar)
	x.GET("/calendar/month", h.CalendarMonth)
}
