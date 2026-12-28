package auction

import (
	"github.com/labstack/echo/v5"
)

// Register 注册竞价路由到 /api 分组。
// 读取端点用 data:read；手动采集用 data:write（与原系统一致）。
func Register(g *echo.Group, h *Handler, readMW, writeMW []echo.MiddlewareFunc) {
	a := g.Group("/auction")
	a.GET("/snapshot", h.Snapshot, readMW...)
	a.GET("/dates", h.Dates, readMW...)
	a.GET("/history", h.History, readMW...)
	a.GET("/validation", h.Validation, readMW...)
	a.GET("/validation/task/:tid", h.ValidationTask, readMW...)
	a.POST("/validation/refresh", h.RefreshValidation, writeMW...)
	a.POST("/capture", h.Capture, writeMW...)
}
