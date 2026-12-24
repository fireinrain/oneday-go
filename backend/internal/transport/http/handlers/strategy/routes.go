package strategy

import (
	"github.com/labstack/echo/v5"
)

// Register 注册策略路由。
// /strategies 需要 pick:run（由调用方传入中间件），日 K 查询公开。
func Register(g *echo.Group, h *Handler, strategiesMW ...echo.MiddlewareFunc) {
	g.GET("/strategies", h.Strategies, strategiesMW...)
	g.GET("/stock/:code/kline", h.Kline)

	g.POST("/pick", h.Pick, strategiesMW...)
	g.GET("/pick/task/:tid", h.PickTask, strategiesMW...)

	g.GET("/pick-perf/summary", h.PickPerfSummary, strategiesMW...)
	g.POST("/pick-perf/run", h.PickPerfRun, strategiesMW...)
	g.GET("/pick-perf/reconcile", h.PickPerfReconcile, strategiesMW...)
	g.GET("/pick-perf/rows", h.PickPerfRows, strategiesMW...)
	g.GET("/pick-perf/signals", h.PickPerfSignals, strategiesMW...)
	g.GET("/pick-perf/task/:tid", h.PickPerfTask, strategiesMW...)
}
