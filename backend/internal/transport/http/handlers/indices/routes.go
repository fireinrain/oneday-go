package indices

import (
	"github.com/labstack/echo/v5"
)

// Register 注册指数路由到 /api 分组。
func Register(g *echo.Group, h *Handler) {
	idx := g.Group("/indices")
	idx.GET("/minute", h.Minute)
	idx.GET("/kline", h.Kline)
}
