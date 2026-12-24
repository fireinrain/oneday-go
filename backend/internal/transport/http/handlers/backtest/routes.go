package backtest

import (
	"github.com/labstack/echo/v5"
)

// Register 注册回测路由（原系统要求 pick:run）。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	g.POST("/backtest", h.Run, mw...)
	g.GET("/backtest/task/:tid", h.Task, mw...)
	g.GET("/backtest/runs", h.Runs, mw...)
}
