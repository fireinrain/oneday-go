package fundflow

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/fundflow"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	"github.com/fireinrain/oneday-go/backend/internal/shared/marketclock"
)

// Handler 是资金趋势 HTTP 处理器（只读端点）。
type Handler struct {
	svc   *fundflow.Service
	cache *cache.Cache
}

// NewHandler 创建处理器；cache 可为 nil。
func NewHandler(svc *fundflow.Service, c *cache.Cache) *Handler {
	return &Handler{svc: svc, cache: c}
}

// Dates 处理 GET /api/ff/dates。
func (h *Handler) Dates(c *echo.Context) error {
	dates, err := h.svc.SectorDates(c.Request().Context())
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, map[string]any{"dates": dates})
}

// Board 处理 GET /api/ff/board?date=&biz=&win=。
func (h *Handler) Board(c *echo.Context) error {
	biz, err := bizParam(c)
	if err != nil {
		return err
	}
	win, err := intParam(c, "win", 1, 1, 120)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	dates, err := h.svc.SectorDates(ctx)
	if err != nil {
		return apperr.Internal(err)
	}
	if len(dates) == 0 {
		return apperr.BadRequest("暂无板块资金数据，请先抓取")
	}
	date := c.QueryParam("date")
	if date == "" {
		date = dates[len(dates)-1]
	}
	rows, err := h.svc.BoardRank(ctx, date, biz, win)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, map[string]any{"date": date, "biz": biz, "win": win, "rows": rows})
}

// History 处理 GET /api/ff/history?code=&biz=&days=。
func (h *Handler) History(c *echo.Context) error {
	code := c.QueryParam("code")
	if code == "" {
		return apperr.Validation("code: 必填")
	}
	biz, err := bizParam(c)
	if err != nil {
		return err
	}
	days, err := intParam(c, "days", 120, 10, 250)
	if err != nil {
		return err
	}
	data, err := h.svc.BoardHistory(c.Request().Context(), code, biz, days)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, data)
}

// RankDays 处理 GET /api/ff/rank-days?board=。
func (h *Handler) RankDays(c *echo.Context) error {
	board := c.QueryParam("board")
	if board == "" {
		board = "amount"
	}
	dates, err := h.svc.RankDays(c.Request().Context(), board)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"board": board, "dates": dates})
}

// RankHistory 处理 GET /api/ff/rank-history?board=&code=&date=&days=。
func (h *Handler) RankHistory(c *echo.Context) error {
	board := c.QueryParam("board")
	if board == "" {
		board = "amount"
	}
	days, err := intParam(c, "days", 60, 1, 500)
	if err != nil {
		return err
	}
	data, err := h.svc.RankHistory(c.Request().Context(), board,
		c.QueryParam("code"), c.QueryParam("date"), days)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

func bizParam(c *echo.Context) (string, error) {
	biz := c.QueryParam("biz")
	if biz == "" {
		biz = "industry"
	}
	if biz != "industry" && biz != "concept" {
		return "", apperr.BadRequest("biz must be industry|concept")
	}
	return biz, nil
}

func intParam(c *echo.Context, name string, def, min, max int) (int, error) {
	raw := c.QueryParam(name)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min || n > max {
		return 0, apperr.Validation(name + ": 必须在 " + strconv.Itoa(min) + "-" + strconv.Itoa(max) + " 之间")
	}
	return n, nil
}

// Import 处理 POST /api/ff/import：导入外部补全的历史板块资金快照。
func (h *Handler) Import(c *echo.Context) error {
	var in struct {
		Rows []map[string]any `json:"rows"`
		Data []map[string]any `json:"data"`
	}
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	rows := in.Rows
	if len(rows) == 0 {
		rows = in.Data
	}
	data, err := h.svc.ImportHistory(c.Request().Context(), rows)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Fetch 处理 POST /api/ff/fetch：抓取最新交易日板块资金快照。
func (h *Handler) Fetch(c *echo.Context) error {
	res, err := h.svc.EnsureSectorFlow(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// MarketAmountTop 处理 GET /api/ff/market-amount-top?limit=。
func (h *Handler) MarketAmountTop(c *echo.Context) error {
	limit := 20
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 50 {
			return apperr.Validation("limit: 必须在 1-50 之间")
		}
		limit = n
	}
	data, err := h.svc.MarketAmountTop(c.Request().Context(), limit)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// CybWeightTop 处理 GET /api/ff/cyb-weight-top?limit=&asof=。
func (h *Handler) CybWeightTop(c *echo.Context) error {
	limit := 10
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 20 {
			return apperr.Validation("limit: 必须在 1-20 之间")
		}
		limit = n
	}
	asof := c.QueryParam("asof")
	ctx := c.Request().Context()
	load := func(ctx context.Context) (any, error) { return h.svc.CybWeightTop(ctx, limit, asof) }

	if h.cache == nil {
		data, err := load(ctx)
		if err != nil {
			return err
		}
		return httpx.Success(c, data)
	}
	ttl := 300 * time.Second
	switch marketclock.Status(time.Now()) {
	case "open":
		ttl = 30 * time.Second
	case "lunch":
		ttl = 60 * time.Second
	}
	payload, err := h.cache.GetOrSetJSON(ctx,
		cache.Key("api", "ff_cyb_weight_top", map[string]any{"limit": limit, "asof": asof}), ttl, load)
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// RealtimeFlow 处理 GET /api/ff/realtime-flow（按市场状态分级缓存 + stale 回退）。
func (h *Handler) RealtimeFlow(c *echo.Context) error {
	ctx := c.Request().Context()
	key := cache.Key("api", "fundflow/realtime_flow", map[string]any{})
	status := marketclock.Status(time.Now())

	if h.cache != nil {
		var cached map[string]any
		if h.cache.GetJSON(ctx, key, &cached) {
			cached["market_status"] = status
			cached["cached"] = true
			return httpx.Success(c, cached)
		}
	}

	data, err := h.svc.RealtimeFlow(ctx)
	if err != nil {
		if h.cache != nil {
			var stale map[string]any
			if h.cache.GetJSON(ctx, key, &stale) {
				slog.Default().Warn("资金流数据源不可用，已回退缓存", "error", err)
				stale["error"] = "数据源暂不可用，已回退缓存"
				stale["market_status"] = status
				return httpx.Success(c, stale)
			}
		}
		return err
	}
	data["market_status"] = status
	if h.cache != nil {
		ttl := 600 * time.Second
		switch status {
		case "open":
			ttl = 5 * time.Second
		case "lunch":
			ttl = 30 * time.Second
		}
		h.cache.SetJSON(ctx, key, data, ttl)
	}
	return httpx.Success(c, data)
}
