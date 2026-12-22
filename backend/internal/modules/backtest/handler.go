package backtest

import (
	"context"
	"strconv"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/tasks"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
)

// Input 是回测请求。
type Input struct {
	Strategy string         `json:"strategy"`
	Start    string         `json:"start"`
	End      string         `json:"end"`
	Params   map[string]any `json:"params"`
	BuyRule  string         `json:"buy_rule"`
	HoldDays int            `json:"hold_days"`
}

// Handler 是回测 HTTP 处理器。
type Handler struct {
	svc   *Service
	tasks *tasks.Manager
}

// NewHandler 创建处理器。
func NewHandler(svc *Service, taskManager *tasks.Manager) *Handler {
	return &Handler{svc: svc, tasks: taskManager}
}

// Run 处理 POST /api/backtest（异步）。
func (h *Handler) Run(c *echo.Context) error {
	var in Input
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if in.Strategy == "" || in.Start == "" || in.End == "" {
		return apperr.Validation("strategy/start/end 必填")
	}
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	st := h.svc.store
	tid := h.tasks.Submit(func() (any, error) {
		result, err := h.svc.Run(context.Background(), in.Strategy, in.Start, in.End,
			in.Params, in.BuyRule, in.HoldDays)
		if err != nil {
			return nil, err
		}
		params := map[string]any{
			"params": in.Params, "buy_rule": in.BuyRule, "hold_days": in.HoldDays,
		}
		runID, err := st.SaveBacktestRun(context.Background(), in.Strategy, in.Start, in.End,
			params, result["metrics"].(map[string]any))
		if err != nil {
			return nil, err
		}
		result["run_id"] = runID
		return result, nil
	})
	return httpx.Success(c, map[string]any{"task_id": tid, "status": "running"})
}

// Task 处理 GET /api/backtest/task/:tid。
func (h *Handler) Task(c *echo.Context) error {
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	task, ok := h.tasks.Get(c.Param("tid"))
	if !ok {
		return apperr.NotFound("任务不存在或已过期")
	}
	return httpx.Success(c, task)
}

// Runs 处理 GET /api/backtest/runs?limit=。
func (h *Handler) Runs(c *echo.Context) error {
	limit := 20
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("limit: 必须是整数")
		}
		limit = n
	}
	rows, err := h.svc.store.RecentBacktestRuns(c.Request().Context(), limit)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, map[string]any{"runs": rows})
}
