package wencai

import (
	"github.com/labstack/echo/v5"
)

// Register 注册问财选股路由；权限中间件由调用方传入（与策略选股一致）。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	g.POST("/wencai/query", h.Query, mw...)
}
