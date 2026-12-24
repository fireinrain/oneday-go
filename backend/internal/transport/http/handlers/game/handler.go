package game

import (
	"context"
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/modules/game"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/tasks"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是模拟游戏 HTTP 处理器。
type Handler struct {
	svc   *game.Service
	tasks *tasks.Manager
}

// NewHandler 创建处理器；taskManager 可为 nil（/new 将返回 503）。
func NewHandler(svc *game.Service, taskManager *tasks.Manager) *Handler {
	return &Handler{svc: svc, tasks: taskManager}
}

// New 处理 POST /api/game/new（异步，返回 task_id）。
func (h *Handler) New(c *echo.Context) error {
	var in game.NewInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if h.tasks == nil {
		return apperr.Unavailable("任务池未配置")
	}
	tid, err := h.tasks.Submit(c.Request().Context(), tasks.SubmitOptions{Kind: "game-new"},
		func(ctx context.Context) (any, error) {
			return h.svc.New(ctx, in)
		})
	if err != nil {
		return tasks.SubmitError(err)
	}
	return httpx.Success(c, map[string]any{"task_id": tid, "status": "running"})
}

// Task 处理 GET /api/game/task/:tid。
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

// Action 处理 POST /api/game/:sid/action。
func (h *Handler) Action(c *echo.Context) error {
	sid, err := pathID(c, "sid")
	if err != nil {
		return err
	}
	var in game.ActionInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.Action(c.Request().Context(), sid, in)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Detail 处理 GET /api/game/:sid。
func (h *Handler) Detail(c *echo.Context) error {
	sid, err := pathID(c, "sid")
	if err != nil {
		return err
	}
	data, err := h.svc.Detail(c.Request().Context(), sid)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// History 处理 GET /api/game/history。
func (h *Handler) History(c *echo.Context) error {
	page, pageSize := 1, 10
	if raw := c.QueryParam("page"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			page = n
		}
	}
	if raw := c.QueryParam("page_size"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			pageSize = n
		}
	}
	items, total, pages, err := h.svc.History(c.Request().Context(), page, pageSize)
	if err != nil {
		return err
	}
	// 服务端已夹取 page/page_size，这里按同样规则回填分页元信息。
	pageSize = game.ClampInt(pageSize, 1, 100)
	if page < 1 {
		page = 1
	}
	if page > pages {
		page = pages
	}
	return httpx.Success(c, httpx.Paginated(items, total, page, pageSize))
}

// Remove 处理 DELETE /api/game/:sid。
func (h *Handler) Remove(c *echo.Context) error {
	sid, err := pathID(c, "sid")
	if err != nil {
		return err
	}
	n, err := h.svc.Remove(c.Request().Context(), sid)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"deleted": n})
}

func pathID(c *echo.Context, name string) (int64, error) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.BadRequest(name + " 不合法")
	}
	return id, nil
}
