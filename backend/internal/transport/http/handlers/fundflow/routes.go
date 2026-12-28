package fundflow

import (
	"github.com/labstack/echo/v5"
)

// Register 注册资金趋势路由到 /api 分组。
// readMW 作用于只读接口（data:read），writeMW 作用于导入/抓取（data:write）。
func Register(g *echo.Group, h *Handler, readMW []echo.MiddlewareFunc, writeMW ...echo.MiddlewareFunc) {
	ff := g.Group("/ff", readMW...)
	ff.GET("/dates", h.Dates)
	ff.GET("/board", h.Board)
	ff.GET("/history", h.History)
	ff.GET("/rank-days", h.RankDays)
	ff.GET("/rank-history", h.RankHistory)
	ff.GET("/market-amount-top", h.MarketAmountTop)
	ff.GET("/cyb-weight-top", h.CybWeightTop)
	ff.GET("/realtime-flow", h.RealtimeFlow)
	ff.POST("/import", h.Import, writeMW...)
	ff.POST("/fetch", h.Fetch, writeMW...)
}
