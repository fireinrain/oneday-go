package backfill

import (
	"github.com/labstack/echo/v5"
)

// Register 注册回补管理路由到 /api 分组（原系统要求 data:write）。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	b := g.Group("/admin/backfill", mw...)
	b.GET("", h.Status)
	b.POST("", h.Control)
	b.POST("/delete", h.Delete)
	b.POST("/rebuild-coverage", h.RebuildCoverage)
	b.POST("/daily-run", h.DailyRun)
	b.GET("/daily-task/:tid", h.DailyTask)
	b.POST("/market-amount", h.MarketAmount)
}
