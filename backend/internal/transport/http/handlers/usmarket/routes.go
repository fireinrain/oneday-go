package usmarket

import (
	"github.com/labstack/echo/v5"
)

// Register 注册美股观察路由，只读接口统一要求 data:read。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	g.GET("/us-market/snapshot", h.Snapshot, mw...)
}
