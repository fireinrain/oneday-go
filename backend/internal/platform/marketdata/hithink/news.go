package hithink

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// NewsFlashTag 是快讯标签。
type NewsFlashTag struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// NewsFlash 是快讯条目（id/seq 为十进制字符串，精确保留 64 位整数）。
type NewsFlash struct {
	ID         string         `json:"id"`
	Seq        string         `json:"seq"`
	Title      string         `json:"title"`
	EncodedURL string         `json:"encoded_url"`
	Summary    string         `json:"summary"`
	Tags       []NewsFlashTag `json:"tags"`
}

// 公开快讯栏目 ID。
const (
	FlashTagAShare  = 21103
	FlashTagNotice  = 34843
	FlashTagFutures = 33775
	FlashTagAnomaly = 21111
	FlashTagHK      = 21105
	FlashTagUS      = 21107
)

// NewsFlashList 拉取指定栏目的快讯。
// 首屏 seq 传 "0"；翻历史传上一页最后一条的 Seq；空数组表示没有更多。
func (c *Client) NewsFlashList(ctx context.Context, tagID int, seq string) ([]NewsFlash, error) {
	if seq == "" {
		seq = "0"
	}
	params := url.Values{"tag_id": {strconv.Itoa(tagID)}, "seq": {seq}}
	var data struct {
		Items []NewsFlash `json:"items"`
	}
	if err := c.get(ctx, "/api/news/flash/list", params, &data); err != nil {
		return nil, err
	}
	return data.Items, nil
}

// NoticeItem 是公告列表条目。
type NoticeItem struct {
	Seq        string  `json:"seq"`
	GUID       string  `json:"guid"`
	Title      string  `json:"title"`
	Time       string  `json:"time"`
	Date       string  `json:"date"`
	Type       *string `json:"type"`
	PCURL      string  `json:"pc_url"`
	NoticeType string  `json:"note_type"`
}

// NoticeListResult 是公告列表结果；NextCtime 作为下一页游标原样回传。
type NoticeListResult struct {
	Items     []NoticeItem `json:"items"`
	NextCtime string       `json:"next_ctime"`
}

// NoticeList 查询个股公告列表。
// ctime 首屏传 "0"，之后传上一页的 NextCtime；limit 1~100。
func (c *Client) NoticeList(ctx context.Context, thscode, ctime string, limit int, classify string) (*NoticeListResult, error) {
	if ctime == "" {
		ctime = "0"
	}
	params := url.Values{"thscode": {thscode}, "ctime": {ctime}}
	if limit > 0 {
		params.Set("limit", strconv.Itoa(limit))
	}
	if classify != "" {
		params.Set("classify", classify)
	}
	var data NoticeListResult
	if err := c.get(ctx, "/api/news/notice/list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// NoticeDetail 是公告详情与结构化解读。
type NoticeDetail struct {
	Seq                         string  `json:"seq"`
	GUID                        string  `json:"guid"`
	Title                       string  `json:"title"`
	ReportPeriod                *string `json:"report_period"`
	Summary                     any     `json:"summary"`
	MonthlyReportInterpretation any     `json:"monthly_report_interpretation"`
}

// NoticeDetail 查询公告详情（seq 取自列表条目）。
func (c *Client) NoticeDetail(ctx context.Context, seq string) (*NoticeDetail, error) {
	params := url.Values{"seq": {seq}}
	var data NoticeDetail
	if err := c.get(ctx, "/api/news/notice/detail", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// NewsArticle 是资讯详情（content 为 HTML 正文）。
type NewsArticle struct {
	EncodedSeq    string  `json:"encoded_seq"`
	Title         string  `json:"title"`
	Author        *string `json:"author"`
	Summary       string  `json:"summary"`
	Content       string  `json:"content"`
	Source        string  `json:"source"`
	PublishTimeMS int64   `json:"publish_time_ms"`
	IsKuaixun     bool    `json:"is_kuaixun"`
}

// NewsArticleDetail 查询资讯详情。
// encodedSeq 取自快讯列表 encoded_url 末段去掉 .shtml；clientType 推荐 WEB。
func (c *Client) NewsArticleDetail(ctx context.Context, encodedSeq, clientType string) (*NewsArticle, error) {
	if encodedSeq == "" {
		return nil, fmt.Errorf("hithink: encoded_seq 必填")
	}
	if clientType == "" {
		clientType = "WEB"
	}
	params := url.Values{"client_type": {clientType}, "encoded_seq": {encodedSeq}}
	var data NewsArticle
	if err := c.get(ctx, "/api/news/article/detail", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// NewsTopicPage 是热门深度专题分页结果（条目不透明，按上游透传）。
type NewsTopicPage struct {
	Items      []map[string]any `json:"items"`
	NextCursor *string          `json:"next_cursor"`
	HasMore    bool             `json:"has_more"`
}

// NewsTopicHotList 查询热门深度专题。
// cursor 首屏留空，后续原样回传 next_cursor；limit 最大 10。
func (c *Client) NewsTopicHotList(ctx context.Context, cursor string, limit int, importantOnly bool) (*NewsTopicPage, error) {
	params := url.Values{}
	if cursor != "" {
		params.Set("cursor", cursor)
	}
	if limit > 0 {
		if limit > 10 {
			limit = 10
		}
		params.Set("limit", strconv.Itoa(limit))
	}
	if importantOnly {
		params.Set("important_only", "true")
	}
	var data NewsTopicPage
	if err := c.get(ctx, "/api/news/topic/hot-list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// StockTimelineItem 是个股分时新闻条目。
type StockTimelineItem struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Source  string `json:"source"`
	JumpURL string `json:"jump_url"`
}

// StockTimelinePage 是个股分时新闻分页结果。
type StockTimelinePage struct {
	Items   []StockTimelineItem `json:"items"`
	Offset  string              `json:"offset"`
	HasMore bool                `json:"has_more"`
}

// NewsStockTimeline 查询个股分时新闻。
// offset 首屏传 "first"，之后原样回传上一页的 Offset，直到 HasMore 为 false。
func (c *Client) NewsStockTimeline(ctx context.Context, thscode, offset string, size int) (*StockTimelinePage, error) {
	if thscode == "" {
		return nil, fmt.Errorf("hithink: thscode 必填")
	}
	if offset == "" {
		offset = "first"
	}
	params := url.Values{"thscode": {thscode}, "offset": {offset}}
	if size > 0 {
		if size > 100 {
			size = 100
		}
		params.Set("size", strconv.Itoa(size))
	}
	var data StockTimelinePage
	if err := c.get(ctx, "/api/news/stock/timeline-list", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// NewsEventQuery 是资讯事件检索参数（零值不传）。
type NewsEventQuery struct {
	Query               string
	SearchParam         string // event_name（默认） / event_summary
	StandardStartTime   string // yyyy-MM-dd
	StandardEndTime     string // yyyy-MM-dd
	EventGradingScore   string // 逗号分隔，如 A,B
	RelatedIndustryCode string
	RelatedConceptCode  string
	Size                int // 1~100
}

// NewsEventsPage 是资讯事件检索结果（事件字段按上游透传）。
type NewsEventsPage struct {
	Total int              `json:"total"`
	Items []map[string]any `json:"items"`
}

// NewsEventsSearch 检索资讯事件库（端内专用）。
func (c *Client) NewsEventsSearch(ctx context.Context, q NewsEventQuery) (*NewsEventsPage, error) {
	params := url.Values{}
	set := func(k, v string) {
		if v != "" {
			params.Set(k, v)
		}
	}
	set("query", q.Query)
	set("search_param", q.SearchParam)
	set("standard_start_time", q.StandardStartTime)
	set("standard_end_time", q.StandardEndTime)
	set("event_grading_score", q.EventGradingScore)
	set("related_industry_code", q.RelatedIndustryCode)
	set("related_concept_code", q.RelatedConceptCode)
	if q.Size > 0 {
		size := q.Size
		if size > 100 {
			size = 100
		}
		params.Set("size", strconv.Itoa(size))
	}
	var data NewsEventsPage
	if err := c.get(ctx, "/api/news/events/search", params, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// NewsFlashRefresh 获取最新已知记录之后的新快讯。
// seq 与 createTimeMS 必须取自同一条最新记录；createTimeMS 须非负且能被 1000 整除。
func (c *Client) NewsFlashRefresh(ctx context.Context, tagID int, seq string, createTimeMS int64) ([]NewsFlash, error) {
	if seq == "" {
		return nil, fmt.Errorf("hithink: seq 必填")
	}
	if createTimeMS < 0 || createTimeMS%1000 != 0 {
		return nil, fmt.Errorf("hithink: create_time_ms 必须为非负且能被 1000 整除")
	}
	params := url.Values{
		"tag_id":         {strconv.Itoa(tagID)},
		"seq":            {seq},
		"create_time_ms": {strconv.FormatInt(createTimeMS, 10)},
	}
	var data struct {
		Items []NewsFlash `json:"items"`
	}
	if err := c.get(ctx, "/api/news/flash/refresh", params, &data); err != nil {
		return nil, err
	}
	return data.Items, nil
}
