package hithink

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// IndexItem 是同花顺指数目录条目。
type IndexItem struct {
	THSCode string `json:"thscode"`
	Name    string `json:"name"`
}

// Constituent 是指数成分股。
type Constituent struct {
	THSCode string `json:"thscode"`
	Ticker  string `json:"ticker"`
	Name    string `json:"name"`
}

// IndexCatalog 返回同花顺指数清单。
// tag: cn_concept（默认）/ region / tszs / industry。
func (c *Client) IndexCatalog(ctx context.Context, tag string) ([]IndexItem, int64, error) {
	params := url.Values{}
	if tag != "" {
		params.Set("tag", tag)
	}
	var data struct {
		Timestamp int64       `json:"timestamp"`
		Item      []IndexItem `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share-index/catalog/ths-index-list", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// IndexConstituents 返回单个指数的当前成分股。
func (c *Client) IndexConstituents(ctx context.Context, thscode string) ([]Constituent, int64, error) {
	params := url.Values{"thscode": {thscode}}
	var data struct {
		Timestamp int64         `json:"timestamp"`
		Item      []Constituent `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share-index/constituents/ths-stock-list", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// IndexPriceSnapshots 批量获取指数最新行情（thscodes 必填，字段与 A 股快照一致）。
func (c *Client) IndexPriceSnapshots(ctx context.Context, thscodes []string) ([]PriceSnapshot, int, *int64, error) {
	if len(thscodes) == 0 {
		return nil, 0, nil, fmt.Errorf("hithink: thscodes 必填")
	}
	params := url.Values{"thscodes": {joinCodes(thscodes)}}
	var data struct {
		Timestamp *int64          `json:"timestamp"`
		Total     int             `json:"total"`
		Item      []PriceSnapshot `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share-index/prices/snapshot", params, &data); err != nil {
		return nil, 0, nil, err
	}
	return data.Item, data.Total, data.Timestamp, nil
}

// IndexBar 是指数历史 K 线条目。
type IndexBar struct {
	DateMS     int64   `json:"date_ms"`
	OpenPrice  float64 `json:"open_price"`
	HighPrice  float64 `json:"high_price"`
	LowPrice   float64 `json:"low_price"`
	ClosePrice float64 `json:"close_price"`
	Volume     float64 `json:"volume"`
	Turnover   float64 `json:"turnover"`
}

// IndexHistorical 获取单个指数近 5 年内的历史 K 线（日线）。
// start/end 为毫秒 Unix 时间戳。
func (c *Client) IndexHistorical(ctx context.Context, thscode string, start, end int64) ([]IndexBar, int64, error) {
	params := url.Values{
		"thscode": {thscode}, "interval": {"1d"},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
	}
	var data struct {
		Timestamp int64      `json:"timestamp"`
		Adjust    any        `json:"adjust"`
		Item      []IndexBar `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share-index/prices/historical", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// IndexHistoricalBatch 批量查询指数历史日线（最多 10 个代码，仅日线）。
// 响应按代码分组，字段按上游原样透传。
func (c *Client) IndexHistoricalBatch(ctx context.Context, thscodes []string, start, end int64) ([]map[string]any, int64, error) {
	if len(thscodes) == 0 || len(thscodes) > 10 || start <= 0 || end <= 0 {
		return nil, 0, fmt.Errorf("hithink: thscodes(1~10)/start/end 必填")
	}
	params := url.Values{
		"thscodes": {joinCodes(thscodes)}, "interval": {"1d"},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share-index/prices/historical-batch", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// IndexCapitalFlow 是指数资金流分时结果（series 结构按上游透传）。
type IndexCapitalFlow struct {
	THSCode  string         `json:"thscode"`
	Interval string         `json:"interval"`
	Series   map[string]any `json:"series"`
}

// IndexCapitalFlowIntraday 查询单个指数的分时/分钟资金金额。
// interval: trend / 1m / 2m / 3m / 5m / 10m / 15m / 30m / 45m / 60m。
// start/end 为毫秒时间戳，须在同一北京时间自然日。
func (c *Client) IndexCapitalFlowIntraday(ctx context.Context, thscode, interval string, start, end int64) (*IndexCapitalFlow, int64, error) {
	if thscode == "" || interval == "" || start <= 0 || end <= 0 {
		return nil, 0, fmt.Errorf("hithink: thscode/interval/start/end 必填")
	}
	params := url.Values{
		"thscode": {thscode}, "interval": {interval},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
	}
	var data struct {
		THSCode   string         `json:"thscode"`
		Interval  string         `json:"interval"`
		Series    map[string]any `json:"series"`
		Timestamp int64          `json:"timestamp"`
	}
	if err := c.get(ctx, "/api/a-share-index/capital-flow/intraday", params, &data); err != nil {
		return nil, 0, err
	}
	return &IndexCapitalFlow{THSCode: data.THSCode, Interval: data.Interval, Series: data.Series}, data.Timestamp, nil
}

// NewConcept 是新增概念条目；未登记的标准指数代码为 nil。
type NewConcept struct {
	RecordID    int64   `json:"record_id"`
	ConceptCode string  `json:"concept_code"`
	THSCode     *string `json:"thscode"`
	Name        string  `json:"name"`
	CreatedAt   int64   `json:"created_at"`
}

// NewConceptsResult 是新增概念分页结果。
type NewConceptsResult struct {
	Items      []NewConcept `json:"item"`
	Pagination Pagination   `json:"pagination"`
}

// NewConcepts 分页查询新增概念及创建时间（每页 1~15 条，默认 15）。
func (c *Client) NewConcepts(ctx context.Context, page, size int) (*NewConceptsResult, error) {
	if page < 1 {
		page = 1
	}
	if size <= 0 {
		size = 15
	} else if size > 15 {
		size = 15
	}
	params := url.Values{"page": {strconv.Itoa(page)}, "size": {strconv.Itoa(size)}}
	var data NewConceptsResult
	if err := c.get(ctx, "/api/a-share-index/baseinfo/new-concepts", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
