package track

import (
	"github.com/labstack/echo/v5"
)

// Register 注册跟踪池只读路由到 /api 分组（原系统要求 data:write）。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	tr := g.Group("/track", mw...)
	tr.GET("/pool", h.Pool)
	tr.GET("/pool/:tid", h.Detail)
	tr.GET("/ready", h.Ready)
	tr.GET("/summary", h.Summary)
	tr.GET("/backtest-stats", h.BacktestStats)
	tr.DELETE("/pool", h.BatchRemove)
	tr.DELETE("/pool/:tid", h.Remove)
	tr.POST("/pool/:tid/confirm", h.Confirm)
	tr.POST("/pool/:tid/exit", h.Exit)
	tr.POST("/purge", h.Purge)
	tr.POST("/add", h.Add)
	tr.POST("/pool-from/:date", h.PoolFromDate)
	tr.POST("/refresh", h.Refresh)
	tr.GET("/task/:tid", h.Task)
	tr.POST("/catch-up", h.CatchUp)
}
