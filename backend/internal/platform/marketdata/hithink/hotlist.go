package hithink

import (
	"context"
	"net/url"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// HotStock 是热股榜单条目。
type HotStock struct {
	THSCode    string `json:"thscode"`
	Ticker     string `json:"ticker"`
	Name       string `json:"name"`
	Rank       int    `json:"rank"`
	Heat       string `json:"heat"`
	RankChange int    `json:"rank_change"`
	RankTrend  string `json:"rank_trend"`
}

// HotStockList 返回 A 股热股榜单。
// period: day（24 小时级，默认）/ hour（小时级）；limit 1~100，默认 30。
func (c *Client) HotStockList(ctx context.Context, period string, limit int) ([]HotStock, int64, error) {
	switch period {
	case "day", "hour":
	default:
		period = "day"
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	params := url.Values{"period": {period}, "limit": {intStr(limit)}}
	var data struct {
		Timestamp int64      `json:"timestamp"`
		Item      []HotStock `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/special-data/hot-stock-list", params, &data); err != nil {
		return nil, 0, err
	}
	return filterHotStocks(data.Item), data.Timestamp, nil
}

func filterHotStocks(items []HotStock) []HotStock {
	out := make([]HotStock, 0, len(items))
	for _, it := range items {
		if stockcode.IsExcludedCode(it.Ticker) || stockcode.IsExcludedCode(it.THSCode) {
			continue
		}
		out = append(out, it)
	}
	return out
}

func filterHotStockHistory(items []HotStockHistoryItem) []HotStockHistoryItem {
	out := make([]HotStockHistoryItem, 0, len(items))
	for _, it := range items {
		if stockcode.IsExcludedCode(it.Ticker) || stockcode.IsExcludedCode(it.THSCode) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// HotStockHistoryItem 是历史热股榜条目。
type HotStockHistoryItem struct {
	THSCode string `json:"thscode"`
	Ticker  string `json:"ticker"`
	Name    string `json:"name"`
	Rank    int    `json:"rank"`
}

// HotStockHistory 按自然日返回历史热股榜（最多 30 条）。date 格式 yyyy-MM-dd。
func (c *Client) HotStockHistory(ctx context.Context, date string) ([]HotStockHistoryItem, string, int64, error) {
	params := url.Values{"date": {date}}
	var data struct {
		Date   string                `json:"date"`
		DateMS int64                 `json:"date_ms"`
		Item   []HotStockHistoryItem `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/special-data/hot-stock-list-history", params, &data); err != nil {
		return nil, "", 0, err
	}
	return filterHotStockHistory(data.Item), data.Date, data.DateMS, nil
}

// HotStockRankPoint 是热榜排名走势点。
type HotStockRankPoint struct {
	THSCode string `json:"thscode"`
	Ticker  string `json:"ticker"`
	Date    string `json:"date"`
	DateMS  int64  `json:"date_ms"`
	Rank    int    `json:"rank"`
}

// HotStockRankTrend 查询单只 A 股在 [start, end] 内的热榜排名走势。
func (c *Client) HotStockRankTrend(ctx context.Context, thscode, start, end string) ([]HotStockRankPoint, int64, error) {
	if stockcode.IsExcludedCode(thscode) {
		return []HotStockRankPoint{}, 0, nil
	}
	params := url.Values{"thscode": {thscode}, "start_date": {start}, "end_date": {end}}
	var data struct {
		Timestamp int64               `json:"timestamp"`
		Item      []HotStockRankPoint `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/special-data/hot-stock-rank-trend", params, &data); err != nil {
		return nil, 0, err
	}
	out := make([]HotStockRankPoint, 0, len(data.Item))
	for _, it := range data.Item {
		if stockcode.IsExcludedCode(it.Ticker) || stockcode.IsExcludedCode(it.THSCode) {
			continue
		}
		out = append(out, it)
	}
	return out, data.Timestamp, nil
}

// SkyrocketList 返回 A 股热度排名飙升榜。
// period: day（日榜，默认）/ hour（小时榜）；limit 1~100，默认 30。
func (c *Client) SkyrocketList(ctx context.Context, period string, limit int) ([]HotStock, int64, error) {
	if period != "hour" {
		period = "day"
	}
	if limit <= 0 {
		limit = 30
	} else if limit > 100 {
		limit = 100
	}
	params := url.Values{"period": {period}, "limit": {intStr(limit)}}
	var data struct {
		Timestamp int64      `json:"timestamp"`
		Item      []HotStock `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/special-data/skyrocket-list", params, &data); err != nil {
		return nil, 0, err
	}
	return filterHotStocks(data.Item), data.Timestamp, nil
}
