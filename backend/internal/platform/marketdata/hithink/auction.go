package hithink

import (
	"context"
	"fmt"
	"net/url"
)

// AuctionOpportunity 是集合竞价机会记录。
type AuctionOpportunity struct {
	THSCode        string   `json:"thscode"`
	Ticker         string   `json:"ticker"`
	Name           string   `json:"name"`
	WarnType       string   `json:"warn_type"`
	WarnName       *string  `json:"warn_name"`
	WarnTimestamp  int64    `json:"warn_timestamp"`
	BidPrice       *float64 `json:"bid_price"`
	BidChangeRatio *float64 `json:"bid_change_ratio"`
	BidAmount      *float64 `json:"bid_amount"`
	PreviousAmount *float64 `json:"previous_amount"`
	BidVolume      *float64 `json:"bid_volume"`
	PreviousVolume *float64 `json:"previous_volume"`
	Explain        string   `json:"explain"`
	Grade          *string  `json:"grade"`
	RelatedBlock   any      `json:"related_block"`
}

// Pagination 是分页信息。
type Pagination struct {
	Page    int  `json:"page"`
	Size    int  `json:"size"`
	Total   int  `json:"total"`
	HasNext bool `json:"has_next"`
}

// AuctionOpportunitiesResult 是竞价机会查询结果。
type AuctionOpportunitiesResult struct {
	Timestamp  int64                `json:"timestamp"`
	TradeDate  string               `json:"trade_date"`
	Mode       string               `json:"mode"`
	Item       []AuctionOpportunity `json:"item"`
	Pagination Pagination           `json:"pagination"`
}

// AuctionQuery 是竞价机会筛选参数（零值表示不传）。
type AuctionQuery struct {
	Date      string
	WarnTypes string
	Market    string
	ExcludeST bool
	THSCodes  string
	SortBy    string
	SortOrder string
	Page      int
	Size      int
}

// AuctionOpportunities 查询实时或历史集合竞价机会。
func (c *Client) AuctionOpportunities(ctx context.Context, q AuctionQuery) (*AuctionOpportunitiesResult, error) {
	params := url.Values{}
	set := func(k, v string) {
		if v != "" {
			params.Set(k, v)
		}
	}
	set("date", q.Date)
	set("warn_types", q.WarnTypes)
	set("market", q.Market)
	if q.ExcludeST {
		params.Set("exclude_st", "true")
	}
	set("thscodes", q.THSCodes)
	set("sort_by", q.SortBy)
	set("sort_order", q.SortOrder)
	if q.Page > 0 {
		params.Set("page", intStr(q.Page))
	}
	if q.Size > 0 {
		params.Set("size", intStr(q.Size))
	}
	var data AuctionOpportunitiesResult
	if err := c.get(ctx, "/api/a-share/special-data/auction-stock-opportunities", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// AuctionSnapshotResult 是集合竞价快照结果（条目字段按上游透传）。
type AuctionSnapshotResult struct {
	Timestamp    int64            `json:"timestamp"`
	AuctionPhase string           `json:"auction_phase"`
	DataStatus   string           `json:"data_status"`
	Total        int              `json:"total"`
	Items        []map[string]any `json:"item"`
}

// AuctionSnapshot 查询 A 股集合竞价快照（1~100 个代码）。
// stage: live（实时阶段）/ final（终态，默认）。
func (c *Client) AuctionSnapshot(ctx context.Context, thscodes []string, stage string) (*AuctionSnapshotResult, error) {
	if len(thscodes) == 0 || len(thscodes) > 100 {
		return nil, fmt.Errorf("hithink: thscodes 需为 1~100 个")
	}
	if stage != "live" {
		stage = "final"
	}
	params := url.Values{"thscodes": {joinCodes(thscodes)}, "stage": {stage}}
	var data AuctionSnapshotResult
	if err := c.get(ctx, "/api/a-share/auction/snapshot", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// AuctionBenchmarkItem 是竞价短期基准条目。
type AuctionBenchmarkItem struct {
	THSCode    string   `json:"thscode"`
	Ticker     string   `json:"ticker"`
	Name       string   `json:"name"`
	AuctionPct *float64 `json:"auction_pct"`
	Tags       []string `json:"tags"`
}

// AuctionShortTermBenchmarkResult 是竞价短期基准结果。
type AuctionShortTermBenchmarkResult struct {
	Timestamp int64                  `json:"timestamp"`
	Date      string                 `json:"date"`
	DateMS    int64                  `json:"date_ms"`
	Items     []AuctionBenchmarkItem `json:"item"`
}

// AuctionShortTermBenchmark 查询竞价短期基准。
// date 格式 yyyy-MM-dd；空字符串使用上海时区当日，非交易日不回退。
func (c *Client) AuctionShortTermBenchmark(ctx context.Context, date string) (*AuctionShortTermBenchmarkResult, error) {
	params := url.Values{}
	if date != "" {
		params.Set("date", date)
	}
	var data AuctionShortTermBenchmarkResult
	if err := c.get(ctx, "/api/a-share/auction/short-term-benchmark", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
