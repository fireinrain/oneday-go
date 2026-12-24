package fundflow

import (
	"github.com/labstack/echo/v5"
)

// Register 注册资金趋势只读路由到 /api 分组。
func Register(g *echo.Group, h *Handler, writeMW ...echo.MiddlewareFunc) {
	ff := g.Group("/ff")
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
