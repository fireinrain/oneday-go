package hithink

import (
	"context"
	"net/url"
)

// Ticker 是标的目录条目（文档确认的公共字段）。
type Ticker struct {
	THSCode  string `json:"thscode"`
	Ticker   string `json:"ticker"`
	Name     string `json:"name"`
	Exchange string `json:"exchange"`
}

// TickersSearch 标的检索：按 thscode / ticker / 中英文名称跨市场消歧。
// exchange 与 assetType 为空表示不过滤；limit 最大 50（0 表示默认 10）。
func (c *Client) TickersSearch(ctx context.Context, q, exchange, assetType string, limit int) ([]Ticker, int64, error) {
	params := url.Values{"q": {q}}
	if exchange != "" {
		params.Set("exchange", exchange)
	}
	if assetType != "" {
		params.Set("asset_type", assetType)
	}
	if limit > 0 {
		if limit > 50 {
			limit = 50
		}
		params.Set("limit", intStr(limit))
	}
	var data struct {
		Timestamp int64    `json:"timestamp"`
		Item      []Ticker `json:"item"`
	}
	if err := c.get(ctx, "/api/meta/tickers/search", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// TickersList 批量获取代码表（offset/limit 分页，limit 最大 10000）。
// 调用方循环递增 offset，直到返回条数小于 limit。
func (c *Client) TickersList(ctx context.Context, assetType string, limit, offset int) ([]Ticker, int64, error) {
	if limit <= 0 || limit > 10000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	params := url.Values{"limit": {intStr(limit)}, "offset": {intStr(offset)}}
	if assetType != "" {
		params.Set("asset_type", assetType)
	}
	var data struct {
		Timestamp int64    `json:"timestamp"`
		Item      []Ticker `json:"item"`
	}
	if err := c.get(ctx, "/api/meta/tickers/list", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}
