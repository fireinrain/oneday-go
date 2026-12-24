package track

import (
	"context"
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/modules/track"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/tasks"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是跟踪池 HTTP 处理器。
type Handler struct {
	svc   *track.Service
	tasks *tasks.Manager
}

// NewHandler 创建处理器；tasks 可为 nil（异步端点将返回 503）。
func NewHandler(svc *track.Service, taskManager *tasks.Manager) *Handler {
	return &Handler{svc: svc, tasks: taskManager}
}

// Refresh 处理 POST /api/track/refresh（异步，返回 task_id）。
func (h *Handler) Refresh(c *echo.Context) error {
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	tid, err := h.tasks.Submit(c.Request().Context(), tasks.SubmitOptions{Kind: "track-refresh"},
		func(ctx context.Context) (any, error) {
			return h.svc.RefreshAll(ctx, track.CatchUpLookback)
		})
	if err != nil {
		return tasks.SubmitError(err)
	}
	return httpx.Success(c, map[string]any{"task_id": tid, "status": "running"})
}

// Task 处理 GET /api/track/task/:tid。
func (h *Handler) Task(c *echo.Context) error {
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	task, ok := h.tasks.Get(tasks.TaskID(c.Param("tid")))
	if !ok {
		return apperr.NotFound("任务不存在或已过期")
	}
	return httpx.Success(c, task)
}

// CatchUp 处理 POST /api/track/catch-up（异步）。
func (h *Handler) CatchUp(c *echo.Context) error {
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	lookback := track.CatchUpLookback
	if raw := c.QueryParam("lookback"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("lookback: 必须是整数")
		}
		lookback = n
	}
	start, end := c.QueryParam("start"), c.QueryParam("end")
	tid, err := h.tasks.Submit(c.Request().Context(), tasks.SubmitOptions{Kind: "track-catch-up"},
		func(ctx context.Context) (any, error) {
			return h.svc.CatchUpPool(ctx, start, end, lookback)
		})
	if err != nil {
		return tasks.SubmitError(err)
	}
	return httpx.Success(c, map[string]any{"task_id": tid, "status": "running"})
}

// Pool 处理 GET /api/track/pool。
func (h *Handler) Pool(c *echo.Context) error {
	f := track.Filter{
		Status:   c.QueryParam("status"),
		Industry: c.QueryParam("industry"),
		SortBy:   c.QueryParam("sort_by"),
		SortDir:  c.QueryParam("sort_dir"),
		View:     c.QueryParam("view"),
	}
	if f.SortBy == "" {
		f.SortBy = "entry_score"
	}
	if f.SortDir == "" {
		f.SortDir = "desc"
	}
	if f.View == "" {
		f.View = "todo"
	}
	var err error
	if f.MinDays, err = optionalInt(c, "min_days"); err != nil {
		return err
	}
	if f.MaxDays, err = optionalInt(c, "max_days"); err != nil {
		return err
	}
	rows, err := h.svc.Pool(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"pool": rows})
}

// Detail 处理 GET /api/track/pool/:tid。
func (h *Handler) Detail(c *echo.Context) error {
	tid, err := pathID(c, "tid")
	if err != nil {
		return err
	}
	data, err := h.svc.Detail(c.Request().Context(), tid)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Ready 处理 GET /api/track/ready。
func (h *Handler) Ready(c *echo.Context) error {
	rows, err := h.svc.Ready(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"pool": rows})
}

// Summary 处理 GET /api/track/summary。
func (h *Handler) Summary(c *echo.Context) error {
	data, err := h.svc.Summary(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// BacktestStats 处理 GET /api/track/backtest-stats。
func (h *Handler) BacktestStats(c *echo.Context) error {
	data, err := h.svc.BacktestStats(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Confirm 处理 POST /api/track/pool/:tid/confirm。
func (h *Handler) Confirm(c *echo.Context) error {
	id, err := pathID(c, "tid")
	if err != nil {
		return err
	}
	if err := h.svc.Confirm(c.Request().Context(), id); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"status": "ok"})
}

// Exit 处理 POST /api/track/pool/:tid/exit。
func (h *Handler) Exit(c *echo.Context) error {
	id, err := pathID(c, "tid")
	if err != nil {
		return err
	}
	if err := h.svc.Exit(c.Request().Context(), id); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"status": "ok"})
}

// Remove 处理 DELETE /api/track/pool/:tid。
func (h *Handler) Remove(c *echo.Context) error {
	id, err := pathID(c, "tid")
	if err != nil {
		return err
	}
	if err := h.svc.Remove(c.Request().Context(), id); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"status": "ok"})
}

// BatchRemove 处理 DELETE /api/track/pool。
func (h *Handler) BatchRemove(c *echo.Context) error {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if len(in.IDs) == 0 {
		return apperr.Validation("ids: 至少一项")
	}
	removed, err := h.svc.BatchRemove(c.Request().Context(), in.IDs)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"status": "ok", "removed": removed})
}

// Purge 处理 POST /api/track/purge?dry_run=true&days=7。
func (h *Handler) Purge(c *echo.Context) error {
	dryRun := true
	if raw := c.QueryParam("dry_run"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("dry_run: 必须是布尔值")
		}
		dryRun = v
	}
	days := 7
	if raw := c.QueryParam("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("days: 必须是整数")
		}
		days = n
	}
	out, err := h.svc.Purge(c.Request().Context(), dryRun, days)
	if err != nil {
		return err
	}
	return httpx.Success(c, out)
}

func pathID(c *echo.Context, name string) (int64, error) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.BadRequest(name + " 不合法")
	}
	return id, nil
}

func optionalInt(c *echo.Context, name string) (*int, error) {
	raw := c.QueryParam(name)
	if raw == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return nil, apperr.Validation(name + ": 必须是整数")
	}
	return &n, nil
}

// Add 处理 POST /api/track/add。
func (h *Handler) Add(c *echo.Context) error {
	var in struct {
		Code   string `json:"code"`
		ZTDate string `json:"zt_date"`
	}
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	id, err := h.svc.AddManual(c.Request().Context(), in.Code, in.ZTDate)
	if err != nil {
		return apperr.Internal(err)
	}
	if id == 0 {
		return apperr.BadRequest("添加失败：已存在或数据不足")
	}
	return httpx.Success(c, map[string]any{"status": "ok", "id": id})
}

// PoolFromDate 处理 POST /api/track/pool-from/:date。
func (h *Handler) PoolFromDate(c *echo.Context) error {
	n, err := h.svc.PoolFromLimitUp(c.Request().Context(), c.Param("date"))
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, map[string]any{"status": "ok", "added": n})
}
