// Package wencai 封装同花顺问财自然语言选股查询（基于 github.com/fireinrain/wencai-go）。
//
// 该模块只负责：参数校验与归一化、结果标准化（列顺序/列元数据）、短时缓存、
// 以及把上游错误映射为统一的 apperr。HTTP 细节与第三方客户端装配分别在
// transport/http/handlers/wencai 与 internal/bootstrap 中完成。
package wencai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	libwencai "github.com/fireinrain/wencai-go/wencai"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

const (
	// MaxQuestionRunes 是问句最大字符数（与前端输入限制保持一致）。
	MaxQuestionRunes = 200
	// DefaultPerPage 是默认每页条数；问财单页上限 100。
	DefaultPerPage = 20
	// MaxPerPage 是允许的最大每页条数（问财服务端硬上限）。
	MaxPerPage = 100
	// cacheTTL 是查询结果缓存时长；行情类问题变化快，只做短时去重。
	cacheTTL = 30 * time.Second
)

// 支持的查询类型（对应问财 secondary_intent）。
var supportedQueryTypes = map[string]string{
	"stock":  "A股",
	"zhishu": "指数",
	"fund":   "基金",
}

// QueryRequest 是问财查询的入参。
type QueryRequest struct {
	Question  string `json:"question"`
	QueryType string `json:"query_type,omitempty"`
	Page      int    `json:"page,omitempty"`
	PerPage   int    `json:"per_page,omitempty"`
	SortKey   string `json:"sort_key,omitempty"`
	SortOrder string `json:"sort_order,omitempty"`
	Refresh   bool   `json:"refresh,omitempty"`
}

// Column 描述结果表的一列，顺序与问财返回的列顺序一致。
type Column struct {
	Key   string `json:"key"`
	Title string `json:"title,omitempty"`
	Unit  string `json:"unit,omitempty"`
	Type  string `json:"type,omitempty"`
	Label string `json:"label,omitempty"`
}

// QueryResult 是 /api/wencai/query 的 data。
type QueryResult struct {
	Question     string           `json:"question"`
	QueryType    string           `json:"query_type"`
	Columns      []Column         `json:"columns"`
	Rows         []map[string]any `json:"rows"`
	RowCount     int64            `json:"row_count"`
	Page         int              `json:"page"`
	PerPage      int              `json:"per_page"`
	PageCount    int              `json:"page_count"`
	PagesFetched int              `json:"pages_fetched"`
	SortKey      string           `json:"sort_key,omitempty"`
	SortOrder    string           `json:"sort_order,omitempty"`
	Cached       bool             `json:"cached"`
	FetchedAt    string           `json:"fetched_at"`
}

// Querier 是 wencai-go 客户端的最小接口，便于单元测试替换。
type Querier interface {
	QueryWithOptions(ctx context.Context, question string, opts libwencai.QueryOptions) (*libwencai.Result, error)
}

// Service 是问财查询业务逻辑。
type Service struct {
	querier Querier
	cache   *cache.Cache
	store   Store
	now     func() time.Time

	// 单实例进程内按订阅串行化手动/定时运行，避免同日记录与选股快照互相覆盖。
	subMu sync.Map // map[int64]*sync.Mutex
}

func (s *Service) lockSubscription(id int64) func() {
	v, _ := s.subMu.LoadOrStore(id, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// NewService 创建服务；q 为 nil 时查询返回 503，c 可为 nil（不缓存）。
func NewService(q Querier, c *cache.Cache) *Service {
	return &Service{querier: q, cache: c, now: time.Now}
}

// WithStore 注入收藏/策略订阅所需的持久化实现；返回自身便于链式装配。
func (s *Service) WithStore(st Store) *Service {
	if s != nil {
		s.store = st
	}
	return s
}

// Query 执行一次问财查询。相同参数在 30 秒内复用缓存（Refresh=true 时强制回源）。
func (s *Service) Query(ctx context.Context, in QueryRequest) (QueryResult, error) {
	if s == nil || s.querier == nil {
		return QueryResult{}, apperr.Unavailable("问财服务未配置：请设置 WENCAI_COOKIE / WENCAI_PROXY_URL 或检查配置")
	}

	req, err := normalizeRequest(in)
	if err != nil {
		return QueryResult{}, err
	}

	key := cache.Key("api", "wencai/query", map[string]any{
		"question": req.Question, "query_type": req.QueryType, "page": req.Page,
		"per_page": req.PerPage, "sort_key": req.SortKey, "sort_order": req.SortOrder,
	})
	if s.cache != nil && !req.Refresh {
		var hit QueryResult
		if s.cache.GetJSON(ctx, key, &hit) && hit.Question != "" {
			hit.Cached = true
			return hit, nil
		}
	}

	libResult, err := s.querier.QueryWithOptions(ctx, req.Question, libwencai.QueryOptions{
		QueryType: req.QueryType,
		Page:      req.Page,
		PerPage:   req.PerPage,
		MaxPages:  1,
		SortKey:   req.SortKey,
		SortOrder: req.SortOrder,
	})
	if err != nil {
		// ErrNoRows 表示问句解析成功但没有命中股票（例如条件互相矛盾），按空结果返回。
		if errors.Is(err, libwencai.ErrNoRows) {
			libResult = &libwencai.Result{}
		} else {
			mapped := mapUpstreamError(err)
			if errors.Is(mapped, context.Canceled) || errors.Is(mapped, context.DeadlineExceeded) {
				return QueryResult{}, mapped
			}
			slog.Default().Warn("问财查询失败", "query_type", req.QueryType, "page", req.Page, "error", err)
			return QueryResult{}, mapped
		}
	}

	out := buildResult(req, libResult, s.now())
	if s.cache != nil {
		s.cache.SetJSON(ctx, key, out, cacheTTL)
	}
	return out, nil
}

// normalizeRequest 校验并归一化入参；返回可直接传给上游/缓存键的结构。
func normalizeRequest(in QueryRequest) (QueryRequest, error) {
	q := strings.TrimSpace(in.Question)
	// 折叠换行/制表符等空白，去掉不可打印控制字符。
	q = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, q)
	q = strings.Join(strings.Fields(q), " ")
	if q == "" {
		return QueryRequest{}, apperr.Validation("请输入选股问句，例如「今日涨停，封单额大于1亿」")
	}
	if utf8.RuneCountInString(q) > MaxQuestionRunes {
		return QueryRequest{}, apperr.Validation(fmt.Sprintf("问句过长，请控制在 %d 字以内", MaxQuestionRunes))
	}
	if stockcode.ContainsBeijingText(q) {
		return QueryRequest{}, apperr.Validation("系统已按规则排除北交所/北证/新三板内容，请移除相关条件后查询")
	}

	qt := strings.ToLower(strings.TrimSpace(in.QueryType))
	if qt == "" {
		qt = "stock"
	}
	if _, ok := supportedQueryTypes[qt]; !ok {
		return QueryRequest{}, apperr.Validation("不支持的查询类型，仅支持 stock（A股）、zhishu（指数）、fund（基金）")
	}

	page := in.Page
	if page <= 0 {
		page = 1
	}
	perPage := in.PerPage
	if perPage <= 0 {
		perPage = DefaultPerPage
	}
	if perPage > MaxPerPage {
		perPage = MaxPerPage
	}

	sortKey := strings.TrimSpace(in.SortKey)
	if utf8.RuneCountInString(sortKey) > 80 {
		sortKey = ""
	}
	sortOrder := ""
	if sortKey != "" {
		switch strings.ToLower(strings.TrimSpace(in.SortOrder)) {
		case "", "desc", "descend", "0", "false":
			sortOrder = "desc"
		case "asc", "ascend", "1", "true":
			sortOrder = "asc"
		default:
			return QueryRequest{}, apperr.Validation("排序方向仅支持 asc 或 desc")
		}
	}

	return QueryRequest{
		Question: q, QueryType: qt, Page: page, PerPage: perPage,
		SortKey: sortKey, SortOrder: sortOrder, Refresh: in.Refresh,
	}, nil
}

func buildResult(req QueryRequest, r *libwencai.Result, now time.Time) QueryResult {
	out := QueryResult{
		Question:  req.Question,
		QueryType: req.QueryType,
		Page:      req.Page,
		PerPage:   req.PerPage,
		Rows:      []map[string]any{},
		SortKey:   req.SortKey,
		SortOrder: req.SortOrder,
		FetchedAt: now.In(timeutil.CN).Format(time.RFC3339),
	}
	if r != nil {
		rows, removed := filterWencaiExcludedRows(r.Rows)
		out.Rows = rows
		out.RowCount = r.RowCount - int64(removed)
		if out.RowCount < 0 {
			out.RowCount = 0
		}
		out.PagesFetched = r.PagesFetched
		out.Columns = extractColumns(r)
	}
	if out.RowCount <= 0 && len(out.Rows) > 0 {
		out.RowCount = int64(len(out.Rows))
	}
	if out.RowCount > 0 && out.PerPage > 0 {
		out.PageCount = int((out.RowCount + int64(out.PerPage) - 1) / int64(out.PerPage))
	}
	if len(out.Columns) == 0 {
		out.Columns = []Column{}
	}
	return out
}

// filterWencaiExcludedRows 过滤北交所/北证/新三板行，并返回被过滤数量。
func filterWencaiExcludedRows(rows []map[string]any) ([]map[string]any, int) {
	out := make([]map[string]any, 0, len(rows))
	removed := 0
	for _, row := range rows {
		code := extractStockCode(row)
		if stockcode.IsExcludedCode(code) || wencaiRowContainsBeijingContent(row) {
			removed++
			continue
		}
		out = append(out, row)
	}
	return out, removed
}

func wencaiRowContainsBeijingContent(row map[string]any) bool {
	for _, key := range []string{"股票代码", "代码", "code", "证券代码", "股票简称", "证券简称", "名称", "简称", "市场", "交易所"} {
		if v, ok := row[key]; ok && stockcode.ContainsBeijingText(valueText(v)) {
			return true
		}
	}
	return false
}

func isExcludedQuestion(question string) bool {
	return stockcode.ContainsBeijingText(question)
}

// extractColumns 按问财组件 data.columns 的顺序还原列；行里出现但元数据缺失的键按名称排序补在最后。
func extractColumns(r *libwencai.Result) []Column {
	seen := make(map[string]struct{})
	var cols []Column
	add := func(key, title, unit, typ, label string) {
		if key == "" {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		cols = append(cols, Column{Key: key, Title: title, Unit: unit, Type: typ, Label: label})
	}

	for _, comp := range r.Components {
		if comp == nil || stringField(comp, "show_type") != "xuangu_tableV1" {
			continue
		}
		data, _ := comp["data"].(map[string]any)
		rawCols, _ := data["columns"].([]any)
		for _, raw := range rawCols {
			m, _ := raw.(map[string]any)
			if m == nil {
				continue
			}
			key := stringField(m, "key")
			title := stringField(m, "index_name")
			if title == "" {
				title = key
			}
			add(key, title, stringField(m, "unit"), stringField(m, "type"), stringField(m, "label"))
		}
	}

	// 行里多出来的键（如 code / market_code 或非表格组件结果）按名称排序补齐，保证列顺序稳定。
	extra := make(map[string]struct{})
	for _, row := range r.Rows {
		for k := range row {
			if _, ok := seen[k]; ok {
				continue
			}
			if _, ok := extra[k]; ok {
				continue
			}
			extra[k] = struct{}{}
		}
	}
	if len(extra) > 0 {
		keys := make([]string, 0, len(extra))
		for k := range extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			add(k, k, "", "", "")
		}
	}
	return cols
}

func stringField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return fmt.Sprintf("%g", t)
	default:
		return fmt.Sprint(t)
	}
}

// mapUpstreamError 把 wencai-go 的错误转换为对外稳定的 apperr；原始错误只进日志。
func mapUpstreamError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	switch {
	case errors.Is(err, libwencai.ErrEmptyQuery):
		return apperr.Validation("请输入选股问句")
	case errors.Is(err, libwencai.ErrAntiBot):
		return apperr.Wrap(err, http.StatusTooManyRequests, http.StatusTooManyRequests,
			"问财拒绝了本次请求（触发访问限制），请稍后重试；如已配置 WENCAI_COOKIE 请确认 Cookie 仍然有效")
	case errors.Is(err, libwencai.ErrNoComponents):
		return apperr.Wrap(err, http.StatusBadGateway, http.StatusBadGateway,
			"问财没有返回可识别的结果，可能问句无法解析或接口已变化")
	}

	var httpErr *libwencai.HTTPError
	if errors.As(err, &httpErr) {
		switch httpErr.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return apperr.Wrap(err, http.StatusTooManyRequests, http.StatusTooManyRequests,
				"问财要求登录或拒绝了请求，请在服务端配置有效的 WENCAI_COOKIE 后重试")
		case http.StatusTooManyRequests:
			return apperr.Wrap(err, http.StatusTooManyRequests, http.StatusTooManyRequests,
				"问财访问过于频繁，请稍后再试")
		default:
			return apperr.Wrap(err, http.StatusBadGateway, http.StatusBadGateway,
				fmt.Sprintf("问财接口暂时不可用（HTTP %d），请稍后重试", httpErr.StatusCode))
		}
	}

	var bizErr *libwencai.BusinessError
	if errors.As(err, &bizErr) {
		msg := strings.TrimSpace(bizErr.Message)
		if msg == "" {
			msg = "问句可能无法被理解"
		}
		if utf8.RuneCountInString(msg) > 120 {
			msg = string([]rune(msg)[:120]) + "…"
		}
		return apperr.Wrap(err, http.StatusUnprocessableEntity, http.StatusUnprocessableEntity,
			"问财无法处理该问句："+msg)
	}

	var respErr *libwencai.ResponseError
	if errors.As(err, &respErr) {
		return apperr.Wrap(err, http.StatusBadGateway, http.StatusBadGateway,
			"问财返回了无法识别的数据，请稍后重试或调整问句")
	}

	return apperr.Wrap(err, http.StatusBadGateway, http.StatusBadGateway, "问财查询失败，请稍后重试")
}
