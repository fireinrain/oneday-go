// Package cbvolume 迁移可转债放量观察池。
//
// 口径与曾涨停观察一致：最近 15 个交易日滚动窗口，
// 每只转债只出现一次并归入最近一次放量档位，窗内次数用 times 标注。
// 空库懒补全与 POST /backfill 已迁移（外部数据源由路由注入）。
package cbvolume

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
)

const (
	window      = 15
	recentSlots = 8
)

var slotLabels = []string{
	"今日曾放量", "昨日曾放量", "前天曾放量", "大前天曾放量",
	"4天前曾放量", "5天前曾放量", "6天前曾放量", "7天前曾放量",
	"更早(8-15日)曾放量",
}

// Service 是观察池业务逻辑。
type Service struct {
	store    *store.Store
	now      func() time.Time
	universe UniverseSource
	klines   KlineSource
	quotes   QuoteSource
}

// NewService 创建服务。
func NewService(st *store.Store) *Service {
	return &Service{store: st, now: time.Now}
}

// Pool 返回观察池。空库时若已注入数据源，懒补一次（失败仍返回空池）。
func (s *Service) Pool(ctx context.Context) (map[string]any, error) {
	exists, err := s.store.CBVolumeExists(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !exists && s.universe != nil && s.klines != nil {
		// 懒补一次（init 标记防轮询打穿上游）；失败仍返回空池，日更会再试。
		if _, err := s.backfill(ctx, 45, false, true, false); err == nil {
			exists, _ = s.store.CBVolumeExists(ctx)
		}
	}
	if !exists {
		return emptyPayload(), nil
	}

	today := s.now().In(timeutil.CN).Format(timeutil.DateLayout)
	days, err := s.store.RecentTradingDays(ctx, today, window)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(days) == 0 {
		// 日历未覆盖时退回池内已有日期（新 → 旧），与原实现一致。
		if days, err = s.store.CBVolumeDates(ctx, window); err != nil {
			return nil, apperr.Internal(err)
		}
	}
	if len(days) == 0 {
		return emptyPayload(), nil
	}

	dayIndex := make(map[string]int, len(days))
	for i, d := range days {
		dayIndex[d] = i
	}
	start, end := days[len(days)-1], days[0]
	rows, err := s.store.CBVolumeRows(ctx, start, end)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	latest := make(map[string]map[string]any)
	times := make(map[string]int)
	for _, r := range rows {
		code := strings.TrimSpace(dbval.String(r, "code"))
		if code == "" {
			continue
		}
		times[code]++
		prev := latest[code]
		if prev == nil || dbval.String(r, "date") > dbval.String(prev, "date") {
			latest[code] = r
		}
	}

	items := make([]map[string]any, 0, len(latest))
	for code, r := range latest {
		idx, inWindow := dayIndex[dbval.String(r, "date")]
		slot := recentSlots
		if inWindow && idx < recentSlots {
			slot = idx
		}
		var daysAgo any
		if inWindow {
			daysAgo = idx
		}
		n := times[code]
		if n == 0 {
			n = 1
		}
		items = append(items, map[string]any{
			"code":         code,
			"name":         dbval.String(r, "name"),
			"market":       r["market"],
			"slot":         slot,
			"slot_label":   slotLabels[slot],
			"vol_date":     dbval.String(r, "date"),
			"days_ago":     daysAgo,
			"times":        n,
			"price":        r["price"],
			"pct":          r["pct"],
			"amount":       r["amount"],
			"ratio":        r["ratio"],
			"stock_code":   dbval.String(r, "stock_code"),
			"stock_name":   dbval.String(r, "stock_name"),
			"stock_market": r["stock_market"],
		})
	}

	sort.SliceStable(items, func(i, j int) bool {
		si, sj := items[i]["slot"].(int), items[j]["slot"].(int)
		if si != sj {
			return si < sj
		}
		di, dj := dateKey(items[i]["vol_date"]), dateKey(items[j]["vol_date"])
		if di != dj {
			return di < dj
		}
		return items[i]["code"].(string) < items[j]["code"].(string)
	})

	slots := make([]map[string]any, 0, len(slotLabels))
	for i, label := range slotLabels {
		n := 0
		for _, it := range items {
			if it["slot"].(int) == i {
				n++
			}
		}
		slots = append(slots, map[string]any{"slot": i, "label": label, "count": n})
	}
	return map[string]any{
		"items":        items,
		"slots":        slots,
		"as_of":        end,
		"trading_days": days,
	}, nil
}

// Handler 是 HTTP 处理器。
type Handler struct {
	svc   *Service
	cache *cache.Cache
}

// NewHandler 创建处理器；cache 可为 nil。
func NewHandler(svc *Service, c *cache.Cache) *Handler {
	return &Handler{svc: svc, cache: c}
}

// Pool 处理 GET /api/cb-volume/pool（缓存 300s）。
func (h *Handler) Pool(c *echo.Context) error {
	ctx := c.Request().Context()
	var (
		payload any
		err     error
	)
	if h.cache != nil {
		payload, err = h.cache.GetOrSet(ctx, cache.Key("api", "cb_volume/pool", map[string]any{}),
			300*time.Second, func(ctx context.Context) (any, error) { return h.svc.Pool(ctx) })
	} else {
		payload, err = h.svc.Pool(ctx)
	}
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Backfill 处理 POST /api/cb-volume/backfill?days=&force=（成功后失效池缓存）。
func (h *Handler) Backfill(c *echo.Context) error {
	ctx := c.Request().Context()
	days := 45
	if raw := c.QueryParam("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.BadRequest("days: 必须是整数")
		}
		days = n
	}
	force := false
	switch c.QueryParam("force") {
	case "1", "true", "True":
		force = true
	}
	data, err := h.svc.Backfill(ctx, days, force)
	if err != nil {
		return err
	}
	cleared := 0
	if h.cache != nil {
		cleared, _ = h.cache.InvalidatePrefix(ctx, "api:cb_volume")
	}
	data["cache_cleared"] = cleared
	return httpx.Success(c, data)
}

// Register 注册路由。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	g.GET("/cb-volume/pool", h.Pool, mw...)
	g.POST("/cb-volume/backfill", h.Backfill, mw...)
}

func emptyPayload() map[string]any {
	slots := make([]map[string]any, 0, len(slotLabels))
	for i, label := range slotLabels {
		slots = append(slots, map[string]any{"slot": i, "label": label, "count": 0})
	}
	return map[string]any{
		"items":        []map[string]any{},
		"slots":        slots,
		"as_of":        nil,
		"trading_days": []string{},
	}
}

func dateKey(v any) int {
	d := dbval.AsString(v)
	if n, err := strconv.Atoi(d); err == nil {
		return -n
	}
	return 0
}
