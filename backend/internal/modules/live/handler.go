package live

import (
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/hithink"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/marketclock"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// Handler 是盘面动态 HTTP 处理器。
type Handler struct {
	svc *Service
}

// NewHandler 创建处理器。
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// THSChanges 处理 GET /api/live/ths/changes。
// 数据来自同花顺官方金融数据服务的异动解读；未配置 API Key 时返回 503。
func (h *Handler) THSChanges(c *echo.Context) error {
	items, err := h.svc.THSChanges(c.Request().Context())
	if err != nil {
		return apperr.Unavailable("同花顺数据源不可用: " + err.Error())
	}
	return httpx.Success(c, map[string]any{
		"source": "ths",
		"total":  len(items),
		"items":  mapTHSChanges(items),
		"n":      marketclock.Status(time.Now()),
	})
}

// THSPopularity 处理 GET /api/live/ths/popularity?limit=。
func (h *Handler) THSPopularity(c *echo.Context) error {
	limit := 100
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			return apperr.Validation("limit: 必须在 1-200 之间")
		}
		limit = n
	}
	items, err := h.svc.THSPopularity(c.Request().Context(), limit)
	if err != nil {
		return apperr.Unavailable("同花顺数据源不可用: " + err.Error())
	}
	return httpx.Success(c, map[string]any{
		"source": "ths",
		"total":  len(items),
		"items":  mapTHSPopularity(items),
	})
}

// mapTHSChanges 映射为原接口形状；官方接口不返回关联证券列表，codes 留空。
func mapTHSChanges(items []hithink.Anomaly) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		timeStr, published := "", ""
		if it.LastAnomalyTime > 0 {
			ts := time.UnixMilli(it.LastAnomalyTime).In(timeutil.CN)
			timeStr = ts.Format("15:04")
			published = ts.Format(timeutil.DateTimeLayout)
		}
		out = append(out, map[string]any{
			"time": timeStr, "published_at": published,
			"title": it.TagName, "main_title": it.TagName,
			"type": it.TagCode, "codes": []any{},
			"news_title": strings.Join(it.KeyWordList, ","),
		})
	}
	return out
}

// mapTHSPopularity 映射为原人气榜形状。
func mapTHSPopularity(items []hithink.HotStock) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"rank": it.Rank, "rank_change": it.RankChange,
			"code": it.Ticker, "name": it.Name,
		})
	}
	return out
}

// Telegraph 处理 GET /api/live/telegraph?category=&before=&pages=。
func (h *Handler) Telegraph(c *echo.Context) error {
	category := c.QueryParam("category")
	if category == "" {
		category = "important"
	}
	switch category {
	case "all", "important", "company":
	default:
		return apperr.Validation("category: 必须是 all|important|company")
	}
	pages, err := intParam(c, "pages", 3, 1, 6)
	if err != nil {
		return err
	}
	res, err := h.svc.Telegraph(c.Request().Context(), category, c.QueryParam("before"), pages)
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// YesterdayZT 处理 GET /api/live/yesterday-zt?date=。
func (h *Handler) YesterdayZT(c *echo.Context) error {
	date := c.QueryParam("date")
	if date != "" && !isDate(date) {
		return apperr.Validation("date: 必须是 8 位日期 YYYYMMDD")
	}
	res, err := h.svc.YesterdayZT(c.Request().Context(), date)
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// Changes 处理 GET /api/live/changes?type=&filter_st=&limit=。
func (h *Handler) Changes(c *echo.Context) error {
	changeType := c.QueryParam("type")
	if changeType == "" {
		changeType = "8201"
	}
	filterST := true
	if raw := c.QueryParam("filter_st"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return apperr.Validation("filter_st: 必须是布尔值")
		}
		filterST = v
	}
	limit, err := intParam(c, "limit", 200, 1, 2000)
	if err != nil {
		return err
	}
	res, err := h.svc.Changes(c.Request().Context(), changeType, filterST, limit)
	if err != nil {
		return err
	}
	return httpx.Success(c, res)
}

// YesterdayZTStats 处理 GET /api/live/yesterday-zt/stats?days=。
func (h *Handler) YesterdayZTStats(c *echo.Context) error {
	days, err := intParam(c, "days", 60, 3, 500)
	if err != nil {
		return err
	}
	data, err := h.svc.YesterdayZTStats(c.Request().Context(), days)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// YesterdayZTDetail 处理 GET /api/live/yesterday-zt/detail?date=。
func (h *Handler) YesterdayZTDetail(c *echo.Context) error {
	date := c.QueryParam("date")
	if !isDate(date) {
		return apperr.Validation("date: 必须是 8 位日期 YYYYMMDD")
	}
	data, err := h.svc.YesterdayZTDetail(c.Request().Context(), date)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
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

func isDate(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
