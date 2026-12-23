package hithink

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// OptionVariety 是期权品种。
type OptionVariety struct {
	VarietyCode      string   `json:"variety_code"`
	Name             string   `json:"name"`
	ExchangeCode     string   `json:"exchange_code"`
	ExchangeName     string   `json:"exchange_name"`
	HasNightSession  bool     `json:"has_night_session"`
	MarginRate       *float64 `json:"margin_rate"`
	TradeAmount      float64  `json:"trade_amount"`
	PriceCoefficient float64  `json:"price_coefficient"`
	PriceUnit        string   `json:"price_unit"`
	TradeUnit        string   `json:"trade_unit"`
}

// OptionVarieties 返回期权品种列表（无业务参数）。
func (c *Client) OptionVarieties(ctx context.Context) ([]OptionVariety, int64, error) {
	var data struct {
		Timestamp int64           `json:"timestamp"`
		Item      []OptionVariety `json:"item"`
	}
	if err := c.get(ctx, "/api/options/varieties/list", nil, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// OptionContract 是期权合约基础信息。
type OptionContract struct {
	THSCode          string `json:"thscode"`
	Ticker           string `json:"ticker"`
	Name             string `json:"name"`
	ExchangeCode     string `json:"exchange_code"`
	VarietyCode      string `json:"variety_code"`
	ListDate         string `json:"list_date"`
	EndDate          string `json:"end_date"`
	LastTradeDate    string `json:"last_trade_date"`
	LastDeliveryDate string `json:"last_delivery_date"`
}

// OptionContracts 分页获取期权合约基础信息（limit 1~1000）。
func (c *Client) OptionContracts(ctx context.Context, limit, offset int) ([]OptionContract, int, int64, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	params := url.Values{"limit": {intStr(limit)}, "offset": {intStr(offset)}}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Total     int              `json:"total"`
		Item      []OptionContract `json:"item"`
	}
	if err := c.get(ctx, "/api/options/contracts/list", params, &data); err != nil {
		return nil, 0, 0, err
	}
	return data.Item, data.Total, data.Timestamp, nil
}

// OptionBar 是期权 K 线条目。
type OptionBar struct {
	Timestamp    int64   `json:"timestamp"`
	OpenPrice    float64 `json:"open_price"`
	HighPrice    float64 `json:"high_price"`
	LowPrice     float64 `json:"low_price"`
	ClosePrice   float64 `json:"close_price"`
	Volume       float64 `json:"volume"`
	Turnover     float64 `json:"turnover"`
	OpenInterest float64 `json:"open_interest"`
}

// OptionDailyKline 获取期权合约日 K。
// start/end 为毫秒时间戳，需成对提供；都省略时返回最近 100 根。
func (c *Client) OptionDailyKline(ctx context.Context, thscode string, start, end int64) ([]OptionBar, string, int64, error) {
	params := url.Values{"thscode": {thscode}}
	if start > 0 && end > 0 {
		params.Set("start", strconv.FormatInt(start, 10))
		params.Set("end", strconv.FormatInt(end, 10))
	}
	var data struct {
		Timestamp int64       `json:"timestamp"`
		THSCode   string      `json:"thscode"`
		Interval  string      `json:"interval"`
		Item      []OptionBar `json:"item"`
	}
	if err := c.get(ctx, "/api/options/prices/daily", params, &data); err != nil {
		return nil, "", 0, err
	}
	return data.Item, data.Interval, data.Timestamp, nil
}

// OptionTick 是期权分时点。
type OptionTick struct {
	Timestamp int64   `json:"timestamp"`
	Price     float64 `json:"price"`
	Volume    float64 `json:"volume"`
	Turnover  float64 `json:"turnover"`
}

// OptionIntraday 获取期权分时。
// session: pre_market / intraday / post_market（空表示盘中）。
func (c *Client) OptionIntraday(ctx context.Context, thscode, session string) ([]OptionTick, string, string, int64, error) {
	params := url.Values{"thscode": {thscode}}
	if session != "" {
		params.Set("session", session)
	}
	var data struct {
		Timestamp int64        `json:"timestamp"`
		THSCode   string       `json:"thscode"`
		Date      string       `json:"date"`
		Session   string       `json:"session"`
		Item      []OptionTick `json:"item"`
	}
	if err := c.get(ctx, "/api/options/prices/intraday", params, &data); err != nil {
		return nil, "", "", 0, err
	}
	return data.Item, data.Date, data.Session, data.Timestamp, nil
}

// OptionContractDetail 是期权合约详情。
type OptionContractDetail struct {
	THSCode          string   `json:"thscode"`
	Ticker           string   `json:"ticker"`
	DisplayCode      string   `json:"display_code"`
	Name             string   `json:"name"`
	VarietyCode      string   `json:"variety_code"`
	Pinyin           *string  `json:"pinyin"`
	ListDate         string   `json:"list_date"`
	EndDate          string   `json:"end_date"`
	LastTradeDate    string   `json:"last_trade_date"`
	LastDeliveryDate string   `json:"last_delivery_date"`
	MarginRate       *float64 `json:"margin_rate"`
	UnderlyingCode   string   `json:"underlying_code"`
	StrikePrice      float64  `json:"strike_price"`
	ExerciseStyle    string   `json:"exercise_style"`
	OptionType       string   `json:"option_type"`
	TradeAmount      float64  `json:"trade_amount"`
}

// OptionContractDetail 查询单个期权合约详情。
func (c *Client) OptionContractDetail(ctx context.Context, thscode string) (*OptionContractDetail, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data struct {
		OptionContractDetail
		Timestamp int64 `json:"timestamp"`
	}
	if err := c.get(ctx, "/api/options/contracts/detail", params, &data); err != nil {
		return nil, 0, err
	}
	detail := data.OptionContractDetail
	return &detail, data.Timestamp, nil
}

// MarketSessionTimeline 是期货/期权合约最近交易日的交易时间轴。
type MarketSessionTimeline struct {
	Timestamp        int64            `json:"timestamp"`
	THSCode          string           `json:"thscode"`
	TradeDate        string           `json:"trade_date"`
	Timezone         string           `json:"timezone"`
	TradeStages      []map[string]any `json:"trade_stages"`
	ExchangeSessions []map[string]any `json:"exchange_sessions"`
}

// OptionsSessionTimeline 是期权交易时间轴（与 MarketSessionTimeline 同构）。
type OptionsSessionTimeline = MarketSessionTimeline

// FuturesSessionTimelineResult 是期货交易时间轴（与 MarketSessionTimeline 同构）。
type FuturesSessionTimelineResult = MarketSessionTimeline

// OptionsSessionTimeline 查询期权合约最近交易日的交易时间轴。
func (c *Client) OptionsSessionTimeline(ctx context.Context, thscode string) (*OptionsSessionTimeline, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data OptionsSessionTimeline
	if err := c.get(ctx, "/api/options/calendar/session-timeline", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
