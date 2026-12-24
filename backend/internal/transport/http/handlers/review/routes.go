package review

import (
	"github.com/labstack/echo/v5"
)

// Register 注册复盘路由到 /api 分组。
func Register(g *echo.Group, h *Handler) {
	r := g.Group("/review")
	r.GET("/dates", h.Dates)
	r.GET("/overview", h.Overview)
	r.GET("/emotion", h.Emotion)
	r.GET("/ladder", h.Ladder)
	r.GET("/sector", h.Sector)
}
