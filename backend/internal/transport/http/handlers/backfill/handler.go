package backfill

import (
	"context"
	"sync"

	"github.com/fireinrain/oneday-go/backend/internal/modules/backfill"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/tasks"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// DailyRunner 执行日更补跑：lightOnly=true 只跑秒级步骤并返回失败步骤名，
// false 重跑全流程并返回 "done"/"retry"。
type DailyRunner func(ctx context.Context, lightOnly bool) (any, error)

// Handler 是回补管理 HTTP 处理器。
type Handler struct {
	svc   *backfill.Service
	tasks *tasks.Manager
	daily DailyRunner
	mu    sync.RWMutex
}

// NewHandler 创建处理器；tasks 可为 nil（异步端点返回 503）。
func NewHandler(svc *backfill.Service, tasks *tasks.Manager) *Handler {
	return &Handler{svc: svc, tasks: tasks}
}

// SetDailyRunner 注入日更补跑实现（在路由注册后、服务启动前调用）。
func (h *Handler) SetDailyRunner(r DailyRunner) {
	h.mu.Lock()
	h.daily = r
	h.mu.Unlock()
}

func (h *Handler) dailyRunner() DailyRunner {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.daily
}

// Status 处理 GET /api/admin/backfill?coverage=。
func (h *Handler) Status(c *echo.Context) error {
	coverage := false
	if c.QueryParam("coverage") != "" {
		v, err := parseBool(c.QueryParam("coverage"))
		if err != nil {
			return apperr.Validation("coverage: 必须是布尔值")
		}
		coverage = v
	}
	data, err := h.svc.Status(c.Request().Context(), coverage)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Control 处理 POST /api/admin/backfill（启动/停止按年回补）。
func (h *Handler) Control(c *echo.Context) error {
	var in backfill.ControlInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.Control(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Delete 处理 POST /api/admin/backfill/delete。
func (h *Handler) Delete(c *echo.Context) error {
	var in struct {
		Year    int  `json:"year"`
		Confirm bool `json:"confirm"`
	}
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if in.Year <= 0 {
		return apperr.Validation("year: 必填")
	}
	data, err := h.svc.Delete(c.Request().Context(), in.Year)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// RebuildCoverage 处理 POST /api/admin/backfill/rebuild-coverage。
func (h *Handler) RebuildCoverage(c *echo.Context) error {
	data, err := h.svc.RebuildCoverage(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// MarketAmount 处理 POST /api/admin/backfill/market-amount。
func (h *Handler) MarketAmount(c *echo.Context) error {
	var in struct {
		Rows []backfill.MarketAmountRow `json:"rows"`
	}
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.ImportMarketAmount(c.Request().Context(), in.Rows)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// DailyRun 处理 POST /api/admin/backfill/daily-run?light_only=（异步，返回 task_id）。
func (h *Handler) DailyRun(c *echo.Context) error {
	runner := h.dailyRunner()
	if h.tasks == nil || runner == nil {
		return apperr.Unavailable("日更补跑未配置")
	}
	lightOnly := false
	if raw := c.QueryParam("light_only"); raw != "" {
		v, err := parseBool(raw)
		if err != nil {
			return apperr.Validation("light_only: 必须是布尔值")
		}
		lightOnly = v
	}
	mode := "full"
	if lightOnly {
		mode = "light"
	}
	tid, err := h.tasks.Submit(c.Request().Context(), tasks.SubmitOptions{Kind: "backfill-daily-run"},
		func(ctx context.Context) (any, error) {
			return runner(ctx, lightOnly)
		})
	if err != nil {
		return tasks.SubmitError(err)
	}
	return httpx.Success(c, map[string]any{"task_id": tid, "status": "running", "mode": mode})
}

// DailyTask 处理 GET /api/admin/backfill/daily-task/:tid。
func (h *Handler) DailyTask(c *echo.Context) error {
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	task, ok := h.tasks.Get(tasks.TaskID(c.Param("tid")))
	if !ok {
		return apperr.NotFound("任务不存在或已过期")
	}
	return httpx.Success(c, task)
}

func parseBool(raw string) (bool, error) {
	switch raw {
	case "1", "true", "True", "TRUE":
		return true, nil
	case "0", "false", "False", "FALSE":
		return false, nil
	default:
		return false, echo.ErrBadRequest
	}
}
