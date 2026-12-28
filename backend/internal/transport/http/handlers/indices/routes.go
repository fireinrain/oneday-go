package indices

import (
	"github.com/labstack/echo/v5"
)

// Register 注册指数路由到 /api 分组。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	idx := g.Group("/indices", mw...)
	idx.GET("/minute", h.Minute)
	idx.GET("/kline", h.Kline)
}
