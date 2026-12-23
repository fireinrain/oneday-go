package hithink

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// FutureContract 是期货合约基础信息。
type FutureContract struct {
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

// FutureContracts 分页获取期货合约基础信息（limit 1~1000）。
func (c *Client) FutureContracts(ctx context.Context, limit, offset int) ([]FutureContract, int, int64, error) {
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
		Item      []FutureContract `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/contracts/list", params, &data); err != nil {
		return nil, 0, 0, err
	}
	return data.Item, data.Total, data.Timestamp, nil
}

// FutureBar 是期货 K 线条目。
type FutureBar struct {
	Timestamp  int64   `json:"timestamp"`
	OpenPrice  float64 `json:"open_price"`
	HighPrice  float64 `json:"high_price"`
	LowPrice   float64 `json:"low_price"`
	ClosePrice float64 `json:"close_price"`
	Volume     float64 `json:"volume"`
	Turnover   float64 `json:"turnover"`
}

// FutureDailyKline 获取期货合约日 K 线。
// start/end 为毫秒时间戳，需成对提供；都省略时返回最近 100 根。
func (c *Client) FutureDailyKline(ctx context.Context, thscode string, start, end int64) ([]FutureBar, string, int64, error) {
	params := url.Values{"thscode": {thscode}}
	if start > 0 && end > 0 {
		params.Set("start", strconv.FormatInt(start, 10))
		params.Set("end", strconv.FormatInt(end, 10))
	}
	var data struct {
		Timestamp int64       `json:"timestamp"`
		THSCode   string      `json:"thscode"`
		Interval  string      `json:"interval"`
		Item      []FutureBar `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/prices/daily", params, &data); err != nil {
		return nil, "", 0, err
	}
	return data.Item, data.Interval, data.Timestamp, nil
}

// FutureCompany 是期货公司条目。
type FutureCompany struct {
	CompanyID   string `json:"company_id"`
	CompanyName string `json:"company_name"`
}

// FutureCompanies 返回期货公司列表（无业务参数）。
func (c *Client) FutureCompanies(ctx context.Context) ([]FutureCompany, int64, error) {
	var data struct {
		Timestamp int64           `json:"timestamp"`
		Item      []FutureCompany `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/positions/company-list", nil, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FutureTick 是期货分时点。
type FutureTick struct {
	Timestamp int64   `json:"timestamp"`
	Price     float64 `json:"price"`
	Volume    float64 `json:"volume"`
	Turnover  float64 `json:"turnover"`
}

// FutureIntraday 获取期货分时。
// session: pre_market / intraday / post_market（空表示盘中）。
func (c *Client) FutureIntraday(ctx context.Context, thscode, session string) ([]FutureTick, string, string, int64, error) {
	params := url.Values{"thscode": {thscode}}
	if session != "" {
		params.Set("session", session)
	}
	var data struct {
		Timestamp int64        `json:"timestamp"`
		THSCode   string       `json:"thscode"`
		Date      string       `json:"date"`
		Session   string       `json:"session"`
		Item      []FutureTick `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/prices/intraday", params, &data); err != nil {
		return nil, "", "", 0, err
	}
	return data.Item, data.Date, data.Session, data.Timestamp, nil
}

// BasisMainContinuousLatest 返回期货主连最新基差。
// 返回字段较多，按上游原样透传（thscode/close_basis/settle_basis 等）。
func (c *Client) BasisMainContinuousLatest(ctx context.Context) ([]map[string]any, int64, error) {
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/basis/main-continuous-latest", nil, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FuturesVarietyPosition 是期货品种日持仓条目。
type FuturesVarietyPosition struct {
	Date                string   `json:"date"`
	VarietyCode         string   `json:"variety_code"`
	VarietyName         string   `json:"variety_name"`
	Volume              float64  `json:"volume"`
	VolumeChange        float64  `json:"volume_change"`
	LongPosition        float64  `json:"long_position"`
	LongPositionChange  float64  `json:"long_position_change"`
	ShortPosition       float64  `json:"short_position"`
	ShortPositionChange float64  `json:"short_position_change"`
	NetPosition         float64  `json:"net_position"`
	NetPositionChange   float64  `json:"net_position_change"`
	TwentyDayAvgPrice   float64  `json:"twenty_day_avg_price"`
	ChangeRisk          *float64 `json:"change_risk"`
	MainClosePrice      float64  `json:"main_close_price"`
	IndexClosePrice     float64  `json:"index_close_price"`
	MainSettlePrice     float64  `json:"main_settle_price"`
	MainChangeRatio     float64  `json:"main_change_ratio"`
	MaxFunds            *float64 `json:"max_funds"`
}

// FuturesVarietyDailyPositions 返回某交易日的期货品种持仓（date 格式 yyyy-MM-dd）。
func (c *Client) FuturesVarietyDailyPositions(ctx context.Context, date string) ([]FuturesVarietyPosition, int64, error) {
	if date == "" {
		return nil, 0, fmt.Errorf("hithink: date 必填")
	}
	params := url.Values{"date": {date}}
	var data struct {
		Timestamp int64                    `json:"timestamp"`
		Item      []FuturesVarietyPosition `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/positions/variety-daily", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// WarehouseReceipt 是仓单条目（数值可空）。
type WarehouseReceipt struct {
	Date           string   `json:"date"`
	Amount         *float64 `json:"amount"`
	AmountChange   *float64 `json:"amount_change"`
	EquivalentLots *float64 `json:"equivalent_lots"`
}

// WarehouseReceiptsHistorical 查询期货合约历史仓单（日期 yyyy-MM-dd）。
func (c *Client) WarehouseReceiptsHistorical(ctx context.Context, thscode, startDate, endDate string) ([]WarehouseReceipt, int64, error) {
	if thscode == "" || startDate == "" || endDate == "" {
		return nil, 0, fmt.Errorf("hithink: thscode/start_date/end_date 必填")
	}
	params := url.Values{"thscode": {thscode}, "start_date": {startDate}, "end_date": {endDate}}
	var data struct {
		Timestamp int64              `json:"timestamp"`
		Item      []WarehouseReceipt `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/warehouse-receipts/historical", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FutureMainContinuous 是期货主连合约条目。
type FutureMainContinuous struct {
	THSCode          string `json:"thscode"`
	Ticker           string `json:"ticker"`
	Name             string `json:"name"`
	VarietyCode      string `json:"variety_code"`
	VarietyName      string `json:"variety_name"`
	ExchangeCode     string `json:"exchange_code"`
	MinuteVisitCount int    `json:"minute_visit_count"`
	KlineVisitCount  int    `json:"kline_visit_count"`
	StatisticsDate   string `json:"statistics_date"`
}

// FutureMainContinuousList 返回期货主连合约列表（无业务参数）。
func (c *Client) FutureMainContinuousList(ctx context.Context) ([]FutureMainContinuous, int64, error) {
	var data struct {
		Timestamp int64                  `json:"timestamp"`
		Item      []FutureMainContinuous `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/contracts/main-continuous-list", nil, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FutureMainList 返回期货主力合约列表（字段按上游原样透传）。
func (c *Client) FutureMainList(ctx context.Context) ([]map[string]any, int64, error) {
	return c.futuresContractList(ctx, "/api/futures/contracts/main-list")
}

// FutureSecondaryMainList 返回期货次主力合约列表（字段同主力合约）。
func (c *Client) FutureSecondaryMainList(ctx context.Context) ([]map[string]any, int64, error) {
	return c.futuresContractList(ctx, "/api/futures/contracts/secondary-main-list")
}

func (c *Client) futuresContractList(ctx context.Context, path string) ([]map[string]any, int64, error) {
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, path, nil, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FutureContractDetail 是期货合约详情（上游可空字段缺失时为空串）。
type FutureContractDetail struct {
	THSCode          string `json:"thscode"`
	Ticker           string `json:"ticker"`
	Name             string `json:"name"`
	VarietyCode      string `json:"variety_code"`
	VarietyName      string `json:"variety_name"`
	ExchangeCode     string `json:"exchange_code"`
	ListDate         string `json:"list_date"`
	EndDate          string `json:"end_date"`
	LastTradeDate    string `json:"last_trade_date"`
	LastDeliveryDate string `json:"last_delivery_date"`
}

// FutureContractDetail 查询单个期货合约详情。
func (c *Client) FutureContractDetail(ctx context.Context, thscode string) (*FutureContractDetail, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data struct {
		FutureContractDetail
		Timestamp int64 `json:"timestamp"`
	}
	if err := c.get(ctx, "/api/futures/contracts/detail", params, &data); err != nil {
		return nil, 0, err
	}
	detail := data.FutureContractDetail
	return &detail, data.Timestamp, nil
}

// FutureCommodityIndex 是期货商品指数条目。
type FutureCommodityIndex struct {
	THSCode  string  `json:"thscode"`
	Ticker   string  `json:"ticker"`
	Name     string  `json:"name"`
	ListDate string  `json:"list_date"`
	EndDate  *string `json:"end_date"`
}

// FutureCommodityIndexList 返回期货商品指数列表（无业务参数）。
func (c *Client) FutureCommodityIndexList(ctx context.Context) ([]FutureCommodityIndex, int64, error) {
	var data struct {
		Timestamp int64                  `json:"timestamp"`
		Item      []FutureCommodityIndex `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/contracts/commodity-index-list", nil, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FuturesContractDailyPositionsResult 是期货公司合约日持仓。
// 明细字段较多，按上游原样透传。
type FuturesContractDailyPositionsResult struct {
	Date          *string          `json:"date"`
	PositionItems []map[string]any `json:"position_item"`
	AverageItems  []map[string]any `json:"average_item"`
}

// FuturesContractDailyPositions 查询期货公司合约日持仓。
func (c *Client) FuturesContractDailyPositions(ctx context.Context, thscode, variety, date string) (*FuturesContractDailyPositionsResult, int64, error) {
	if thscode == "" || variety == "" || date == "" {
		return nil, 0, fmt.Errorf("hithink: thscode/variety/date 必填")
	}
	params := url.Values{"thscode": {thscode}, "variety": {variety}, "date": {date}}
	var data struct {
		Timestamp     int64            `json:"timestamp"`
		Date          *string          `json:"date"`
		PositionItems []map[string]any `json:"position_item"`
		AverageItems  []map[string]any `json:"average_item"`
	}
	if err := c.get(ctx, "/api/futures/positions/contract-daily", params, &data); err != nil {
		return nil, 0, err
	}
	return &FuturesContractDailyPositionsResult{
		Date: data.Date, PositionItems: data.PositionItems, AverageItems: data.AverageItems,
	}, data.Timestamp, nil
}

// FuturesCompanyVarietyPosition 是期货公司品种日持仓条目。
type FuturesCompanyVarietyPosition struct {
	Date                string   `json:"date"`
	VarietyCode         string   `json:"variety_code"`
	CompanyName         string   `json:"company_name"`
	Volume              float64  `json:"volume"`
	VolumeChange        float64  `json:"volume_change"`
	LongPosition        float64  `json:"long_position"`
	LongPositionChange  float64  `json:"long_position_change"`
	ShortPosition       float64  `json:"short_position"`
	ShortPositionChange float64  `json:"short_position_change"`
	NetPosition         float64  `json:"net_position"`
	NetPositionChange   float64  `json:"net_position_change"`
	PriceSpreadContract *float64 `json:"price_spread_contract"`
	DayProfit           *float64 `json:"day_profit"`
	YearProfit          *float64 `json:"year_profit"`
	WeekWinRate         *float64 `json:"week_win_rate"`
}

// FuturesCompanyVarietyDailyPositions 查询期货公司品种日持仓（1~5 个品种）。
func (c *Client) FuturesCompanyVarietyDailyPositions(ctx context.Context, date string, varieties []string) ([]FuturesCompanyVarietyPosition, int64, error) {
	if date == "" || len(varieties) == 0 {
		return nil, 0, fmt.Errorf("hithink: date/varieties 必填")
	}
	params := url.Values{"date": {date}, "varieties": {strings.Join(varieties, ",")}}
	var data struct {
		Timestamp int64                           `json:"timestamp"`
		Item      []FuturesCompanyVarietyPosition `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/positions/company-variety-daily", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FuturesContractHistoricalPositionsResult 是期货公司合约历史持仓。
type FuturesContractHistoricalPositionsResult struct {
	StartDate     *string          `json:"start_date"`
	EndDate       *string          `json:"end_date"`
	PositionItems []map[string]any `json:"position_item"`
	AverageItems  []map[string]any `json:"average_item"`
}

// FuturesContractHistoricalPositions 查询期货公司合约历史持仓。
// startDate 须在调用日前一年内，结束日固定为调用日。
func (c *Client) FuturesContractHistoricalPositions(ctx context.Context, thscode, variety, company, startDate string) (*FuturesContractHistoricalPositionsResult, int64, error) {
	if thscode == "" || variety == "" || company == "" || startDate == "" {
		return nil, 0, fmt.Errorf("hithink: thscode/variety/company/start_date 必填")
	}
	params := url.Values{
		"thscode": {thscode}, "variety": {variety},
		"company": {company}, "start_date": {startDate},
	}
	var data struct {
		Timestamp     int64            `json:"timestamp"`
		StartDate     *string          `json:"start_date"`
		EndDate       *string          `json:"end_date"`
		PositionItems []map[string]any `json:"position_item"`
		AverageItems  []map[string]any `json:"average_item"`
	}
	if err := c.get(ctx, "/api/futures/positions/contract-historical", params, &data); err != nil {
		return nil, 0, err
	}
	return &FuturesContractHistoricalPositionsResult{
		StartDate: data.StartDate, EndDate: data.EndDate,
		PositionItems: data.PositionItems, AverageItems: data.AverageItems,
	}, data.Timestamp, nil
}

// BasisHistorical 返回期货历史基差（字段按上游原样透传）。
func (c *Client) BasisHistorical(ctx context.Context, thscode, spotIndicatorID string) ([]map[string]any, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	if spotIndicatorID != "" {
		params.Set("spot_indicator_id", spotIndicatorID)
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/basis/historical", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FuturesTradingSchedule 是期货合约在日期区间内的交易日程。
type FuturesTradingSchedule struct {
	Timestamp             int64            `json:"timestamp"`
	THSCode               string           `json:"thscode"`
	TradeDates            []string         `json:"trade_dates"`
	RegularSchedules      []map[string]any `json:"regular_schedules"`
	SpecialSchedules      []map[string]any `json:"special_schedules"`
	Timezone              string           `json:"timezone"`
	DaylightSavingPeriods []map[string]any `json:"daylight_saving_periods"`
}

// FuturesTradingSchedule 查询期货合约在 [startDate, endDate] 的交易日程（yyyy-MM-dd）。
func (c *Client) FuturesTradingSchedule(ctx context.Context, thscode, startDate, endDate string) (*FuturesTradingSchedule, error) {
	if thscode == "" || startDate == "" || endDate == "" || endDate < startDate {
		return nil, fmt.Errorf("hithink: 参数不合法（thscode/start_date/end_date）")
	}
	params := url.Values{"thscode": {thscode}, "start_date": {startDate}, "end_date": {endDate}}
	var data FuturesTradingSchedule
	if err := c.get(ctx, "/api/futures/calendar/trading-schedule", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// FuturesVarietiesList 查询期货品种列表（条目字段按上游透传）。
func (c *Client) FuturesVarietiesList(ctx context.Context) ([]map[string]any, int64, error) {
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/varieties/list", nil, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FuturesSessionTimeline 查询期货合约最近交易日的交易时间轴。
func (c *Client) FuturesSessionTimeline(ctx context.Context, thscode string) (*FuturesSessionTimelineResult, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data FuturesSessionTimelineResult
	if err := c.get(ctx, "/api/futures/calendar/session-timeline", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// FuturesVarietyPlate 是品种板块条目；variety_code 可空。
type FuturesVarietyPlate struct {
	VarietyCode *string `json:"variety_code"`
	Name        string  `json:"name"`
	PlateLevel  int     `json:"plate_level"`
	PlateName   string  `json:"plate_name"`
}

// FuturesVarietyPlatesList 查询期货品种板块列表（无业务参数）。
func (c *Client) FuturesVarietyPlatesList(ctx context.Context) ([]FuturesVarietyPlate, int64, error) {
	var data struct {
		Timestamp int64                 `json:"timestamp"`
		Item      []FuturesVarietyPlate `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/variety-plates/list", nil, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FuturesIndicatorObservation 是指标观察值；日期与数值均可空。
type FuturesIndicatorObservation struct {
	Date  *string  `json:"date"`
	Value *float64 `json:"value"`
}

// FuturesIndicatorSeries 是单个指标的历史序列。
type FuturesIndicatorSeries struct {
	IndicatorID  *string                       `json:"indicator_id"`
	Observations []FuturesIndicatorObservation `json:"observations"`
}

// FuturesFundamentalsIndicatorsHistorical 查询期货基本面指标历史（1~5 个指标，区间最长 5 年）。
func (c *Client) FuturesFundamentalsIndicatorsHistorical(ctx context.Context, indicatorIDs []string, startDate, endDate string) ([]FuturesIndicatorSeries, int64, error) {
	if len(indicatorIDs) == 0 || len(indicatorIDs) > 5 || startDate == "" || endDate == "" || endDate < startDate {
		return nil, 0, fmt.Errorf("hithink: 参数不合法（indicator_ids/start_date/end_date）")
	}
	params := url.Values{
		"indicator_ids": {joinCodes(indicatorIDs)},
		"start_date":    {startDate}, "end_date": {endDate},
	}
	var data struct {
		Timestamp int64                    `json:"timestamp"`
		Item      []FuturesIndicatorSeries `json:"item"`
	}
	if err := c.get(ctx, "/api/futures/fundamentals/indicators-historical", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}
