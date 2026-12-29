package dataadmin

import (
	"github.com/labstack/echo/v5"
)

// Register 注册数据管理路由到 /api 分组。
// 读取端点用 data:read；任务写入用 data:write；备份要求超级管理员（user:manage）。
func Register(g *echo.Group, h *Handler, readMW, writeMW, adminMW []echo.MiddlewareFunc) {
	d := g.Group("/data")
	d.GET("/status", h.Status, readMW...)
	d.GET("/pool", h.Pool, readMW...)
	d.GET("/health", h.Health, readMW...)

	d.POST("/fetch", h.Fetch, writeMW...)
	d.POST("/today", h.Today, writeMW...)
	d.POST("/kline/backfill", h.KlineBackfill, writeMW...)
	d.GET("/fetch/job/:job_id", h.FetchJob, readMW...)
	d.POST("/fetch/job/:job_id/cancel", h.FetchJobCancel, writeMW...)

	d.POST("/backup", h.BackupStart, adminMW...)
	d.GET("/backup/:task_id", h.BackupStatus, adminMW...)
	d.POST("/backup/:task_id/cancel", h.BackupCancel, adminMW...)
	d.GET("/backup/:task_id/download", h.BackupDownload, adminMW...)
	d.POST("/purge-beijing", h.PurgeBeijing, adminMW...)
	d.GET("/purge-beijing/:task_id", h.PurgeBeijingStatus, adminMW...)
}
