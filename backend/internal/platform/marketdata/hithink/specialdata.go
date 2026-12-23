package hithink

import (
	"context"
	"net/url"
)

// Concept 是所属概念。
type Concept struct {
	Name string `json:"name"`
}

// DragonTigerStock 是龙虎榜股票维度条目。
type DragonTigerStock struct {
	THSCode     string    `json:"thscode"`
	Ticker      string    `json:"ticker"`
	Name        string    `json:"name"`
	ConceptList []Concept `json:"concept_list"`
	Change      float64   `json:"change"`
	NetValue    float64   `json:"net_value"`
	NetRate     float64   `json:"net_rate"`
	HotRank     int       `json:"hot_rank"`
}

// DragonTigerResult 是龙虎榜结果。
type DragonTigerResult struct {
	Timestamp     int64              `json:"timestamp"`
	BoardType     string             `json:"board_type"`
	TradeDate     string             `json:"trade_date"`
	Count         int                `json:"count"`
	StockCount    int                `json:"stock_count"`
	StockItems    []DragonTigerStock `json:"stock_items"`
	HotMoneyItems []map[string]any   `json:"hot_money_items"`
}

// DragonTigerList 查询龙虎榜。boardType: all / org / hot_money；date 为空取最近交易日。
func (c *Client) DragonTigerList(ctx context.Context, boardType, date string) (*DragonTigerResult, error) {
	params := url.Values{}
	if boardType != "" {
		params.Set("board_type", boardType)
	}
	if date != "" {
		params.Set("date", date)
	}
	var data DragonTigerResult
	if err := c.get(ctx, "/api/a-share/special-data/dragon-tiger-list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// PageBoard 是页面板数档位。
type PageBoard struct {
	BoardLevel    string   `json:"board_level"`
	StockCount    int      `json:"stock_count"`
	PromotionRate *float64 `json:"promotion_rate"`
}

// ExactBoard 是精确连板档位。
type ExactBoard struct {
	BoardNum   int `json:"board_num"`
	StockCount int `json:"stock_count"`
}

// LimitUpStatisticsResult 是涨停/连板统计结果。
type LimitUpStatisticsResult struct {
	Timestamp                int64        `json:"timestamp"`
	TradeDate                string       `json:"trade_date"`
	SealRate                 *float64     `json:"seal_rate"`
	OpenStockCount           int          `json:"open_stock_count"`
	LimitUpStockCount        int          `json:"limit_up_stock_count"`
	TouchedLimitUpStockCount int          `json:"touched_limit_up_stock_count"`
	PageBoards               []PageBoard  `json:"page_boards"`
	ExactBoards              []ExactBoard `json:"exact_boards"`
}

// LimitUpStatistics 查询涨停/连板统计。date 为空使用当天或最近交易日。
func (c *Client) LimitUpStatistics(ctx context.Context, date string) (*LimitUpStatisticsResult, error) {
	params := url.Values{}
	if date != "" {
		params.Set("date", date)
	}
	var data LimitUpStatisticsResult
	if err := c.get(ctx, "/api/a-share/special-data/limit-up-statistics", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
