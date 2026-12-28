package crypto

import (
	"github.com/labstack/echo/v5"
)

// Register 注册加密观察路由，只读接口统一要求 data:read。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	g.GET("/crypto/snapshot", h.Snapshot, mw...)
}
