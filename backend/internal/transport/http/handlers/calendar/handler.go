// Package calendar 提供交易日与交易日历的只读 HTTP 接口。
//
// 行为对齐原 Python 的 /api/trading-day 与 /api/trade-calendar：
//   - trading-day：年份日历已收录时，开市日表无记录即休市；整年未收录时按工作日近似；
//   - trade-calendar：返回某年所有开市日。
//
// 与原实现的差异：原系统在日历年缺失时会现场抓取 akshare 日历；
// Go 端暂未接入日历抓取，只读本地 trade_calendar（已记录于 known-issues）。
package calendar

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/calendar"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// Handler 是交易日相关处理器。
type Handler struct {
	cal   calendar.Store
	cache *cache.Cache
	fetch func(ctx context.Context) ([]string, error)
}

// NewHandler 创建处理器；cache 可为 nil。
func NewHandler(cal calendar.Store, c *cache.Cache) *Handler {
	return &Handler{cal: cal, cache: c}
}

// WithCalendarFetcher 注入交易日历抓取器（本地缺该年份时按需补拉）。
func (h *Handler) WithCalendarFetcher(f func(ctx context.Context) ([]string, error)) *Handler {
	h.fetch = f
	return h
}

// ensureYear 在日历年缺失时抓取并写入一次；返回该年日历是否已可用。
// 抓取失败不阻断接口：沿用原有的工作日近似行为。
func (h *Handler) ensureYear(ctx context.Context, year int) bool {
	exists, err := h.cal.CalendarYearExists(ctx, year)
	if err != nil {
		return false
	}
	if exists {
		return true
	}
	if h.fetch == nil {
		return false
	}
	dates, err := h.fetch(ctx)
	if err != nil || len(dates) == 0 {
		return false
	}
	if _, err := h.cal.SaveTradeCalendar(ctx, dates); err != nil {
		slog.Warn("交易日历写入失败，本次沿用工作日近似", "year", year, "error", err)
		return false
	}
	ready, err := h.cal.CalendarYearExists(ctx, year)
	if err != nil {
		return false
	}
	return ready
}

// untilEndOfDayCN 返回到东八区当日 24:00 的时长。
// trading-day 的结果在当天内不会变化，缓存到自然日结束即可。
func untilEndOfDayCN(now time.Time) time.Duration {
	n := now.In(timeutil.CN)
	y, m, d := n.Date()
	end := time.Date(y, m, d+1, 0, 0, 0, 0, timeutil.CN)
	return end.Sub(n)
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
	ctx := c.Request().Context()
	key := cache.Key("api", "main/trading_day", map[string]any{"date": date})
	// 当天缓存命中时直接返回，不再查询日历或触发缺口抓取。
	if h.cache != nil {
		var cached struct {
			Date         string `json:"date"`
			IsTradingDay bool   `json:"is_trading_day"`
		}
		if h.cache.GetJSON(ctx, key, &cached) && cached.Date == date {
			return httpx.Success(c, cached)
		}
	}

	yearReady := h.ensureYear(ctx, dt.Year())
	// 日历完整时缓存到当天结束：当天内交易日结论不会变化，首个请求之后不再回源；
	// 日历缺失/抓取失败时仍按工作日近似，保留原 1 小时缓存以便恢复后尽快纠正。
	ttl := untilEndOfDayCN(timeutil.Now())
	if !yearReady {
		ttl = time.Hour
	}

	payload, err := h.cached(ctx, key, ttl,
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

func (h *Handler) cached(ctx context.Context, key string, ttl time.Duration, fn func(context.Context) (any, error)) (json.RawMessage, error) {
	if h.cache == nil {
		v, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	return h.cache.GetOrSetJSON(ctx, key, ttl, fn)
}
