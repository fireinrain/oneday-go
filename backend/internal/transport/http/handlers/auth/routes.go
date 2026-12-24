package auth

import (
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/labstack/echo/v5"
)

// Register 注册认证与用户管理路由。
//
// 路径与权限与原 Python 项目一致：
//
//	POST /api/auth/login          公开
//	POST /api/auth/logout         公开（无 token 也返回成功）
//	GET  /api/auth/me             公开（游客返回 guest）
//	/api/users*                   user:manage（仅 super_admin）
func Register(g *echo.Group, svc *auth.Service) {
	h := NewHandler(svc)

	a := g.Group("/auth")
	a.POST("/login", h.Login)
	a.POST("/logout", h.Logout)
	a.GET("/me", h.Me)

	u := g.Group("/users", RequirePermission(svc, auth.PermUserManage))
	u.GET("", h.ListUsers)
	u.GET("/options/roles", h.RoleOptions)
	u.POST("", h.CreateUser)
	u.PUT("/:uid", h.UpdateUser)
	u.DELETE("/:uid", h.DeleteUser)
	u.PUT("/:uid/password", h.ResetPassword)
}
