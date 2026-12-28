package track

import (
	"github.com/labstack/echo/v5"
)

// Register 注册跟踪池路由到 /api 分组。
// 查询类接口要求 data:read；刷新、补跑、入场/退出、停用等写操作要求 data:write。
func Register(g *echo.Group, h *Handler, readMW []echo.MiddlewareFunc, writeMW ...echo.MiddlewareFunc) {
	tr := g.Group("/track")
	read := tr.Group("", readMW...)
	read.GET("/pool", h.Pool)
	read.GET("/pool/:tid", h.Detail)
	read.GET("/ready", h.Ready)
	read.GET("/summary", h.Summary)
	read.GET("/backtest-stats", h.BacktestStats)
	read.GET("/task/:tid", h.Task)

	write := tr.Group("", writeMW...)
	write.DELETE("/pool", h.BatchRemove)
	write.DELETE("/pool/:tid", h.Remove)
	write.POST("/pool/:tid/confirm", h.Confirm)
	write.POST("/pool/:tid/exit", h.Exit)
	write.POST("/purge", h.Purge)
	write.POST("/add", h.Add)
	write.POST("/pool-from/:date", h.PoolFromDate)
	write.POST("/refresh", h.Refresh)
	write.POST("/catch-up", h.CatchUp)
}
