package hotrank

import (
	"github.com/labstack/echo/v5"
)

// Register 注册热榜路由到 /api 分组。
// captureMiddleware 只作用于写操作 /capture（原接口无鉴权，见 D-015）。
func Register(g *echo.Group, h *Handler, captureMiddleware ...echo.MiddlewareFunc) {
	hr := g.Group("/hot-rank")
	hr.GET("/live", h.Live)
	hr.GET("/intraday", h.Intraday)
	hr.POST("/capture", h.Capture, captureMiddleware...)
	hr.GET("/snapshots", h.Snapshots)
	hr.GET("/history", h.History)
	hr.GET("/trend", h.Trend)
	hr.GET("/evolution", h.Evolution)
}
