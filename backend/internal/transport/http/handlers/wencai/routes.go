package wencai

import (
	"github.com/labstack/echo/v5"
)

// Register 注册问财选股/收藏/策略订阅路由；权限中间件由调用方传入（与策略选股一致）。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	g.POST("/wencai/query", h.Query, mw...)

	g.GET("/wencai/favorites", h.ListFavorites, mw...)
	g.POST("/wencai/favorites", h.AddFavorite, mw...)
	g.DELETE("/wencai/favorites/:fid", h.DeleteFavorite, mw...)

	g.GET("/wencai/subscriptions", h.ListSubscriptions, mw...)
	g.POST("/wencai/subscriptions", h.CreateSubscription, mw...)
	g.PUT("/wencai/subscriptions/:sid", h.UpdateSubscription, mw...)
	g.DELETE("/wencai/subscriptions/:sid", h.DeleteSubscription, mw...)
	g.POST("/wencai/subscriptions/:sid/run", h.RunSubscription, mw...)
	g.GET("/wencai/subscriptions/:sid", h.SubscriptionDetail, mw...)
	g.GET("/wencai/subscriptions/:sid/runs/:rid", h.SubscriptionRunDetail, mw...)
}
