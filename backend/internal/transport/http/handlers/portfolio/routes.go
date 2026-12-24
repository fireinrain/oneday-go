package portfolio

import (
	"github.com/labstack/echo/v5"
)

// Register 注册组合模拟路由到 /api 分组。
// 原系统整组要求 portfolio:write，由调用方通过 middleware 传入。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	p := g.Group("/portfolio", mw...)
	p.POST("/new", h.New)
	p.GET("/list", h.List)
	p.GET("/search", h.Search)
	p.GET("/:pid", h.Detail)
	p.PUT("/:pid", h.Rename)
	p.POST("/:pid/trade", h.Trade)
	p.POST("/:pid/refresh", h.Refresh)
	p.DELETE("/:pid", h.Delete)
}
