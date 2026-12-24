package crypto

import (
	"github.com/labstack/echo/v5"
)

// Register 注册加密观察路由（原接口公开）。
func Register(g *echo.Group, h *Handler) {
	g.GET("/crypto/snapshot", h.Snapshot)
}
