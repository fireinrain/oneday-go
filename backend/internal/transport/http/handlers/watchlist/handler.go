package watchlist

import (
	"strconv"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/modules/watchlist"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是自选观察 HTTP 处理器。
type Handler struct {
	svc *watchlist.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *watchlist.Service) *Handler {
	return &Handler{svc: svc}
}

// List 处理 GET /api/watchlist。
func (h *Handler) List(c *echo.Context) error {
	withQuote, err := boolQuery(c, "with_quote", true)
	if err != nil {
		return err
	}
	withPct, err := boolQuery(c, "with_pct", true)
	if err != nil {
		return err
	}
	data, err := h.svc.List(c.Request().Context(), withQuote, withPct)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Add 处理 POST /api/watchlist。
func (h *Handler) Add(c *echo.Context) error {
	var in watchlist.AddInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.Add(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Import 处理 POST /api/watchlist/import。
func (h *Handler) Import(c *echo.Context) error {
	var in watchlist.ImportInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	res, err := h.svc.Import(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// RemoveBatch 处理 DELETE /api/watchlist。
func (h *Handler) RemoveBatch(c *echo.Context) error {
	var in watchlist.BatchRemoveInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.RemoveMany(c.Request().Context(), in.IDs)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Remove 处理 DELETE /api/watchlist/:wid。
func (h *Handler) Remove(c *echo.Context) error {
	id, err := pathID(c, "wid")
	if err != nil {
		return err
	}
	if err := h.svc.Remove(c.Request().Context(), id); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"id": id})
}

// Alerts 处理 PUT /api/watchlist/:wid/alerts。
func (h *Handler) Alerts(c *echo.Context) error {
	id, err := pathID(c, "wid")
	if err != nil {
		return err
	}
	var in watchlist.AlertsInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if err := h.svc.SetAlerts(c.Request().Context(), id, in); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"id": id})
}

// Quote 处理 GET /api/watchlist/quote?codes=。
func (h *Handler) Quote(c *echo.Context) error {
	raw := c.QueryParam("codes")
	codes := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			codes = append(codes, p)
		}
	}
	data, err := h.svc.Quote(c.Request().Context(), codes)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Groups 处理 GET /api/watchlist/groups。
func (h *Handler) Groups(c *echo.Context) error {
	groups, err := h.svc.Groups(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"groups": groups})
}

// CreateGroup 处理 POST /api/watchlist/groups。
func (h *Handler) CreateGroup(c *echo.Context) error {
	var in watchlist.GroupCreateInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	id, err := h.svc.CreateGroup(c.Request().Context(), in.Name)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"id": id})
}

// UpdateGroup 处理 PUT /api/watchlist/groups/:gid。
func (h *Handler) UpdateGroup(c *echo.Context) error {
	id, err := pathID(c, "gid")
	if err != nil {
		return err
	}
	var in watchlist.GroupUpdateInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	if err := h.svc.UpdateGroup(c.Request().Context(), id, in); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"ok": true})
}

// DeleteGroup 处理 DELETE /api/watchlist/groups/:gid。
func (h *Handler) DeleteGroup(c *echo.Context) error {
	id, err := pathID(c, "gid")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteGroup(c.Request().Context(), id); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"ok": true})
}

// AddGroupItem 处理 POST /api/watchlist/groups/:gid/items。
func (h *Handler) AddGroupItem(c *echo.Context) error {
	gid, err := pathID(c, "gid")
	if err != nil {
		return err
	}
	var in watchlist.GroupItemInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	ok, err := h.svc.AddGroupItem(c.Request().Context(), gid, in.WatchlistID)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"ok": ok})
}

// RemoveGroupItem 处理 DELETE /api/watchlist/groups/:gid/items/:wid。
func (h *Handler) RemoveGroupItem(c *echo.Context) error {
	gid, err := pathID(c, "gid")
	if err != nil {
		return err
	}
	wid, err := pathID(c, "wid")
	if err != nil {
		return err
	}
	ok, err := h.svc.RemoveGroupItem(c.Request().Context(), gid, wid)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"ok": ok})
}

func pathID(c *echo.Context, name string) (int64, error) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.BadRequest(name + " 不合法")
	}
	return id, nil
}

func boolQuery(c *echo.Context, name string, def bool) (bool, error) {
	raw := c.QueryParam(name)
	if raw == "" {
		return def, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, apperr.Validation(name + ": 必须是布尔值")
	}
	return v, nil
}
