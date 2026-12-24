package usmarket

import (
	"github.com/labstack/echo/v5"
)

// Register 注册美股观察路由（原接口公开）。
func Register(g *echo.Group, h *Handler) {
	g.GET("/us-market/snapshot", h.Snapshot)
}
