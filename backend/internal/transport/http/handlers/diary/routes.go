package diary

import (
	"github.com/labstack/echo/v5"
)

// Register 注册日记路由到 /api 分组。
// 调用方需传入权限中间件（如 diary:write）；整组路由（含读取）都受其保护。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	d := g.Group("/diary", mw...)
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
