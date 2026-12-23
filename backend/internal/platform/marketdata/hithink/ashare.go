package hithink

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// PriceSnapshot 是 A 股行情快照条目。
type PriceSnapshot struct {
	THSCode             string  `json:"thscode"`
	Ticker              string  `json:"ticker"`
	LastPrice           float64 `json:"last_price"`
	PriceChange         float64 `json:"price_change"`
	PriceChangeRatioPct float64 `json:"price_change_ratio_pct"`
	OpenPrice           float64 `json:"open_price"`
	HighPrice           float64 `json:"high_price"`
	LowPrice            float64 `json:"low_price"`
	PrevPrice           float64 `json:"prev_price"`
	Volume              float64 `json:"volume"`   // 股
	Turnover            float64 `json:"turnover"` // 原始货币
}

// PriceSnapshots 获取 A 股行情快照。
// thscodes 非空时按入参批量取数（忽略分页）；为空时按 limit/offset 遍历全市场。
func (c *Client) PriceSnapshots(ctx context.Context, thscodes []string, limit, offset int) ([]PriceSnapshot, int, *int64, error) {
	params := url.Values{}
	if len(thscodes) > 0 {
		params.Set("thscodes", joinCodes(thscodes))
	} else {
		if limit > 0 {
			params.Set("limit", intStr(limit))
		}
		if offset > 0 {
			params.Set("offset", intStr(offset))
		}
	}
	var data struct {
		Timestamp *int64          `json:"timestamp"`
		Total     int             `json:"total"`
		Item      []PriceSnapshot `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/prices/snapshot", params, &data); err != nil {
		return nil, 0, nil, err
	}
	return data.Item, data.Total, data.Timestamp, nil
}

// Valuation 是 A 股最新估值快照条目（缺失指标为 null）。
type Valuation struct {
	THSCode string   `json:"thscode"`
	Ticker  string   `json:"ticker"`
	Name    *string  `json:"name"`
	PETTM   *float64 `json:"pe_ttm"`
	PEMRQ   *float64 `json:"pe_mrq"`
	PBMRQ   *float64 `json:"pb_mrq"`
	PSTTM   *float64 `json:"ps_ttm"`
	PCFTTM  *float64 `json:"pcf_ttm"`
}

// ValuationSnapshots 批量查询 A 股最新估值快照。thscodes 必填（最多 100 个）。
func (c *Client) ValuationSnapshots(ctx context.Context, thscodes []string) ([]Valuation, int, *int64, error) {
	if len(thscodes) == 0 {
		return nil, 0, nil, fmt.Errorf("hithink: thscodes 必填")
	}
	params := url.Values{"thscodes": {joinCodes(thscodes)}}
	var data struct {
		Timestamp *int64      `json:"timestamp"`
		Total     int         `json:"total"`
		Item      []Valuation `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/valuations/snapshot", params, &data); err != nil {
		return nil, 0, nil, err
	}
	return data.Item, data.Total, data.Timestamp, nil
}

func joinCodes(codes []string) string {
	out := ""
	for i, c := range codes {
		if i > 0 {
			out += ","
		}
		out += c
	}
	return out
}

// CapitalFlowAmount 是某类单子的流入/流出/净额（元，可空）。
type CapitalFlowAmount struct {
	InflowAmount  *float64 `json:"inflow_amount"`
	OutflowAmount *float64 `json:"outflow_amount"`
	NetAmount     *float64 `json:"net_amount"`
}

// CapitalFlowSnapshotResult 是资金流向实时快照。
type CapitalFlowSnapshotResult struct {
	Timestamp  int64             `json:"timestamp"`
	SuperLarge CapitalFlowAmount `json:"super_large"`
	Large      CapitalFlowAmount `json:"large"`
	Medium     CapitalFlowAmount `json:"medium"`
	Small      CapitalFlowAmount `json:"small"`
}

// CapitalFlowSnapshot 查询单只 A 股的资金流向快照。
// 注意：该页接口官方标注「仅供同花顺 AI 客户端使用」，外部接入可能不可用。
func (c *Client) CapitalFlowSnapshot(ctx context.Context, thscode string) (*CapitalFlowSnapshotResult, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data CapitalFlowSnapshotResult
	if err := c.get(ctx, "/api/a-share/capital-flow/snapshot", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// IPOItem 是股票发行记录。
type IPOItem struct {
	THSCode          string   `json:"thscode"`
	Ticker           string   `json:"ticker"`
	Name             string   `json:"name"`
	SubscriptionCode string   `json:"subscription_code"`
	SubscriptionDate string   `json:"subscription_date"`
	ListingDate      *string  `json:"listing_date"`
	IssuePrice       *float64 `json:"issue_price"`
}

// IPOListResult 是发行记录列表（含请求参数回显）。
type IPOListResult struct {
	Market string    `json:"market"`
	Status string    `json:"status"`
	Items  []IPOItem `json:"item"`
}

// IPOList 查询股票发行记录。
// market: sh_sz / bj；status: upcoming / subscribable / awaiting_listing。
func (c *Client) IPOList(ctx context.Context, market, status string) (*IPOListResult, error) {
	if market == "" || status == "" {
		return nil, fmt.Errorf("hithink: market/status 必填")
	}
	params := url.Values{"market": {market}, "status": {status}}
	var data IPOListResult
	if err := c.get(ctx, "/api/a-share/ipo/calendar-list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// ChipShapeDates 返回筹码形态选股可用日期与最新日期（端内专用）。
func (c *Client) ChipShapeDates(ctx context.Context) ([]string, string, error) {
	var data struct {
		LatestDate string   `json:"latest_date"`
		Dates      []string `json:"dates"`
	}
	if err := c.get(ctx, "/api/a-share/special-data/chip-shape-dates", nil, &data); err != nil {
		return nil, "", err
	}
	return data.Dates, data.LatestDate, nil
}

// ChipShapeResult 是筹码形态筛选结果（条目字段透传）。
type ChipShapeResult struct {
	Date  string           `json:"date"`
	Shape string           `json:"shape"`
	Items []map[string]any `json:"item"`
}

// ChipShapeStocks 按筹码形态筛选股票（端内专用）。
// shape: double_peak / high_position_dense / low_position_dense / low_position_locked。
func (c *Client) ChipShapeStocks(ctx context.Context, shape, date string, page, size int) (*ChipShapeResult, error) {
	if shape == "" {
		return nil, fmt.Errorf("hithink: shape 必填")
	}
	params := url.Values{"shape": {shape}}
	if date != "" {
		params.Set("date", date)
	}
	if page > 0 {
		params.Set("page", strconv.Itoa(page))
	}
	if size > 0 {
		if size > 20 {
			size = 20
		}
		params.Set("size", strconv.Itoa(size))
	}
	var data ChipShapeResult
	if err := c.get(ctx, "/api/a-share/special-data/chip-shape-stocks", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// HighFrequencyHistorical 查询单只 A 股/指数的高频动向。
// interval: 1d（默认）或 1m；start/end 为毫秒时间戳且必填。
// 条目字段按上游透传。
func (c *Client) HighFrequencyHistorical(ctx context.Context, thscode, interval string, start, end int64) ([]map[string]any, int64, error) {
	if thscode == "" || start <= 0 || end <= 0 {
		return nil, 0, fmt.Errorf("hithink: thscode/start/end 必填")
	}
	if interval != "1m" {
		interval = "1d"
	}
	params := url.Values{
		"thscode": {thscode}, "interval": {interval},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/high-frequency/historical", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// AdjustmentFactor 是复权因子事件（未知字段忽略）。
type AdjustmentFactor struct {
	Ticker           string  `json:"ticker"`
	ExDateMS         int64   `json:"ex_date_ms"`
	DividendPerShare float64 `json:"dividend_per_share"`
	PerShareBonus    float64 `json:"per_share_bonus"`
}

// AdjustmentFactorsResult 是单只标的的复权因子事件流。
type AdjustmentFactorsResult struct {
	THSCode string             `json:"thscode"`
	Ticker  string             `json:"ticker"`
	Items   []AdjustmentFactor `json:"item"`
}

// AdjustmentFactors 获取单只标的的 A 股复权因子事件流（不接受逗号分隔多代码）。
func (c *Client) AdjustmentFactors(ctx context.Context, thscode, from, to string) (*AdjustmentFactorsResult, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	if from != "" {
		params.Set("from", from)
	}
	if to != "" {
		params.Set("to", to)
	}
	var data AdjustmentFactorsResult
	if err := c.get(ctx, "/api/a-share/corporate-actions/adjustment-factors", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// AbnormalMonitor 是异动监控记录（代码/名称可能为 null 或空串）。
type AbnormalMonitor struct {
	THSCode      *string `json:"thscode"`
	Name         *string `json:"name"`
	StartDateMS  int64   `json:"start_date_ms"`
	EndDateMS    *int64  `json:"end_date_ms"`
	MonitorType  int     `json:"monitor_type"`
	MonitorLabel string  `json:"monitor_label"`
}

// AbnormalMonitorPage 是异动监控列表。
type AbnormalMonitorPage struct {
	Items      []AbnormalMonitor `json:"item"`
	Pagination Pagination        `json:"pagination"`
}

// AbnormalMonitorList 查询当前或历史异动监控记录。
// state: current（默认）/ history；size 1~30。
func (c *Client) AbnormalMonitorList(ctx context.Context, state string, page, size int) (*AbnormalMonitorPage, error) {
	if state != "history" {
		state = "current"
	}
	params := url.Values{"state": {state}}
	if page > 0 {
		params.Set("page", strconv.Itoa(page))
	}
	if size > 0 {
		if size > 30 {
			size = 30
		}
		params.Set("size", strconv.Itoa(size))
	}
	var data AbnormalMonitorPage
	if err := c.get(ctx, "/api/a-share/special-data/abnormal-monitor-list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// TurnoverPrediction 是市场成交额预测快照（单位：元，可空）。
type TurnoverPrediction struct {
	SourceUpdatedAt       *int64   `json:"source_updated_at"`
	PredictTurnover       *float64 `json:"predict_turnover"`
	PreviousTurnover      *float64 `json:"previous_turnover"`
	PredictTurnoverChange *float64 `json:"predict_turnover_change"`
}

// TurnoverPredictionSnapshot 查询当前市场成交额预测快照（端内专用）。
func (c *Client) TurnoverPredictionSnapshot(ctx context.Context) (*TurnoverPrediction, int64, error) {
	var data struct {
		TurnoverPrediction
		Timestamp int64 `json:"timestamp"`
	}
	if err := c.get(ctx, "/api/a-share/special-data/turnover-prediction-snapshot", nil, &data); err != nil {
		return nil, 0, err
	}
	pred := data.TurnoverPrediction
	return &pred, data.Timestamp, nil
}

// DragonTigerDepartmentQuery 是营业部历史查询参数（零值不传）。
type DragonTigerDepartmentQuery struct {
	DepartmentID    string
	Page            int
	Size            int
	MinNetBuyAmount int64
	SortField       string
	SortDir         string
}

// DragonTigerDepartmentPage 是营业部历史上榜记录（条目字段透传）。
type DragonTigerDepartmentPage struct {
	Items      []map[string]any `json:"item"`
	Pagination Pagination       `json:"pagination"`
}

// DragonTigerDepartmentHistory 分页查询营业部上榜股票。
func (c *Client) DragonTigerDepartmentHistory(ctx context.Context, q DragonTigerDepartmentQuery) (*DragonTigerDepartmentPage, error) {
	if q.DepartmentID == "" {
		return nil, fmt.Errorf("hithink: department_id 必填")
	}
	params := url.Values{"department_id": {q.DepartmentID}}
	if q.Page > 0 {
		params.Set("page", strconv.Itoa(q.Page))
	}
	if q.Size > 0 {
		size := q.Size
		if size > 30 {
			size = 30
		}
		params.Set("size", strconv.Itoa(size))
	}
	if q.MinNetBuyAmount > 0 {
		params.Set("min_net_buy_amount", strconv.FormatInt(q.MinNetBuyAmount, 10))
	}
	if q.SortField != "" {
		params.Set("sort_field", q.SortField)
	}
	if q.SortDir != "" {
		params.Set("sort_dir", q.SortDir)
	}
	var data DragonTigerDepartmentPage
	if err := c.get(ctx, "/api/a-share/special-data/dragon-tiger-department-history", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// DragonTigerStockInstitution 查询股票某日的机构龙虎榜数据。
// rangeDays: 0（一日与三日两类都返回）/ 1 / 3。
// 返回体含 thscode、trade_date 与 item（条目字段透传）。
func (c *Client) DragonTigerStockInstitution(ctx context.Context, thscode, date string, rangeDays int) (map[string]any, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	if date != "" {
		params.Set("date", date)
	}
	if rangeDays == 1 || rangeDays == 3 {
		params.Set("range_days", strconv.Itoa(rangeDays))
	}
	var data map[string]any
	if err := c.get(ctx, "/api/a-share/special-data/dragon-tiger-stock-institution", params, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// AuctionOpportunityDates 返回集合竞价可用交易日期（升序）与源更新时间（可空）。
func (c *Client) AuctionOpportunityDates(ctx context.Context) ([]string, int64, *int64, error) {
	var data struct {
		Timestamp       int64    `json:"timestamp"`
		SourceUpdatedAt *int64   `json:"source_updated_at"`
		Dates           []string `json:"dates"`
	}
	if err := c.get(ctx, "/api/a-share/special-data/auction-opportunity-dates", nil, &data); err != nil {
		return nil, 0, nil, err
	}
	return data.Dates, data.Timestamp, data.SourceUpdatedAt, nil
}

// CapitalFlowHistorical 查询单只 A 股的 1 分钟或日级资金流向历史（按 date_ms 升序）。
// interval: 1m / 1d；start/end 为毫秒时间戳。
func (c *Client) CapitalFlowHistorical(ctx context.Context, thscode, interval string, start, end int64) ([]map[string]any, int64, error) {
	if thscode == "" || (interval != "1m" && interval != "1d") || start < 0 || end < start {
		return nil, 0, fmt.Errorf("hithink: 参数不合法（thscode/interval/start/end）")
	}
	params := url.Values{
		"thscode": {thscode}, "interval": {interval},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/capital-flow/historical", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

var capitalFlowIntervals = map[string]bool{
	"1m": true, "2m": true, "3m": true, "5m": true, "10m": true,
	"15m": true, "30m": true, "45m": true, "60m": true,
}

// CapitalFlowIntraday 查询单只股票的分钟资金金额（端内专用）。
func (c *Client) CapitalFlowIntraday(ctx context.Context, thscode, interval string, start, end int64) ([]map[string]any, int64, error) {
	if thscode == "" || !capitalFlowIntervals[interval] || start < 0 || end < start {
		return nil, 0, fmt.Errorf("hithink: 参数不合法（thscode/interval/start/end）")
	}
	params := url.Values{
		"thscode": {thscode}, "interval": {interval},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/capital-flow/intraday", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// PriceBar 是 A 股历史 K 线条目。
type PriceBar struct {
	DateMS     int64   `json:"date_ms"`
	OpenPrice  float64 `json:"open_price"`
	HighPrice  float64 `json:"high_price"`
	LowPrice   float64 `json:"low_price"`
	ClosePrice float64 `json:"close_price"`
	Volume     float64 `json:"volume"`
	Turnover   float64 `json:"turnover"`
}

// PriceHistorical 查询单只标的 A 股历史日 K（窗口不超过 10 年）。
// adjust: none / forward（默认）/ backward。
func (c *Client) PriceHistorical(ctx context.Context, thscode string, start, end int64, adjust string) ([]PriceBar, int64, error) {
	if thscode == "" || start <= 0 || end < start {
		return nil, 0, fmt.Errorf("hithink: 参数不合法（thscode/start/end）")
	}
	switch adjust {
	case "none", "backward":
	default:
		adjust = "forward"
	}
	params := url.Values{
		"thscode": {thscode}, "interval": {"1d"},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
		"adjust": {adjust},
	}
	var data struct {
		Timestamp int64      `json:"timestamp"`
		Item      []PriceBar `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/prices/historical", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// PriceBarGroup 是批量历史 K 线中单个标的的结果；无记录时 Timestamp 为 nil 且 Bars 为空。
type PriceBarGroup struct {
	THSCode   string     `json:"thscode"`
	Timestamp *int64     `json:"timestamp"`
	Bars      []PriceBar `json:"item"`
}

// PriceHistoricalBatch 批量查询多只 A 股历史 K 线（最多 10 个代码，窗口不超过 10 年）。
// interval: 1d / 1w / 1mo；adjust: none / forward（默认）/ backward。
func (c *Client) PriceHistoricalBatch(ctx context.Context, thscodes []string, interval string, start, end int64, adjust string) ([]PriceBarGroup, error) {
	if len(thscodes) == 0 || len(thscodes) > 10 || start < 0 || end < start {
		return nil, fmt.Errorf("hithink: 参数不合法（thscodes/start/end）")
	}
	switch interval {
	case "1d", "1w", "1mo":
	default:
		return nil, fmt.Errorf("hithink: interval 仅支持 1d/1w/1mo")
	}
	switch adjust {
	case "none", "backward":
	default:
		adjust = "forward"
	}
	params := url.Values{
		"thscodes": {joinCodes(thscodes)}, "interval": {interval},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
		"adjust": {adjust},
	}
	var data struct {
		Item []PriceBarGroup `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/prices/historical-batch", params, &data); err != nil {
		return nil, err
	}
	return data.Item, nil
}

// HighFrequencyIntradayResult 是单日高频分时结果。
type HighFrequencyIntradayResult struct {
	Timestamp *int64           `json:"timestamp"`
	THSCode   string           `json:"thscode"`
	Interval  string           `json:"interval"`
	Items     []map[string]any `json:"item"`
}

// HighFrequencyIntraday 查询单只 A 股个股或指数一个交易日内的高频动向点（端内专用）。
// date 为空时使用当前窗口中的最近交易日；格式 YYYY-MM-DD。
func (c *Client) HighFrequencyIntraday(ctx context.Context, thscode, date string) (*HighFrequencyIntradayResult, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	if date != "" {
		params.Set("date", date)
	}
	var data HighFrequencyIntradayResult
	if err := c.get(ctx, "/api/a-share/high-frequency/intraday", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// financialModeParams 构造 A 股财务报表的取数模式参数。
// 取数模式二选一：limit（1~20，默认 4）或同时传 start/end 毫秒时间戳（end >= start）。
func financialModeParams(period string, limit int, start, end int64) (url.Values, error) {
	if period != "quarterly" {
		period = "annual"
	}
	params := url.Values{"period": {period}}
	switch {
	case start > 0 || end > 0:
		if start <= 0 || end < start || limit > 0 {
			return nil, fmt.Errorf("hithink: 区间模式需同时提供 start/end，且不能与 limit 混用")
		}
		params.Set("start", strconv.FormatInt(start, 10))
		params.Set("end", strconv.FormatInt(end, 10))
	default:
		if limit == 0 {
			limit = 4
		}
		if limit < 1 || limit > 20 {
			return nil, fmt.Errorf("hithink: limit 需在 1~20")
		}
		params.Set("limit", strconv.Itoa(limit))
	}
	return params, nil
}

// financialSeriesParams 构造单标的财务报表序列参数。
func financialSeriesParams(thscode, period string, limit int, start, end int64) (url.Values, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	params, err := financialModeParams(period, limit, start, end)
	if err != nil {
		return nil, err
	}
	params.Set("thscode", thscode)
	return params, nil
}

// financialBatchParams 构造多标的财务报表批量参数（1~10 个代码）。
func financialBatchParams(thscodes []string, period string, limit int, start, end int64) (url.Values, error) {
	if len(thscodes) == 0 || len(thscodes) > 10 {
		return nil, fmt.Errorf("hithink: thscodes 需为 1~10 个")
	}
	params, err := financialModeParams(period, limit, start, end)
	if err != nil {
		return nil, err
	}
	params.Set("thscodes", joinCodes(thscodes))
	return params, nil
}

// ASharesBalanceSheets 查询单只 A 股整体合并资产负债表多期序列。
func (c *Client) ASharesBalanceSheets(ctx context.Context, thscode, period string, limit int, start, end int64) ([]map[string]any, int64, error) {
	params, err := financialSeriesParams(thscode, period, limit, start, end)
	if err != nil {
		return nil, 0, err
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/financials/balance-sheets", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// ASharesIncomeStatements 查询单只 A 股整体合并利润表多期序列。
func (c *Client) ASharesIncomeStatements(ctx context.Context, thscode, period string, limit int, start, end int64) ([]map[string]any, int64, error) {
	params, err := financialSeriesParams(thscode, period, limit, start, end)
	if err != nil {
		return nil, 0, err
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/financials/income-statements", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// ASharesCashFlowStatements 查询单只 A 股整体合并现金流量表多期序列。
func (c *Client) ASharesCashFlowStatements(ctx context.Context, thscode, period string, limit int, start, end int64) ([]map[string]any, int64, error) {
	params, err := financialSeriesParams(thscode, period, limit, start, end)
	if err != nil {
		return nil, 0, err
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/financials/cash-flow-statements", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FinancialStatementGroup 是批量财务报表中单个标的的结果；无记录时 Timestamp 为 nil。
type FinancialStatementGroup struct {
	THSCode   string           `json:"thscode"`
	Timestamp *int64           `json:"timestamp"`
	Items     []map[string]any `json:"item"`
}

// ASharesBalanceSheetsBatch 批量查询多只 A 股的合并资产负债表（最多 10 个代码）。
func (c *Client) ASharesBalanceSheetsBatch(ctx context.Context, thscodes []string, period string, limit int, start, end int64) ([]FinancialStatementGroup, error) {
	params, err := financialBatchParams(thscodes, period, limit, start, end)
	if err != nil {
		return nil, err
	}
	var data struct {
		Item []FinancialStatementGroup `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/financials/balance-sheets-batch", params, &data); err != nil {
		return nil, err
	}
	return data.Item, nil
}

// ASharesIncomeStatementsBatch 批量查询多只 A 股的合并利润表（最多 10 个代码）。
func (c *Client) ASharesIncomeStatementsBatch(ctx context.Context, thscodes []string, period string, limit int, start, end int64) ([]FinancialStatementGroup, error) {
	params, err := financialBatchParams(thscodes, period, limit, start, end)
	if err != nil {
		return nil, err
	}
	var data struct {
		Item []FinancialStatementGroup `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/financials/income-statements-batch", params, &data); err != nil {
		return nil, err
	}
	return data.Item, nil
}

// LimitUpPoolPagination 是涨停池分页信息。
type LimitUpPoolPagination struct {
	Total int `json:"total"`
	Pages int `json:"pages"`
	Size  int `json:"size"`
	Page  int `json:"page"`
}

// LimitUpPoolResult 是涨停/连板股票池结果（条目字段按上游透传）。
type LimitUpPoolResult struct {
	Timestamp  int64                 `json:"timestamp"`
	Pagination LimitUpPoolPagination `json:"pagination"`
	Items      []map[string]any      `json:"item"`
}

// limitPoolParams 构造涨停/跌停/炸板池的公共分页参数。
func limitPoolParams(dateMS int64, page, size int, sortField, sortDir string, allowed map[string]bool, defaultField string) url.Values {
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 50
	} else if size > 200 {
		size = 200
	}
	if !allowed[sortField] {
		sortField = defaultField
	}
	if sortDir != "asc" {
		sortDir = "desc"
	}
	params := url.Values{
		"page": {strconv.Itoa(page)}, "size": {strconv.Itoa(size)},
		"sort_field": {sortField}, "sort_dir": {sortDir},
	}
	if dateMS > 0 {
		params.Set("date_ms", strconv.FormatInt(dateMS, 10))
	}
	return params
}

// LimitUpPool 查询某交易日的涨停/连板股票池。
// dateMS 为 Asia/Shanghai 零点的毫秒戳，0 表示省略；sortField 见文档，空值用 last_price；sortDir: asc/desc（默认 desc）。
func (c *Client) LimitUpPool(ctx context.Context, dateMS int64, page, size int, sortField, sortDir string) (*LimitUpPoolResult, error) {
	allowed := map[string]bool{"last_price": true, "continue_day_cnt": true, "seal_money": true, "limit_up_time": true}
	params := limitPoolParams(dateMS, page, size, sortField, sortDir, allowed, "last_price")
	var data LimitUpPoolResult
	if err := c.get(ctx, "/api/a-share/special-data/limit-up-pool", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// LimitDownPool 查询某交易日的跌停股票池。
// dateMS 为上海时区零点毫秒戳，0 表示省略；sortField 见文档，空值用 last_limit_time；sortDir: asc/desc（默认 desc）。
func (c *Client) LimitDownPool(ctx context.Context, dateMS int64, page, size int, sortField, sortDir string) (*LimitUpPoolResult, error) {
	allowed := map[string]bool{"last_limit_time": true, "first_limit_time": true, "last_price": true,
		"price_change_ratio_pct": true, "turnover_ratio_pct": true}
	params := limitPoolParams(dateMS, page, size, sortField, sortDir, allowed, "last_limit_time")
	var data LimitUpPoolResult
	if err := c.get(ctx, "/api/a-share/special-data/limit-down-pool", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// LimitUpLadderWindow 是连板天梯窗口元信息。
type LimitUpLadderWindow struct {
	Length    int            `json:"length"`
	DateList  []string       `json:"date_list"`
	BoardCaps map[string]int `json:"board_caps"`
}

// LimitUpLadderStock 是天梯中的个股条目。
type LimitUpLadderStock struct {
	THSCode     string `json:"thscode"`
	Ticker      string `json:"ticker"`
	Name        string `json:"name"`
	BoardNum    int    `json:"board_num"`
	SealNextday any    `json:"seal_nextday"`
	SignLevel   int    `json:"sign_level"`
}

// LimitUpLadderDay 是按交易日组织的连板矩阵。
type LimitUpLadderDay struct {
	Date   string                          `json:"date"`
	Boards map[string][]LimitUpLadderStock `json:"boards"`
}

// LimitUpLadderResult 是近 30 个交易日的连板梯队。
type LimitUpLadderResult struct {
	Timestamp int64               `json:"timestamp"`
	Window    LimitUpLadderWindow `json:"window"`
	Items     []LimitUpLadderDay  `json:"item"`
}

// LimitUpLadder 查询 A 股近 30 个交易日的连板梯队矩阵（无入参）。
func (c *Client) LimitUpLadder(ctx context.Context) (*LimitUpLadderResult, error) {
	var data LimitUpLadderResult
	if err := c.get(ctx, "/api/a-share/special-data/limit-up-ladder", nil, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// AnomalyAnalysis 是个股异动原因条目。
type AnomalyAnalysis struct {
	StockName       string   `json:"stock_name"`
	AnalysisContent string   `json:"analysis_content"`
	KeywordList     []string `json:"keyword_list"`
	THSCode         string   `json:"thscode"`
	TagName         string   `json:"tag_name"`
}

// AnomalyAnalysisListResult 是当日异动原因列表。
type AnomalyAnalysisListResult struct {
	Timestamp int64             `json:"timestamp"`
	Items     []AnomalyAnalysis `json:"item"`
}

// AnomalyAnalysisList 查询当日个股异动原因。
// tagCodes 为逗号分隔的异动标签（LIMIT_UP/LIMIT_DOWN/SHARP_RISE/SHARP_FALL/RAPID_RALLY/RAPID_DECLINE，OR 关系）；空值返回全部。
func (c *Client) AnomalyAnalysisList(ctx context.Context, tagCodes string) (*AnomalyAnalysisListResult, error) {
	params := url.Values{}
	if tagCodes != "" {
		params.Set("tag_codes", tagCodes)
	}
	var data AnomalyAnalysisListResult
	if err := c.get(ctx, "/api/a-share/special-data/anomaly-analysis-list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// AnomalyAnalysisStock 按同花顺代码批量查询当日个股异动原因（最多 50 个，按首次出现顺序返回）。
// 格式合法但当日无异动的代码会被忽略。
func (c *Client) AnomalyAnalysisStock(ctx context.Context, thscodes []string) (*AnomalyAnalysisListResult, error) {
	if len(thscodes) == 0 || len(thscodes) > 50 {
		return nil, fmt.Errorf("hithink: thscodes 需为 1~50 个")
	}
	params := url.Values{"thscodes": {joinCodes(thscodes)}}
	var data AnomalyAnalysisListResult
	if err := c.get(ctx, "/api/a-share/special-data/anomaly-analysis-stock", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// ASharesCashFlowStatementsBatch 批量查询多只 A 股的合并现金流量表（最多 10 个代码）。
func (c *Client) ASharesCashFlowStatementsBatch(ctx context.Context, thscodes []string, period string, limit int, start, end int64) ([]FinancialStatementGroup, error) {
	params, err := financialBatchParams(thscodes, period, limit, start, end)
	if err != nil {
		return nil, err
	}
	var data struct {
		Item []FinancialStatementGroup `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/financials/cash-flow-statements-batch", params, &data); err != nil {
		return nil, err
	}
	return data.Item, nil
}

// LimitBreakPool 查询某交易日的涨停炸板股票池。
// dateMS 为上海时区零点毫秒戳，0 表示省略；sortField 见文档，空值用 price_change_ratio_pct；sortDir: asc/desc（默认 desc）。
func (c *Client) LimitBreakPool(ctx context.Context, dateMS int64, page, size int, sortField, sortDir string) (*LimitUpPoolResult, error) {
	allowed := map[string]bool{"price_change_ratio_pct": true, "open_times": true, "last_price": true,
		"turnover_ratio_pct": true, "turnover": true}
	params := limitPoolParams(dateMS, page, size, sortField, sortDir, allowed, "price_change_ratio_pct")
	var data LimitUpPoolResult
	if err := c.get(ctx, "/api/a-share/special-data/limit-break-pool", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// DragonTigerClassicRecord 是营业部代表战绩。
type DragonTigerClassicRecord struct {
	THSCode      string `json:"thscode"`
	Name         string `json:"name"`
	BoardPattern string `json:"board_pattern"`
}

// DragonTigerDepartmentClassicRecordResult 是营业部身份与代表战绩。
type DragonTigerDepartmentClassicRecordResult struct {
	DepartmentID   string                    `json:"department_id"`
	DepartmentName *string                   `json:"department_name"`
	OrganizationID *string                   `json:"organization_id"`
	ClassicRecord  *DragonTigerClassicRecord `json:"classic_record"`
}

// DragonTigerDepartmentClassicRecord 查询营业部身份及一条代表战绩（无战绩时 ClassicRecord 为 nil）。
func (c *Client) DragonTigerDepartmentClassicRecord(ctx context.Context, departmentID string) (*DragonTigerDepartmentClassicRecordResult, error) {
	if departmentID == "" {
		return nil, fmt.Errorf("hithink: department_id 必填")
	}
	params := url.Values{"department_id": {departmentID}}
	var data DragonTigerDepartmentClassicRecordResult
	if err := c.get(ctx, "/api/a-share/special-data/dragon-tiger-department-classic-record", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
