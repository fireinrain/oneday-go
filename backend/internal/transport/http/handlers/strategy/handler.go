package strategy

import (
	"context"
	"strconv"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/modules/strategy"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/tasks"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	authh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/auth"
)

// Handler 是策略 HTTP 处理器。
type Handler struct {
	svc   *strategy.Service
	tasks *tasks.Manager
}

// NewHandler 创建处理器；taskManager 可为 nil（/pick 将返回 503）。
func NewHandler(svc *strategy.Service, taskManager *tasks.Manager) *Handler {
	return &Handler{svc: svc, tasks: taskManager}
}

// Pick 处理 POST /api/pick（异步，返回 task_id）。
func (h *Handler) Pick(c *echo.Context) error {
	var in strategy.PickInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	tid, err := h.tasks.Submit(c.Request().Context(), tasks.SubmitOptions{Kind: "pick"},
		func(ctx context.Context) (any, error) {
			return h.svc.RunPick(ctx, in)
		})
	if err != nil {
		return tasks.SubmitError(err)
	}
	return httpx.Success(c, map[string]any{"task_id": tid, "status": "running"})
}

// PickTask 处理 GET /api/pick/task/:tid。
func (h *Handler) PickTask(c *echo.Context) error {
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	task, ok := h.tasks.Get(tasks.TaskID(c.Param("tid")))
	if !ok {
		return apperr.NotFound("任务不存在或已过期")
	}
	return httpx.Success(c, task)
}

// Strategies 处理 GET /api/strategies。
func (h *Handler) Strategies(c *echo.Context) error {
	return httpx.Success(c, map[string]any{"strategies": h.svc.Strategies()})
}

// Kline 处理 GET /api/stock/:code/kline（公开只读）。
func (h *Handler) Kline(c *echo.Context) error {
	// 具备 data:write 的主体才允许触发补抓并写库。
	canFetch := authh.HasPermission(c, auth.PermDataWrite)
	data, err := h.svc.Kline(c.Request().Context(), c.Param("code"),
		c.QueryParam("start"), c.QueryParam("end"), c.QueryParam("adjust"), canFetch)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// PickPerfRows 处理 GET /api/pick-perf/rows。
func (h *Handler) PickPerfRows(c *echo.Context) error {
	f := strategy.PickPerfFilter{
		Start: c.QueryParam("start"), End: c.QueryParam("end"),
		Strategy: c.QueryParam("strategy"), SignalDate: c.QueryParam("signal_date"),
	}
	includeAvoid := true
	if raw := c.QueryParam("include_avoid"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("include_avoid: 必须是布尔值")
		}
		includeAvoid = v
	}
	f.OnlyTradeable = !includeAvoid
	page, pageSize := 1, 200
	if raw := c.QueryParam("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("page: 必须是整数")
		}
		page = n
	}
	if raw := c.QueryParam("page_size"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("page_size: 必须是整数")
		}
		pageSize = n
	}
	items, total, pages, err := h.svc.PickPerfRows(c.Request().Context(), f, page, pageSize)
	if err != nil {
		return err
	}
	if pageSize < 1 {
		pageSize = 1
	}
	if pageSize > 200 {
		pageSize = 200
	}
	if page < 1 {
		page = 1
	}
	if page > pages {
		page = pages
	}
	return httpx.Success(c, httpx.Paginated(items, total, page, pageSize))
}

// PickPerfSignals 处理 GET /api/pick-perf/signals。
func (h *Handler) PickPerfSignals(c *echo.Context) error {
	date, strategyName := c.QueryParam("date"), c.QueryParam("strategy")
	if date == "" || strategyName == "" {
		return apperr.Validation("date 与 strategy 必填")
	}
	buyTiming := c.QueryParam("buy_timing")
	if buyTiming == "" {
		buyTiming = "auction"
	}
	includeAvoid := true
	if raw := c.QueryParam("include_avoid"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("include_avoid: 必须是布尔值")
		}
		includeAvoid = v
	}
	data, err := h.svc.PickPerfSignals(c.Request().Context(), date, strategyName, buyTiming, includeAvoid)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// PickPerfTask 处理 GET /api/pick-perf/task/:tid。
func (h *Handler) PickPerfTask(c *echo.Context) error {
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	task, ok := h.tasks.Get(tasks.TaskID(c.Param("tid")))
	if !ok {
		return apperr.NotFound("任务不存在或已过期")
	}
	return httpx.Success(c, task)
}

// PickPerfSummary 处理 GET /api/pick-perf/summary。
func (h *Handler) PickPerfSummary(c *echo.Context) error {
	includeAvoid := false
	if raw := c.QueryParam("include_avoid"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("include_avoid: 必须是布尔值")
		}
		includeAvoid = v
	}
	data, err := h.svc.PickPerfSummary(c.Request().Context(),
		c.QueryParam("start"), c.QueryParam("end"), includeAvoid)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// PickPerfRun 处理 POST /api/pick-perf/run（异步）。
func (h *Handler) PickPerfRun(c *echo.Context) error {
	days := 12
	if raw := c.QueryParam("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("days: 必须是整数")
		}
		days = n
	}
	if days < 1 {
		days = 1
	}
	if days > 60 {
		days = 60
	}
	force := false
	if raw := c.QueryParam("force"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("force: 必须是布尔值")
		}
		force = v
	}
	var only []string
	for _, part := range strings.Split(c.QueryParam("dates"), ",") {
		if p := strings.TrimSpace(part); p != "" {
			only = append(only, p)
		}
	}
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	end := c.QueryParam("end")
	tid, err := h.tasks.Submit(c.Request().Context(), tasks.SubmitOptions{Kind: "pick-perf-run"},
		func(ctx context.Context) (any, error) {
			return h.svc.RunRecent(ctx, end, days, nil, force, only)
		})
	if err != nil {
		return tasks.SubmitError(err)
	}
	return httpx.Success(c, map[string]any{"task_id": tid, "status": "running"})
}

// PickPerfReconcile 处理 GET /api/pick-perf/reconcile?max_age=。
func (h *Handler) PickPerfReconcile(c *echo.Context) error {
	maxAge := 5
	if raw := c.QueryParam("max_age"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 365 {
			return apperr.Validation("max_age: 必须在 0-365 之间")
		}
		maxAge = n
	}
	data, err := h.svc.ReconcileOrphans(c.Request().Context(), "", maxAge)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}
