// Package zengzt 迁移曾涨停观察池。
//
// 「曾涨停」= 东财炸板池口径（当日触及涨停但收盘未封死），
// 只使用 break_pool，日期差以 trade_calendar 为准。
// 每只票在 15 交易日窗口内只出现一次，归入最近一次曾涨停档位，
// 窗内累计触板次数用 times 标注。
package zengzt

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/labstack/echo/v5"
)

const (
	window      = 15 // 观察期：最近 15 个交易日
	recentSlots = 8  // 0~7 单列成档，8~14 收进「更早」
)

var slotLabels = []string{
	"今日曾涨停", "昨日曾涨停", "前天曾涨停", "大前天曾涨停",
	"4天前曾涨停", "5天前曾涨停", "6天前曾涨停", "7天前曾涨停",
	"更早(8-15日)曾涨停",
}

// Service 是观察池业务逻辑。
type Service struct {
	store *store.Store
	now   func() time.Time
}

// NewService 创建服务。
func NewService(st *store.Store) *Service {
	return &Service{store: st, now: time.Now}
}

// Pool 返回观察池数据。
func (s *Service) Pool(ctx context.Context) (map[string]any, error) {
	today := s.now().In(timeutil.CN).Format(timeutil.DateLayout)
	days, err := s.store.RecentTradingDays(ctx, today, window)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(days) == 0 {
		return emptyPayload(), nil
	}

	dayIndex := make(map[string]int, len(days)) // 最新 = 0
	for i, d := range days {
		dayIndex[d] = i
	}
	start, end := days[len(days)-1], days[0]
	rows, err := s.store.GetPool(ctx, store.PoolBreak, start, end)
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
			"code":        code,
			"name":        orEmpty(r["name"]),
			"slot":        slot,
			"slot_label":  slotLabels[slot],
			"zt_date":     dbval.String(r, "date"),
			"days_ago":    daysAgo,
			"times":       n,
			"pct":         r["pct"],
			"price":       r["price"],
			"limit_price": r["limit_price"],
			"amount":      r["amount"],
			"turnover":    r["turnover"],
			"first_seal":  r["first_seal"],
			"break_count": r["break_count"],
			"amplitude":   r["amplitude"],
			"industry":    r["industry"],
		})
	}

	// 同档内按曾涨停日期倒序，再按代码，保证缓存前后顺序稳定。
	sort.SliceStable(items, func(i, j int) bool {
		si, sj := items[i]["slot"].(int), items[j]["slot"].(int)
		if si != sj {
			return si < sj
		}
		di, dj := dateKey(items[i]["zt_date"]), dateKey(items[j]["zt_date"])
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

// Pool 处理 GET /api/zengzt/pool（缓存 300s）。
func (h *Handler) Pool(c *echo.Context) error {
	ctx := c.Request().Context()
	var (
		payload any
		err     error
	)
	if h.cache != nil {
		payload, err = h.cache.GetOrSet(ctx, cache.Key("api", "zengzt/pool", map[string]any{}),
			300*time.Second, func(ctx context.Context) (any, error) { return h.svc.Pool(ctx) })
	} else {
		payload, err = h.svc.Pool(ctx)
	}
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Register 注册路由。
func Register(g *echo.Group, h *Handler, mw ...echo.MiddlewareFunc) {
	g.GET("/zengzt/pool", h.Pool, mw...)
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

func orEmpty(v any) string { return dbval.AsString(v) }
