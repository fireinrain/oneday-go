package live

import "github.com/labstack/echo/v5"

// Register 注册盘面动态路由到 /api 分组。
//
// 未迁移：/telegraph、/yesterday-zt、/ths/changes、/ths/popularity。
func Register(g *echo.Group, h *Handler) {
	l := g.Group("/live")
	l.GET("/changes", h.Changes)
	l.GET("/telegraph", h.Telegraph)
	l.GET("/yesterday-zt", h.YesterdayZT)
	l.GET("/yesterday-zt/stats", h.YesterdayZTStats)
	l.GET("/yesterday-zt/detail", h.YesterdayZTDetail)
	l.GET("/ths/changes", h.THSChanges)
	l.GET("/ths/popularity", h.THSPopularity)
}
