package auction

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auction"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/tasks"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是竞价 HTTP 处理器。
type Handler struct {
	svc   *auction.Service
	tasks *tasks.Manager

	validationMu     sync.Mutex
	validationTask   tasks.TaskID
	validationMaxDay int
}

// NewHandler 创建处理器。taskManager 用于历史验证的异步重算；只读结果不依赖它。
func NewHandler(svc *auction.Service, taskManager *tasks.Manager) *Handler {
	return &Handler{svc: svc, tasks: taskManager}
}

// Dates 处理 GET /api/auction/dates。
func (h *Handler) Dates(c *echo.Context) error {
	data, err := h.svc.Dates(c.Request().Context())
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, data)
}

// Snapshot 处理 GET /api/auction/snapshot。
func (h *Handler) Snapshot(c *echo.Context) error {
	limit := 300
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 6000 {
			return apperr.Validation("limit: 必须在 1-6000 之间")
		}
		limit = n
	}
	sortKey := c.QueryParam("sort")
	if sortKey == "" {
		sortKey = "gap_pct"
	}
	order := c.QueryParam("order")
	if order == "" {
		order = "desc"
	}
	data, err := h.svc.Snapshot(c.Request().Context(), c.QueryParam("date"), sortKey, limit, order)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, data)
}

// History 处理 GET /api/auction/history。
func (h *Handler) History(c *echo.Context) error {
	limit := 120
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			return apperr.Validation("limit: 必须在 1-500 之间")
		}
		limit = n
	}
	data, err := h.svc.History(c.Request().Context(), limit)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, data)
}

// validationMaxDates 解析并规范化 max_dates 查询参数（默认 120，范围 1..240）。
func validationMaxDates(c *echo.Context) (int, error) {
	raw := c.QueryParam("max_dates")
	if raw == "" {
		return auction.DefaultValidationMaxDates, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, apperr.Validation("max_dates: 必须是整数")
	}
	return auction.NormalizeValidationMaxDates(n), nil
}

// Validation 处理 GET /api/auction/validation?max_dates=。
// 只读取持久化结果，不在 HTTP 请求线程里重算；未生成时返回 404，由前端提示
// 等待收盘后定时任务或点击“重新计算”。旧 force 参数已移除，重算走 POST /validation/refresh。
func (h *Handler) Validation(c *echo.Context) error {
	maxDates, err := validationMaxDates(c)
	if err != nil {
		return err
	}
	data, err := h.svc.ValidationCached(c.Request().Context(), maxDates)
	if err != nil {
		if errors.Is(err, auction.ErrValidationNotReady) {
			return apperr.NotFound("历史验证尚未生成，请等待收盘后自动计算或点击重新计算")
		}
		return apperr.Internal(err)
	}
	return httpx.Success(c, data)
}

// RefreshValidation 处理 POST /api/auction/validation/refresh?max_dates=。
// 提交后台任务后立即返回 task_id；同一进程内重复点击会复用正在运行的同参数任务。
func (h *Handler) RefreshValidation(c *echo.Context) error {
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	maxDates, err := validationMaxDates(c)
	if err != nil {
		return err
	}

	h.validationMu.Lock()
	if h.validationTask != "" && h.validationMaxDay == maxDates {
		if task, ok := h.tasks.Get(h.validationTask); ok &&
			(task.Status == tasks.StatusQueued || task.Status == tasks.StatusRunning) {
			tid, status := h.validationTask, task.Status
			h.validationMu.Unlock()
			return httpx.Success(c, map[string]any{
				"task_id": tid, "status": string(status), "reused": true,
			})
		}
	}
	tid, err := h.tasks.Submit(c.Request().Context(), tasks.SubmitOptions{
		Kind:    "auction-validation",
		Timeout: 30 * time.Minute,
	}, func(ctx context.Context) (any, error) {
		return h.svc.ComputeAndSaveValidation(ctx, maxDates)
	})
	if err != nil {
		h.validationMu.Unlock()
		return tasks.SubmitError(err)
	}
	h.validationTask = tid
	h.validationMaxDay = maxDates
	h.validationMu.Unlock()
	return httpx.Success(c, map[string]any{"task_id": tid, "status": "running"})
}

// ValidationTask 处理 GET /api/auction/validation/task/:tid。
func (h *Handler) ValidationTask(c *echo.Context) error {
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	task, ok := h.tasks.Get(tasks.TaskID(c.Param("tid")))
	if !ok {
		return apperr.NotFound("任务不存在或已过期")
	}
	return httpx.Success(c, task)
}

// Capture 处理 POST /api/auction/capture?date=&force=。
func (h *Handler) Capture(c *echo.Context) error {
	force := false
	if raw := c.QueryParam("force"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("force: 必须是布尔值")
		}
		force = v
	}
	data, err := h.svc.Capture(c.Request().Context(), c.QueryParam("date"), force)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}
