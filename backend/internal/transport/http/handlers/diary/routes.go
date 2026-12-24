package diary

import (
	"github.com/labstack/echo/v5"
)

// Register 注册日记路由到 /api 分组。
func Register(g *echo.Group, h *Handler) {
	d := g.Group("/diary")
	d.POST("", h.Save)
	d.GET("/entry/:date", h.Get)
	d.GET("/list", h.List)
	d.DELETE("/entry/:date", h.Delete)
	d.GET("/moods", h.Moods)
	d.GET("/profit-series", h.ProfitSeries)
	d.POST("/auto-fill", h.AutoFill)
	d.GET("/export", h.Export)
	d.POST("/import", h.Import)
	d.DELETE("", h.Clear)
}
