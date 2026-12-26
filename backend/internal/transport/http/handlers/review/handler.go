package review

import (
	"context"
	"encoding/json"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/review"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是复盘 HTTP 处理器。
type Handler struct {
	svc   *review.Service
	cache *cache.Cache
}

// NewHandler 创建处理器；cache 可为 nil。
func NewHandler(svc *review.Service, c *cache.Cache) *Handler {
	return &Handler{svc: svc, cache: c}
}

// Dates 处理 GET /api/review/dates（缓存 180s）。
func (h *Handler) Dates(c *echo.Context) error {
	payload, err := h.cached(c.Request().Context(), "review/dates", map[string]any{}, 180*time.Second,
		func(ctx context.Context) (any, error) {
			dates, err := h.svc.Dates(ctx)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			return map[string]any{"dates": dates}, nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Overview 处理 GET /api/review/overview?date=（缓存 300s）。
func (h *Handler) Overview(c *echo.Context) error {
	date := c.QueryParam("date")
	payload, err := h.cached(c.Request().Context(), "review/overview", map[string]any{"date": date}, 300*time.Second,
		func(ctx context.Context) (any, error) {
			d := date
			if d == "" {
				latest, err := h.svc.Latest(ctx)
				if err != nil {
					return nil, apperr.Internal(err)
				}
				if latest == "" {
					return nil, apperr.BadRequest("暂无数据，请先在『数据』页抓取")
				}
				d = latest
			}
			return h.svc.DailyOverview(ctx, d)
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Emotion 处理 GET /api/review/emotion?start=&end=（缓存 300s）。
//
// 与原实现的差异：原接口会对窗口内每个交易日抓取缺失的两市成交额；
// Go 端尚未迁移该抓取链路，只使用库中已有的 market_amount 数据。
func (h *Handler) Emotion(c *echo.Context) error {
	start, end := c.QueryParam("start"), c.QueryParam("end")
	payload, err := h.cached(c.Request().Context(), "review/emotion",
		map[string]any{"start": start, "end": end}, 300*time.Second,
		func(ctx context.Context) (any, error) {
			latest, early, err := h.svc.RecentWindow(ctx, 45)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			if latest == "" {
				return nil, apperr.BadRequest("暂无数据")
			}
			s, e := start, end
			if e == "" {
				e = latest
			}
			if s == "" {
				s = early
			}
			series, err := h.svc.EmotionSeries(ctx, s, e)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			return map[string]any{"series": series}, nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Ladder 处理 GET /api/review/ladder?date=（缓存 300s）。
func (h *Handler) Ladder(c *echo.Context) error {
	date := c.QueryParam("date")
	payload, err := h.cached(c.Request().Context(), "review/ladder", map[string]any{"date": date}, 300*time.Second,
		func(ctx context.Context) (any, error) {
			d := date
			if d == "" {
				latest, err := h.svc.Latest(ctx)
				if err != nil {
					return nil, apperr.Internal(err)
				}
				if latest == "" {
					return nil, apperr.BadRequest("暂无数据，请先在『数据』页抓取")
				}
				d = latest
			}
			return h.svc.Ladder(ctx, d)
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Sector 处理 GET /api/review/sector?date=|start=&end=（不缓存，与原实现一致）。
func (h *Handler) Sector(c *echo.Context) error {
	date, start, end := c.QueryParam("date"), c.QueryParam("start"), c.QueryParam("end")
	ctx := c.Request().Context()

	dates, err := h.svc.Dates(ctx)
	if err != nil {
		return apperr.Internal(err)
	}
	if len(dates) == 0 {
		return apperr.BadRequest("暂无数据")
	}
	if date == "" {
		if start == "" {
			i := len(dates) - 5
			if i < 0 {
				i = 0
			}
			start = dates[i]
		}
		if end == "" {
			end = dates[len(dates)-1]
		}
	}
	payload, err := h.svc.SectorBoard(ctx, date, start, end)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, payload)
}

func (h *Handler) cached(ctx context.Context, scope string, params any, ttl time.Duration, fn func(context.Context) (any, error)) (json.RawMessage, error) {
	if h.cache == nil {
		v, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	return h.cache.GetOrSetJSON(ctx, cache.Key("api", scope, params), ttl, fn)
}
