package hotrank

import (
	"github.com/labstack/echo/v5"
)

// Register 注册热榜路由到 /api 分组。
// readMiddleware 作用于只读接口（data:read）；captureMiddleware 只作用于写操作 /capture。
func Register(g *echo.Group, h *Handler, readMiddleware []echo.MiddlewareFunc, captureMiddleware ...echo.MiddlewareFunc) {
	hr := g.Group("/hot-rank", readMiddleware...)
	hr.GET("/live", h.Live)
	hr.GET("/intraday", h.Intraday)
	hr.POST("/capture", h.Capture, captureMiddleware...)
	hr.GET("/snapshots", h.Snapshots)
	hr.GET("/history", h.History)
	hr.GET("/trend", h.Trend)
	hr.GET("/evolution", h.Evolution)
}
