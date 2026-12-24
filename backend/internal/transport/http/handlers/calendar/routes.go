package calendar

import (
	"github.com/labstack/echo/v5"
)

// Register 注册交易日相关路由到 /api 分组。
func Register(g *echo.Group, h *Handler) {
	g.GET("/trading-day", h.TradingDay)
	g.GET("/trade-calendar", h.TradeCalendar)
}
