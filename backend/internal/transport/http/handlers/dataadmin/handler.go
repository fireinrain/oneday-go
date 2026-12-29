package dataadmin

import (
	"errors"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/dataadmin"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是数据管理 HTTP 处理器。
type Handler struct {
	svc       *dataadmin.Service
	backups   *dataadmin.BackupManager
	klineJobs *dataadmin.KlineJobManager
	purges    *dataadmin.PurgeManager
}

// NewHandler 创建处理器；backups / klineJobs / purges 可为 nil（对应端点返回 503）。
func NewHandler(svc *dataadmin.Service, backups *dataadmin.BackupManager, klineJobs *dataadmin.KlineJobManager, purges *dataadmin.PurgeManager) *Handler {
	return &Handler{svc: svc, backups: backups, klineJobs: klineJobs, purges: purges}
}

// Status 处理 GET /api/data/status。
func (h *Handler) Status(c *echo.Context) error {
	data, err := h.svc.Status(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Pool 处理 GET /api/data/pool?kind=&start=&end=。
func (h *Handler) Pool(c *echo.Context) error {
	kind := c.QueryParam("kind")
	if kind == "" {
		kind = "limit_up"
	}
	data, err := h.svc.Pool(c.Request().Context(), kind, c.QueryParam("start"), c.QueryParam("end"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// BackupStart 处理 POST /api/data/backup。
func (h *Handler) BackupStart(c *echo.Context) error {
	if h.backups == nil {
		return apperr.Unavailable("备份功能未配置")
	}
	return httpx.Success(c, h.backups.Start(c.Request().Context()))
}

// BackupStatus 处理 GET /api/data/backup/:task_id。
func (h *Handler) BackupStatus(c *echo.Context) error {
	if h.backups == nil {
		return apperr.Unavailable("备份功能未配置")
	}
	st, err := h.backups.Get(c.Param("task_id"))
	if err != nil {
		return backupErr(err)
	}
	return httpx.Success(c, st)
}

// BackupCancel 处理 POST /api/data/backup/:task_id/cancel。
func (h *Handler) BackupCancel(c *echo.Context) error {
	if h.backups == nil {
		return apperr.Unavailable("备份功能未配置")
	}
	res, err := h.backups.Cancel(c.Param("task_id"))
	if err != nil {
		return backupErr(err)
	}
	return httpx.Success(c, res)
}

// BackupDownload 处理 GET /api/data/backup/:task_id/download。
// 响应发送完毕后立即删除产物。
func (h *Handler) BackupDownload(c *echo.Context) error {
	if h.backups == nil {
		return apperr.Unavailable("备份功能未配置")
	}
	taskID := c.Param("task_id")
	path, filename, err := h.backups.Download(taskID)
	if err != nil {
		return backupErr(err)
	}
	defer h.backups.Release(taskID)
	return c.Attachment(path, filename)
}

func backupErr(err error) error {
	if errors.Is(err, dataadmin.ErrBackupNotFound) {
		return apperr.NotFound("task not found or not finished")
	}
	return apperr.Internal(err)
}

// Health 处理 GET /api/data/health。
func (h *Handler) Health(c *echo.Context) error {
	data, err := h.svc.Health(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// KlineBackfill 处理 POST /api/data/kline/backfill。
func (h *Handler) KlineBackfill(c *echo.Context) error {
	var in struct {
		Start string   `json:"start"`
		End   string   `json:"end"`
		Codes []string `json:"codes"`
	}
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if len(in.Start) != 8 || len(in.End) != 8 || !allDigits(in.Start) || !allDigits(in.End) {
		return apperr.Validation("start/end: 必须是 YYYYMMDD")
	}
	if h.klineJobs == nil {
		return apperr.Unavailable("日线补全未配置")
	}
	res, err := h.klineJobs.Start(c.Request().Context(), in.Start, in.End)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, res)
}

// FetchJob 处理 GET /api/data/fetch/job/:job_id（抓取/补全任务通用）。
func (h *Handler) FetchJob(c *echo.Context) error {
	if h.klineJobs == nil {
		return apperr.Unavailable("任务管理未配置")
	}
	job, err := h.klineJobs.Get(c.Param("job_id"))
	if errors.Is(err, dataadmin.ErrJobNotFound) {
		return apperr.NotFound("job not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, job)
}

// FetchJobCancel 处理 POST /api/data/fetch/job/:job_id/cancel。
func (h *Handler) FetchJobCancel(c *echo.Context) error {
	if h.klineJobs == nil {
		return apperr.Unavailable("任务管理未配置")
	}
	if err := h.klineJobs.Cancel(c.Param("job_id")); err != nil {
		if errors.Is(err, dataadmin.ErrJobNotFound) {
			return apperr.NotFound("job not found")
		}
		return apperr.Internal(err)
	}
	return httpx.Success(c, map[string]any{"ok": true})
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Fetch 处理 POST /api/data/fetch（异步抓取区间池数据）。
func (h *Handler) Fetch(c *echo.Context) error {
	var in struct {
		Start string   `json:"start"`
		End   string   `json:"end"`
		Codes []string `json:"codes"`
	}
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if len(in.Start) != 8 || len(in.End) != 8 || !allDigits(in.Start) || !allDigits(in.End) {
		return apperr.Validation("start/end: 必须是 YYYYMMDD")
	}
	days, err := dataadmin.TradingDaysBetween(time.Now(), in.Start, in.End)
	if err != nil {
		return apperr.Validation("start/end: 必须是 YYYYMMDD")
	}
	if len(days) == 0 {
		return httpx.Success(c, map[string]any{"job_id": nil, "requested": 0, "finished": true})
	}
	if h.klineJobs == nil {
		return apperr.Unavailable("任务管理未配置")
	}
	job := h.klineJobs.StartPoolFetch(days)
	return httpx.Success(c, map[string]any{"job_id": job.JobID, "requested": len(days), "started": true})
}

// Today 处理 POST /api/data/today。
func (h *Handler) Today(c *echo.Context) error {
	res, err := h.svc.Today(c.Request().Context())
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, res)
}

// PurgeBeijing 处理 POST /api/data/purge-beijing：启动北交所/北证/新三板数据清理后台任务。
// 仅超级管理员可调用（与数据备份同组 adminMW），不可恢复，前端需二次确认。
func (h *Handler) PurgeBeijing(c *echo.Context) error {
	if h.purges == nil {
		return apperr.Unavailable("北交所数据清理功能未配置")
	}
	return httpx.Success(c, h.purges.Start())
}

// PurgeBeijingStatus 处理 GET /api/data/purge-beijing/:task_id：查询清理任务进度。
func (h *Handler) PurgeBeijingStatus(c *echo.Context) error {
	if h.purges == nil {
		return apperr.Unavailable("北交所数据清理功能未配置")
	}
	st, err := h.purges.Get(c.Param("task_id"))
	if errors.Is(err, dataadmin.ErrPurgeNotFound) {
		return apperr.NotFound("task not found or expired")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, st)
}
