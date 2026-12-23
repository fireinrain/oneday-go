package hithink

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

// FundNAV 是最新净值快照条目。日期字段为上海时区零点毫秒戳，可能缺失。
type FundNAV struct {
	THSCode    string   `json:"thscode"`
	UnitNAV    float64  `json:"unit_nav"`
	AdjNAV     float64  `json:"adj_nav"`
	NavDate    *int64   `json:"nav_date"`
	ChgPct     *float64 `json:"chg_pct"`
	ChgPctDate *int64   `json:"chg_pct_date"`
}

// FundNavSnapshot 批量查询基金最新净值（thscodes 1~20 个，必填）。
func (c *Client) FundNavSnapshot(ctx context.Context, thscodes []string) ([]FundNAV, error) {
	if len(thscodes) == 0 || len(thscodes) > 20 {
		return nil, fmt.Errorf("hithink: thscodes 需为 1~20 个")
	}
	params := url.Values{"thscodes": {joinCodes(thscodes)}}
	var data struct {
		Item []FundNAV `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/performance/nav-snapshot", params, &data); err != nil {
		return nil, err
	}
	return data.Item, nil
}

// FundHolding 是基金定期披露的持仓条目（可含股票、债券、基金资产）。
type FundHolding struct {
	THSCode                    string  `json:"thscode"`
	Ticker                     string  `json:"ticker"`
	StockName                  string  `json:"stock_name"`
	HoldRatio                  float64 `json:"hold_ratio"`
	AssetType                  string  `json:"asset_type"`
	PositionCapital            float64 `json:"position_capital"`
	PositionCount              float64 `json:"position_count"`
	SecurityMarketValueRatePct float64 `json:"security_market_value_rate_pct"`
	PeriodIncreaseRatePct      float64 `json:"period_increase_rate_pct"`
	InvestmentRank             int     `json:"investment_rank"`
	EndDateMS                  int64   `json:"end_date_ms"`
}

// FundHoldings 返回基金最新披露的重仓持仓。
func (c *Client) FundHoldings(ctx context.Context, thscode string) ([]FundHolding, int64, error) {
	params := url.Values{"thscode": {thscode}}
	var data struct {
		Timestamp int64         `json:"timestamp"`
		Item      []FundHolding `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/portfolio/holdings", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundHolderDetail 是持有人结构条目。
type FundHolderDetail struct {
	MergeScope        string  `json:"merge_scope"`
	ReportDateMS      int64   `json:"report_date_ms"`
	InsPosition       float64 `json:"ins_position"`
	HolderAmount      float64 `json:"holder_amount"`
	AvgHolderShare    float64 `json:"avg_holder_share"`
	PsnlRate          float64 `json:"psnl_rate"`
	MgmtStaffHoldRate float64 `json:"mgmt_staff_hold_rate"`
}

// FundHoldersDetail 查询基金持有人结构。mergeScope: all/merged/separate，空为服务端默认。
func (c *Client) FundHoldersDetail(ctx context.Context, thscode, mergeScope string) ([]FundHolderDetail, int64, error) {
	params := url.Values{"thscode": {thscode}}
	if mergeScope != "" {
		params.Set("merge_scope", mergeScope)
	}
	var data struct {
		Timestamp int64              `json:"timestamp"`
		Item      []FundHolderDetail `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/holders/detail", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundTopHolder 是前十大持有人条目。
type FundTopHolder struct {
	HolderID     string  `json:"holder_id"`
	HolderCode   string  `json:"holder_code"`
	HolderName   string  `json:"holder_name"`
	HolderType   string  `json:"holder_type"`
	Rank         int     `json:"rank"`
	HoldShare    float64 `json:"hold_share"`
	HoldRatePct  float64 `json:"hold_rate_pct"`
	ReportDateMS int64   `json:"report_date_ms"`
}

// FundHoldersTop 查询基金前十大持有人（limit 最大 10）。
func (c *Client) FundHoldersTop(ctx context.Context, thscode string, limit int) ([]FundTopHolder, int64, error) {
	params := url.Values{"thscode": {thscode}}
	if limit > 0 {
		if limit > 10 {
			limit = 10
		}
		params.Set("limit", strconv.Itoa(limit))
	}
	var data struct {
		Timestamp int64           `json:"timestamp"`
		Item      []FundTopHolder `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/holders/top", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundNavPoint 是历史净值点（unit_nav / adj_nav 依 nav_type 返回其一或两者）。
type FundNavPoint struct {
	NavDate int64    `json:"nav_date"`
	UnitNAV *float64 `json:"unit_nav"`
	AdjNAV  *float64 `json:"adj_nav"`
}

// FundNavHistory 查询基金历史净值。
// range: week/month/tmonth/hyear/year/twoyear/tyear/fyear（空为最新一条）；
// navType: unit / adj / unit,adj（空为服务端默认）。
func (c *Client) FundNavHistory(ctx context.Context, thscode, navRange, navType string) ([]FundNavPoint, int64, error) {
	params := url.Values{"thscode": {thscode}}
	if navRange != "" {
		params.Set("range", navRange)
	}
	if navType != "" {
		params.Set("nav_type", navType)
	}
	var data struct {
		Timestamp int64          `json:"timestamp"`
		Item      []FundNavPoint `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/performance/nav", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// fundCodeParams 校验 thscode 与 thscodes 二选一。
func fundCodeParams(thscode string, thscodes []string) (url.Values, error) {
	hasOne, hasMany := thscode != "", len(thscodes) > 0
	if hasOne == hasMany {
		return nil, fmt.Errorf("hithink: thscode 与 thscodes 必须二选一")
	}
	params := url.Values{}
	if hasOne {
		params.Set("thscode", thscode)
	} else {
		params.Set("thscodes", joinCodes(thscodes))
	}
	return params, nil
}

// FundReturns 查询基金区间收益指标（字段按上游原样透传）。
func (c *Client) FundReturns(ctx context.Context, thscode string, thscodes []string) ([]map[string]any, int64, error) {
	params, err := fundCodeParams(thscode, thscodes)
	if err != nil {
		return nil, 0, err
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/performance/returns", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundDrawdowns 查询基金最大回撤（字段按上游原样透传）。
func (c *Client) FundDrawdowns(ctx context.Context, thscode string, thscodes []string) ([]map[string]any, int64, error) {
	params, err := fundCodeParams(thscode, thscodes)
	if err != nil {
		return nil, 0, err
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/performance/drawdowns", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundManagerDetail 查询基金经理详情（数据结构按上游原样返回）。
func (c *Client) FundManagerDetail(ctx context.Context, managerID string) (any, error) {
	return c.managerCall(ctx, "/api/fund/managers/detail", managerID)
}

// FundManagerPerformance 查询基金经理业绩（原样返回）。
func (c *Client) FundManagerPerformance(ctx context.Context, managerID string) (any, error) {
	return c.managerCall(ctx, "/api/fund/managers/performance", managerID)
}

// FundManagerExperience 查询基金经理从业经历（原样返回）。
func (c *Client) FundManagerExperience(ctx context.Context, managerID string) (any, error) {
	return c.managerCall(ctx, "/api/fund/managers/experience", managerID)
}

// FundManagerInvestmentStyle 查询基金经理投资风格（原样返回）。
func (c *Client) FundManagerInvestmentStyle(ctx context.Context, managerID string) (any, error) {
	return c.managerCall(ctx, "/api/fund/managers/investment-style", managerID)
}

func (c *Client) managerCall(ctx context.Context, path, managerID string) (any, error) {
	if managerID == "" {
		return nil, fmt.Errorf("hithink: manager_id 必填")
	}
	params := url.Values{"manager_id": {managerID}}
	var data any
	if err := c.get(ctx, path, params, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// FundCompany 是基金公司详情。
type FundCompany struct {
	CompanyID         string   `json:"company_id"`
	CompanyName       string   `json:"company_name"`
	CompanyType       string   `json:"company_type"`
	EstablishedDateMS int64    `json:"established_date_ms"`
	FundCount         int      `json:"fund_count"`
	Scale             *float64 `json:"scale"`
}

// FundCompanyDetail 查询基金公司详情（company_id 来自基金基本资料）。
func (c *Client) FundCompanyDetail(ctx context.Context, companyID string) ([]FundCompany, int64, error) {
	if companyID == "" {
		return nil, 0, fmt.Errorf("hithink: company_id 必填")
	}
	params := url.Values{"company_id": {companyID}}
	var data struct {
		Timestamp int64         `json:"timestamp"`
		Item      []FundCompany `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/companies/detail", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundFinancialIndicator 是基金财务指标（报告期）。
type FundFinancialIndicator struct {
	StartDateMS        int64   `json:"start_date_ms"`
	EndDateMS          int64   `json:"end_date_ms"`
	PublishDateMS      int64   `json:"publish_date_ms"`
	DistributionProfit float64 `json:"distribution_profit"`
	CurrentProfit      float64 `json:"current_profit"`
	ShareNAV           float64 `json:"share_nav"`
	NAVRate            float64 `json:"nav_rate"`
}

// FundFinancialIndicators 查询基金财务指标。
func (c *Client) FundFinancialIndicators(ctx context.Context, thscode string) ([]FundFinancialIndicator, int64, error) {
	params := url.Values{"thscode": {thscode}}
	var data struct {
		Timestamp int64                    `json:"timestamp"`
		Item      []FundFinancialIndicator `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/financials/indicators", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// ETFFlowPoint 是宽基 ETF 申购净流入日统计（金额可空且可为负）。
type ETFFlowPoint struct {
	DateMS    int64    `json:"date_ms"`
	NetInflow *float64 `json:"net_inflow"`
}

// ETFNetInflowHistorical 查询宽基 ETF 申购净流入日统计，并返回可用时间窗口。
func (c *Client) ETFNetInflowHistorical(ctx context.Context) ([]ETFFlowPoint, string, string, int64, error) {
	var data struct {
		Timestamp          int64          `json:"timestamp"`
		AvailableStartDate string         `json:"available_start_date"`
		AvailableEndDate   string         `json:"available_end_date"`
		Item               []ETFFlowPoint `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/etf-flow/net-inflow-historical", nil, &data); err != nil {
		return nil, "", "", 0, err
	}
	return data.Item, data.AvailableStartDate, data.AvailableEndDate, data.Timestamp, nil
}

// FundBacktestIndicator 是基金回测可用指标定义。
type FundBacktestIndicator struct {
	ID               int64   `json:"id"`
	IndicatorName    string  `json:"indicator_name"`
	IndicatorCode    string  `json:"indicator_code"`
	Type             int     `json:"type"`
	ValueKind        int     `json:"value_kind"`
	SupportOperation string  `json:"support_operation"`
	Unit             *string `json:"unit"`
	Description      *string `json:"description"`
	StateRules       any     `json:"state_rules"`
	CreateTime       string  `json:"create_time"`
	UpdateTime       string  `json:"update_time"`
}

// FundBacktestIndicators 返回基金回测可用的指标定义（无业务参数）。
func (c *Client) FundBacktestIndicators(ctx context.Context) ([]FundBacktestIndicator, error) {
	var items []FundBacktestIndicator
	if err := c.get(ctx, "/api/fund/backtest/indicators", nil, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// FundBacktestQuery 是基金回测参数（条件为 JSON 字符串）。
type FundBacktestQuery struct {
	THSCode          string
	BuyConditions    string
	SellConditions   string
	BuyFrequencyType string
	MaxBuyTimes      float64
	PerBuyAmount     float64
}

// FundBacktestMetrics 是回测指标。
type FundBacktestMetrics struct {
	StrategyReturn float64 `json:"strategy_return"`
	FundReturn     float64 `json:"fund_return"`
	ExcessReturn   float64 `json:"excess_return"`
	WinRate        float64 `json:"win_rate"`
	MaxDrawdown    float64 `json:"max_drawdown"`
}

// FundBacktestTrade 是逐笔交易。
type FundBacktestTrade struct {
	TradeDate string   `json:"trade_date"`
	Type      string   `json:"type"`
	Price     float64  `json:"price"`
	Amount    float64  `json:"amount"`
	Shares    float64  `json:"shares"`
	Profit    *float64 `json:"profit"`
}

// FundBacktestResult 是基金回测结果。
type FundBacktestResult struct {
	StartDate   string              `json:"start_date"`
	EndDate     string              `json:"end_date"`
	Metrics     FundBacktestMetrics `json:"metrics"`
	TradeCount  int                 `json:"trade_count"`
	Trades      []FundBacktestTrade `json:"trades"`
	CurvePoints []map[string]any    `json:"curve_points"`
}

// FundBacktestResult 运行基金在线回测。
func (c *Client) FundBacktestResult(ctx context.Context, q FundBacktestQuery) (*FundBacktestResult, error) {
	if q.THSCode == "" || q.BuyConditions == "" || q.SellConditions == "" || q.BuyFrequencyType == "" {
		return nil, fmt.Errorf("hithink: thscode/buy_conditions/sell_conditions/buy_frequency_type 必填")
	}
	params := url.Values{
		"thscode":            {q.THSCode},
		"buy_conditions":     {q.BuyConditions},
		"sell_conditions":    {q.SellConditions},
		"buy_frequency_type": {q.BuyFrequencyType},
		"max_buy_times":      {strconv.FormatFloat(q.MaxBuyTimes, 'f', -1, 64)},
		"per_buy_amount":     {strconv.FormatFloat(q.PerBuyAmount, 'f', -1, 64)},
	}
	var data FundBacktestResult
	if err := c.get(ctx, "/api/fund/backtest/result", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// FundQuota 是 QDII 额度汇总条目（数值为字符串）。
type FundQuota struct {
	Name       string `json:"name"`
	Unlimited  string `json:"unlimited"`
	TotalLimit string `json:"total_limit"`
	Total      string `json:"total"`
	Buy        string `json:"buy"`
}

// FundQuotaSummary 查询 QDII 分类额度汇总。
// tab 为分类数组，例如 []string{"nazhi100"}。
func (c *Client) FundQuotaSummary(ctx context.Context, tab []string) ([]FundQuota, error) {
	if len(tab) == 0 {
		return nil, fmt.Errorf("hithink: tab 必填")
	}
	raw, err := json.Marshal(tab)
	if err != nil {
		return nil, err
	}
	params := url.Values{"tab": {string(raw)}}
	var items []FundQuota
	if err := c.get(ctx, "/api/fund/quota/summary", params, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// FundPerformanceIndicatorsHistorical 返回基金历史业绩指标（字段透传）。
// start/end 为毫秒时间戳，均必填。
func (c *Client) FundPerformanceIndicatorsHistorical(ctx context.Context, thscode string, start, end int64) ([]map[string]any, int64, error) {
	if thscode == "" || start <= 0 || end <= 0 {
		return nil, 0, fmt.Errorf("hithink: thscode/start/end 必填")
	}
	params := url.Values{
		"thscode": {thscode},
		"start":   {strconv.FormatInt(start, 10)},
		"end":     {strconv.FormatInt(end, 10)},
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/performance/indicators-historical", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundStockHolding 是基金历史股票持仓条目。
type FundStockHolding struct {
	THSCode           string   `json:"thscode"`
	Ticker            string   `json:"ticker"`
	Name              string   `json:"name"`
	AssetType         string   `json:"asset_type"`
	HoldRatio         float64  `json:"hold_ratio"`
	MarketValue       *float64 `json:"market_value"`
	PeriodIncreasePct *float64 `json:"period_increase_pct"`
	Rank              int      `json:"rank"`
	ReportType        string   `json:"report_type"`
	EndDateMS         int64    `json:"end_date_ms"`
}

// FundPortfolioStockHistory 查询基金历史股票持仓。
func (c *Client) FundPortfolioStockHistory(ctx context.Context, thscode, reportType, endDate string) ([]FundStockHolding, int64, error) {
	if thscode == "" || reportType == "" || endDate == "" {
		return nil, 0, fmt.Errorf("hithink: thscode/report_type/end_date 必填")
	}
	params := url.Values{"thscode": {thscode}, "report_type": {reportType}, "end_date": {endDate}}
	var data struct {
		Timestamp int64              `json:"timestamp"`
		Item      []FundStockHolding `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/portfolio/stock-history", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundAssetAllocation 是基金资产配置（比例，%）。
type FundAssetAllocation struct {
	ReportDateMS    int64   `json:"report_date_ms"`
	StockRatioPct   float64 `json:"stock_ratio_pct"`
	BondRatioPct    float64 `json:"bond_ratio_pct"`
	DepositRatioPct float64 `json:"deposit_ratio_pct"`
	OtherRatioPct   float64 `json:"other_ratio_pct"`
}

// FundAssetAllocation 查询基金资产配置。
func (c *Client) FundAssetAllocation(ctx context.Context, thscode string) ([]FundAssetAllocation, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data struct {
		Timestamp int64                 `json:"timestamp"`
		Item      []FundAssetAllocation `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/portfolio/asset-allocation", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundIndustryAllocation 是基金行业配置条目。
type FundIndustryAllocation struct {
	ReportPeriod string  `json:"report_period"`
	IndustryName string  `json:"industry_name"`
	RatioPct     float64 `json:"ratio_pct"`
}

// FundIndustryAllocation 查询基金行业配置。
func (c *Client) FundIndustryAllocation(ctx context.Context, thscode string) ([]FundIndustryAllocation, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data struct {
		Timestamp int64                    `json:"timestamp"`
		Item      []FundIndustryAllocation `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/portfolio/industry-allocation", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundPortfolioBondHistory 查询基金历史债券持仓。
// 参数与股票历史持仓一致：基金代码、报告类型、报告截止日。
// 条目字段较多，按上游原样透传。
func (c *Client) FundPortfolioBondHistory(ctx context.Context, thscode, reportType, endDate string) ([]map[string]any, int64, error) {
	if thscode == "" || reportType == "" || endDate == "" {
		return nil, 0, fmt.Errorf("hithink: thscode/report_type/end_date 必填")
	}
	params := url.Values{"thscode": {thscode}, "report_type": {reportType}, "end_date": {endDate}}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/portfolio/bond-history", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundStockReportDates 返回基金股票持仓的报告日期（条目按上游透传）。
func (c *Client) FundStockReportDates(ctx context.Context, thscode, reportType string) ([]map[string]any, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	if reportType != "" {
		params.Set("report_type", reportType)
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/portfolio/stock-report-dates", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundBondReportDates 返回基金债券持仓的报告日期（条目按上游透传）。
func (c *Client) FundBondReportDates(ctx context.Context, thscode, reportType string) ([]map[string]any, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	if reportType != "" {
		params.Set("report_type", reportType)
	}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/portfolio/bond-report-dates", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundDividend 是基金分红记录（日期为毫秒戳，可空）。
type FundDividend struct {
	PerTenCashBeforeTax *float64 `json:"per_ten_cash_before_tax"`
	PerTenCashAfterTax  *float64 `json:"per_ten_cash_after_tax"`
	Progress            string   `json:"progress"`
	PublishDateMS       int64    `json:"publish_date_ms"`
	RegistrationDateMS  *int64   `json:"registration_date_ms"`
	ExDividendDateMS    *int64   `json:"ex_dividend_date_ms"`
	PaymentDateMS       *int64   `json:"payment_date_ms"`
	ReinvestmentDateMS  *int64   `json:"reinvestment_date_ms"`
	ProfitBaseDateMS    *int64   `json:"profit_base_date_ms"`
	InDividendDateMS    *int64   `json:"in_dividend_date_ms"`
}

// FundDividendsResult 是基金分红汇总。
type FundDividendsResult struct {
	DividendCount int            `json:"dividend_count"`
	DividendTotal float64        `json:"dividend_total"`
	Items         []FundDividend `json:"item"`
}

// FundDividends 查询基金分红记录。
func (c *Client) FundDividends(ctx context.Context, thscode string) (*FundDividendsResult, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data struct {
		Timestamp     int64          `json:"timestamp"`
		DividendCount int            `json:"dividend_count"`
		DividendTotal float64        `json:"dividend_total"`
		Item          []FundDividend `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/corporate-actions/dividends", params, &data); err != nil {
		return nil, 0, err
	}
	return &FundDividendsResult{DividendCount: data.DividendCount, DividendTotal: data.DividendTotal, Items: data.Item}, data.Timestamp, nil
}

// FundDiagnosticsDetail 查询基金诊断详情（字段按上游透传）。
func (c *Client) FundDiagnosticsDetail(ctx context.Context, thscode string) (map[string]any, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data map[string]any
	if err := c.get(ctx, "/api/fund/diagnostics/detail", params, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// FundBalanceSheets 查询基金资产负债表（条目字段按上游透传）。
func (c *Client) FundBalanceSheets(ctx context.Context, thscode string) ([]map[string]any, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/financials/balance-sheets", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundIncomeStatements 查询基金利润表（条目字段按上游透传）。
func (c *Client) FundIncomeStatements(ctx context.Context, thscode string) ([]map[string]any, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/financials/income-statements", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundNavVolatility 是净值波动条目（rsi 为 0~1 比例原值）。
type FundNavVolatility struct {
	THSCode string   `json:"thscode"`
	RSI     *float64 `json:"rsi"`
}

// FundNavVolatility 批量查询最新净值波动指标（1~20 个代码）。
func (c *Client) FundNavVolatility(ctx context.Context, thscodes []string) ([]FundNavVolatility, error) {
	if len(thscodes) == 0 || len(thscodes) > 20 {
		return nil, fmt.Errorf("hithink: thscodes 需为 1~20 个")
	}
	params := url.Values{"thscodes": {joinCodes(thscodes)}}
	var data struct {
		Item []FundNavVolatility `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/performance/nav-volatility", params, &data); err != nil {
		return nil, err
	}
	return data.Item, nil
}

// FundMarketSnapshot 批量查询 ETF/LOF 平铺行情快照（1~100 个代码）。
// 返回条目字段按上游透传；timestamp 为最新有效时间，无有效数据时为 nil。
func (c *Client) FundMarketSnapshot(ctx context.Context, thscodes []string) ([]map[string]any, *int64, error) {
	if len(thscodes) == 0 || len(thscodes) > 100 {
		return nil, nil, fmt.Errorf("hithink: thscodes 需为 1~100 个")
	}
	params := url.Values{"thscode": {joinCodes(thscodes)}}
	var data struct {
		Timestamp *int64           `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/market/snapshot", params, &data); err != nil {
		return nil, nil, err
	}
	return data.Item, data.Timestamp, nil
}

// FundMarketHistorical 查询单只 ETF 的历史日线行情（前复权，窗口最长 5 个自然年）。
func (c *Client) FundMarketHistorical(ctx context.Context, thscode string, start, end int64) ([]PriceBar, int64, error) {
	if thscode == "" || start <= 0 || end < start {
		return nil, 0, fmt.Errorf("hithink: 参数不合法（thscode/start/end）")
	}
	params := url.Values{
		"thscode": {thscode}, "interval": {"1d"},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
	}
	var data struct {
		Timestamp int64      `json:"timestamp"`
		Item      []PriceBar `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/market/historical", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundMarketHistoricalBatch 批量查询多只 ETF 的前复权历史日线（最多 10 个代码，窗口最长 5 年）。
func (c *Client) FundMarketHistoricalBatch(ctx context.Context, thscodes []string, start, end int64) ([]PriceBarGroup, error) {
	if len(thscodes) == 0 || len(thscodes) > 10 || start < 0 || end < start {
		return nil, fmt.Errorf("hithink: 参数不合法（thscodes/start/end）")
	}
	params := url.Values{
		"thscodes": {joinCodes(thscodes)}, "interval": {"1d"},
		"start": {strconv.FormatInt(start, 10)}, "end": {strconv.FormatInt(end, 10)},
	}
	var data struct {
		Item []PriceBarGroup `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/market/historical-batch", params, &data); err != nil {
		return nil, err
	}
	return data.Item, nil
}

// FundProfileDetail 查询基金基本资料（条目字段按上游透传）。
func (c *Client) FundProfileDetail(ctx context.Context, thscode string) ([]map[string]any, int64, error) {
	if thscode == "" {
		return nil, 0, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/profile/detail", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundOfferingsList 查询当前或即将募集的基金列表。
// subscribe: active（当前募集）或 upcoming（即将募集）。
func (c *Client) FundOfferingsList(ctx context.Context, subscribe string) ([]map[string]any, int64, error) {
	if subscribe != "active" && subscribe != "upcoming" {
		return nil, 0, fmt.Errorf("hithink: subscribe 仅支持 active/upcoming")
	}
	params := url.Values{"subscribe": {subscribe}}
	var data struct {
		Timestamp int64            `json:"timestamp"`
		Item      []map[string]any `json:"item"`
	}
	if err := c.get(ctx, "/api/fund/offerings/list", params, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}

// FundQuotaList 查询 QDII 额度列表。
// tab 为分类数组（如 []string{"remen"}）；buy 为可购状态过滤，nil 时不传。
func (c *Client) FundQuotaList(ctx context.Context, tab []string, buy *bool) ([]map[string]any, error) {
	if len(tab) == 0 {
		return nil, fmt.Errorf("hithink: tab 不能为空")
	}
	tabJSON, err := json.Marshal(tab)
	if err != nil {
		return nil, err
	}
	params := url.Values{"tab": {string(tabJSON)}}
	if buy != nil {
		params.Set("buy", strconv.FormatBool(*buy))
	}
	var data []map[string]any
	if err := c.get(ctx, "/api/fund/quota/list", params, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// FundNewsArticle 是基金资讯条目。
type FundNewsArticle struct {
	ID            string  `json:"id"`
	ContentType   string  `json:"content_type"`
	Title         string  `json:"title"`
	Summary       string  `json:"summary"`
	Source        string  `json:"source"`
	URL           string  `json:"url"`
	ImageURL      *string `json:"image_url"`
	Author        string  `json:"author"`
	PublishTimeMS int64   `json:"publish_time_ms"`
}

// FundNewsArticleListResult 是基金资讯分页结果。
type FundNewsArticleListResult struct {
	Timestamp int64             `json:"timestamp"`
	Limit     int               `json:"limit"`
	Offset    string            `json:"offset"`
	HasMore   bool              `json:"has_more"`
	Items     []FundNewsArticle `json:"item"`
}

// FundNewsArticleList 查询基金资讯列表。
// offset 为不透明翻页游标，下一页应原样回传上一页的 data.offset；limit <= 0 时不传。
func (c *Client) FundNewsArticleList(ctx context.Context, thscode string, limit int, offset string) (*FundNewsArticleListResult, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	params := url.Values{"thscode": {thscode}}
	if limit > 0 {
		params.Set("limit", strconv.Itoa(limit))
	}
	if offset != "" {
		params.Set("offset", offset)
	}
	var data FundNewsArticleListResult
	if err := c.get(ctx, "/api/fund/news/article-list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
