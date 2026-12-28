package nationaltm

import (
	"github.com/labstack/echo/v5"
)

// Register 注册国家投资路由到 /api 分组。
// 读取端点要求 data:read；后台任务写入要求 data:write。
func Register(g *echo.Group, h *Handler, readMW []echo.MiddlewareFunc, writeMW ...echo.MiddlewareFunc) {
	nt := g.Group("/nt", readMW...)
	nt.GET("/overview", h.Overview)
	nt.GET("/positions", h.Positions)
	nt.GET("/rank", h.Rank)
	nt.GET("/holder-portfolio", h.HolderPortfolio)
	nt.GET("/repair-status", h.RepairStatus)
	nt.GET("/report-monitor", h.ReportMonitor)
	nt.GET("/detail/:ts_code/history-costs", h.HistoryCosts)
	nt.GET("/detail/:ts_code", h.StockDetail)
	nt.GET("/history", h.History)
	nt.GET("/groups", h.Groups)
	nt.GET("/statuses", h.Statuses)
	nt.GET("/confidence-levels", h.ConfidenceLevels)
	nt.GET("/latest-date", h.LatestDate)
	nt.GET("/sync-status/:job_id", h.SyncStatus)

	nt.POST("/reanalyze", h.Reanalyze, writeMW...)
	nt.POST("/repair", h.Repair, writeMW...)
	nt.POST("/sync-test-data", h.TestData, writeMW...)
	nt.POST("/history-trace", h.HistoryTrace, writeMW...)
	nt.POST("/sync", h.Sync, writeMW...)
	nt.POST("/sync-incremental", h.SyncIncremental, writeMW...)
}
