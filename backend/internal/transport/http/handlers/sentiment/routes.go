package sentiment

import (
	"github.com/labstack/echo/v5"
)

// Register 注册情绪指数路由到 /api 分组。
func Register(g *echo.Group, h *Handler) {
	m := g.Group("/sentiment")
	m.GET("/index", h.Index)
}
