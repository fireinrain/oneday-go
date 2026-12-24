package report

import (
	"github.com/labstack/echo/v5"
)

// Register 注册每日报告路由到 /api 分组（原系统要求 reports:read）。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	r := g.Group("/reports", mw...)
	r.GET("/days", h.Days)
	r.GET("/days/:date", h.Day)
	r.GET("/content", h.Content)
	r.GET("/search", h.Search)
}
