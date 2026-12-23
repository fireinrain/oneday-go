package hithink

import (
	"context"
	"fmt"
	"net/url"
)

// HKIPOPagination 是港股 IPO 分页信息；总数未知时 Total 为 nil。
type HKIPOPagination struct {
	Page    int  `json:"page"`
	Size    int  `json:"size"`
	Total   *int `json:"total"`
	HasNext bool `json:"has_next"`
}

// HKIPOApplication 是港股新股递表记录。
type HKIPOApplication struct {
	CompanyName     string  `json:"company_name"`
	ApplicationDate *string `json:"application_date"`
}

// HKIPOApplicationListResult 是递表记录分页结果。
type HKIPOApplicationListResult struct {
	Items      []HKIPOApplication `json:"item"`
	Pagination HKIPOPagination    `json:"pagination"`
}

// HKIPOApplicationList 分页查询港股公司递表记录（每页 50 条，页码从 1 开始）。
func (c *Client) HKIPOApplicationList(ctx context.Context, page int) (*HKIPOApplicationListResult, error) {
	if page < 1 {
		page = 1
	}
	params := url.Values{"page": {intStr(page)}}
	var data HKIPOApplicationListResult
	if err := c.get(ctx, "/api/hk-share/ipo/application-list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// HKIPOCalendarItem 是港股认购/待上市日历条目。
type HKIPOCalendarItem struct {
	IssueCode           string   `json:"issue_code"`
	THSCode             *string  `json:"thscode"`
	Name                string   `json:"name"`
	ListingDate         *string  `json:"listing_date"`
	IssuePrice          *float64 `json:"issue_price"`
	Currency            *string  `json:"currency"`
	SubscriptionEndDate *string  `json:"subscription_end_date"`
	EntryFee            *float64 `json:"entry_fee"`
	IssuePriceText      *string  `json:"issue_price_text"`
}

// HKIPOCalendarListResult 是港股认购/待上市日历。
type HKIPOCalendarListResult struct {
	Status string              `json:"status"`
	Items  []HKIPOCalendarItem `json:"item"`
}

// HKIPOCalendarList 查询港股可认购或待上市列表。
// status: subscribable / awaiting_listing。
func (c *Client) HKIPOCalendarList(ctx context.Context, status string) (*HKIPOCalendarListResult, error) {
	if status != "subscribable" && status != "awaiting_listing" {
		return nil, fmt.Errorf("hithink: status 仅支持 subscribable/awaiting_listing")
	}
	params := url.Values{"status": {status}}
	var data HKIPOCalendarListResult
	if err := c.get(ctx, "/api/hk-share/ipo/calendar-list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// HKIPOPriceRange 是港股招股价区间（可空）。
type HKIPOPriceRange struct {
	Lower *float64 `json:"lower"`
	Upper *float64 `json:"upper"`
}

// HKIPOIssueDetail 是港股新股发行详情。
type HKIPOIssueDetail struct {
	IssueCode       string           `json:"issue_code"`
	Currency        string           `json:"currency"`
	IssuePriceRange *HKIPOPriceRange `json:"issue_price_range"`
	LotSize         *int             `json:"lot_size"`
	EntryFee        *float64         `json:"entry_fee"`
}

// HKIPOIssueDetail 按发行记录标识查询招股价区间、每手股数与入场费（港元）。
func (c *Client) HKIPOIssueDetail(ctx context.Context, issueCode string) (*HKIPOIssueDetail, error) {
	if issueCode == "" || len(issueCode) > 32 {
		return nil, fmt.Errorf("hithink: issue_code 必填且最多 32 字符")
	}
	params := url.Values{"issue_code": {issueCode}}
	var data HKIPOIssueDetail
	if err := c.get(ctx, "/api/hk-share/ipo/issue-detail", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
