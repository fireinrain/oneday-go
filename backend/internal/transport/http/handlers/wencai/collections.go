package wencai

import (
	"strconv"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/wencai"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

func pathID(c *echo.Context, name, label string) (int64, error) {
	raw := c.Param(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.Validation(label + " ID 无效")
	}
	return id, nil
}

// ListFavorites 处理 GET /api/wencai/favorites。
func (h *Handler) ListFavorites(c *echo.Context) error {
	items, err := h.svc.ListFavorites(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"items": items})
}

// AddFavorite 处理 POST /api/wencai/favorites。
func (h *Handler) AddFavorite(c *echo.Context) error {
	var in wencai.FavoriteInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	item, err := h.svc.AddFavorite(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, item)
}

// DeleteFavorite 处理 DELETE /api/wencai/favorites/:fid。
func (h *Handler) DeleteFavorite(c *echo.Context) error {
	id, err := pathID(c, "fid", "收藏")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteFavorite(c.Request().Context(), id); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"deleted": true})
}

// ListSubscriptions 处理 GET /api/wencai/subscriptions。
func (h *Handler) ListSubscriptions(c *echo.Context) error {
	items, err := h.svc.ListSubscriptions(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"items": items})
}

// CreateSubscription 处理 POST /api/wencai/subscriptions。
func (h *Handler) CreateSubscription(c *echo.Context) error {
	var in wencai.SubscriptionInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	res, err := h.svc.CreateSubscription(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// UpdateSubscription 处理 PUT /api/wencai/subscriptions/:sid。
func (h *Handler) UpdateSubscription(c *echo.Context) error {
	id, err := pathID(c, "sid", "策略订阅")
	if err != nil {
		return err
	}
	var in wencai.SubscriptionUpdate
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	res, err := h.svc.UpdateSubscription(c.Request().Context(), id, in)
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// DeleteSubscription 处理 DELETE /api/wencai/subscriptions/:sid。
func (h *Handler) DeleteSubscription(c *echo.Context) error {
	id, err := pathID(c, "sid", "策略订阅")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteSubscription(c.Request().Context(), id); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"deleted": true})
}

// RunSubscription 处理 POST /api/wencai/subscriptions/:sid/run（手动立即运行）。
func (h *Handler) RunSubscription(c *echo.Context) error {
	id, err := pathID(c, "sid", "策略订阅")
	if err != nil {
		return err
	}
	run, err := h.svc.RunSubscriptionNow(c.Request().Context(), id)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"run": run})
}

// SubscriptionDetail 处理 GET /api/wencai/subscriptions/:sid。
func (h *Handler) SubscriptionDetail(c *echo.Context) error {
	id, err := pathID(c, "sid", "策略订阅")
	if err != nil {
		return err
	}
	detail, err := h.svc.SubscriptionDetail(c.Request().Context(), id)
	if err != nil {
		return err
	}
	return httpx.Success(c, detail)
}

// SubscriptionRunDetail 处理 GET /api/wencai/subscriptions/:sid/runs/:rid。
func (h *Handler) SubscriptionRunDetail(c *echo.Context) error {
	sid, err := pathID(c, "sid", "策略订阅")
	if err != nil {
		return err
	}
	rid, err := pathID(c, "rid", "运行记录")
	if err != nil {
		return err
	}
	detail, err := h.svc.SubscriptionRunDetail(c.Request().Context(), sid, rid)
	if err != nil {
		return err
	}
	return httpx.Success(c, detail)
}
