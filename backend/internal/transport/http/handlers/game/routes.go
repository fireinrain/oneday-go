package game

import (
	"github.com/labstack/echo/v5"
)

// Register 注册模拟游戏路由到 /api 分组（原系统要求 game:play）。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	game := g.Group("/game", mw...)
	game.POST("/new", h.New)
	game.GET("/task/:tid", h.Task)
	game.GET("/history", h.History)
	game.POST("/:sid/action", h.Action)
	game.GET("/:sid", h.Detail)
	game.DELETE("/:sid", h.Remove)
}
