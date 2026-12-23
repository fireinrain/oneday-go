// Package calendar 提供交易日与交易日历的只读 HTTP 接口。
//
// 行为对齐原 Python 的 /api/trading-day 与 /api/trade-calendar：
//   - trading-day：日历未收录时按工作日近似（周一至周五为交易日）；
//   - trade-calendar：返回某年所有开市日。
//
// 与原实现的差异：原系统在日历年缺失时会现场抓取 akshare 日历；
// Go 端暂未接入日历抓取，只读本地 trade_calendar（已记录于 known-issues）。
package calendar

import (
	"context"
	"strconv"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
)

// Handler 是交易日相关处理器。
type Handler struct {
	cal   *store.Store
	cache *cache.Cache
	fetch func(ctx context.Context) ([]string, error)
}

// NewHandler 创建处理器；cache 可为 nil。
func NewHandler(cal *store.Store, c *cache.Cache) *Handler {
	return &Handler{cal: cal, cache: c}
}

// WithCalendarFetcher 注入交易日历抓取器（本地缺该年份时按需补拉）。
func (h *Handler) WithCalendarFetcher(f func(ctx context.Context) ([]string, error)) *Handler {
	h.fetch = f
	return h
}

// ensureYear 在日历年缺失时抓取并写入一次。
// 抓取失败不阻断接口：沿用原有的工作日近似行为。
func (h *Handler) ensureYear(ctx context.Context, year int) {
	exists, err := h.cal.CalendarYearExists(ctx, year)
	if err != nil || exists || h.fetch == nil {
		return
	}
	dates, err := h.fetch(ctx)
	if err != nil || len(dates) == 0 {
		return
	}
	_, _ = h.cal.SaveTradeCalendar(ctx, dates)
}

// TradingDay 处理 GET /api/trading-day?date=YYYYMMDD。
//
// 兼容原接口的参数名：Python 端签名是 date_，FastAPI 未加 alias，
// 因此实际查询参数为 date_；新前端使用 date。两者都接受，date 优先。
func (h *Handler) TradingDay(c *echo.Context) error {
	date := c.QueryParam("date")
	if date == "" {
		date = c.QueryParam("date_")
	}
	if date == "" {
		date = timeutil.Now().Format(timeutil.DateLayout)
	}
	dt, err := time.ParseInLocation(timeutil.DateLayout, date, timeutil.CN)
	if err != nil {
		return apperr.BadRequest("日期格式应为 YYYYMMDD")
	}
	h.ensureYear(c.Request().Context(), dt.Year())

	payload, err := h.cached(c.Request().Context(),
		cache.Key("api", "main/trading_day", map[string]any{"date": date}),
		time.Hour,
		func(ctx context.Context) (any, error) {
			open, err := h.cal.IsTradingDay(ctx, date)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			if open == nil {
				// 日历未收录：按工作日近似，与原系统一致。
				wd := dt.Weekday()
				isOpen := wd != time.Saturday && wd != time.Sunday
				return map[string]any{"date": date, "is_trading_day": isOpen}, nil
			}
			return map[string]any{"date": date, "is_trading_day": *open}, nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// TradeCalendar 处理 GET /api/trade-calendar?year=YYYY。
func (h *Handler) TradeCalendar(c *echo.Context) error {
	year := 0
	if raw := c.QueryParam("year"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperr.Validation("year 必须是整数")
		}
		year = n
	}
	if year <= 0 {
		year = timeutil.Now().Year()
	}
	h.ensureYear(c.Request().Context(), year)

	payload, err := h.cached(c.Request().Context(),
		cache.Key("api", "main/trade_calendar", map[string]any{"year": year}),
		24*time.Hour,
		func(ctx context.Context) (any, error) {
			days, err := h.cal.CalendarYear(ctx, year)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			return map[string]any{"year": year, "trading_days": days, "count": len(days)}, nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

func (h *Handler) cached(ctx context.Context, key string, ttl time.Duration, fn func(context.Context) (any, error)) (any, error) {
	if h.cache == nil {
		return fn(ctx)
	}
	return h.cache.GetOrSet(ctx, key, ttl, fn)
}
