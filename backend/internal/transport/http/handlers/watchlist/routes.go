package watchlist

import (
	"github.com/labstack/echo/v5"
)

// Register 注册自选观察路由到 /api 分组。
func Register(g *echo.Group, h *Handler) {
	w := g.Group("/watchlist")
	w.GET("", h.List)
	w.POST("", h.Add)
	w.POST("/import", h.Import)
	w.DELETE("", h.RemoveBatch)
	w.DELETE("/:wid", h.Remove)
	w.PUT("/:wid/alerts", h.Alerts)
	w.GET("/quote", h.Quote)

	w.GET("/groups", h.Groups)
	w.POST("/groups", h.CreateGroup)
	w.PUT("/groups/:gid", h.UpdateGroup)
	w.DELETE("/groups/:gid", h.DeleteGroup)
	w.POST("/groups/:gid/items", h.AddGroupItem)
	w.DELETE("/groups/:gid/items/:wid", h.RemoveGroupItem)
}
