package hotrank

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// 三平台抓取地址（测试可覆盖）。
const (
	defaultTHSURL  = "https://dq.10jqka.com.cn/fuyao/hot_list_data/out/hot_list/v1/stock"
	defaultDFCFURL = "https://emappdata.eastmoney.com/stockrank/getAllCurrentList"
	defaultTGBURL  = "https://www.tgb.cn/new/nrnt/getNoticeStock"
)

// RankRow 是统一的榜单行。
type RankRow struct {
	Rank       int
	Code       string
	Name       string
	Rate       *string
	Pct        *float64
	RankChg    int
	HotRankChg *int
	Price      *float64
}

// Map 转为展示/落库用的字段映射。
func (r RankRow) Map() map[string]any {
	return map[string]any{
		"rank":         r.Rank,
		"code":         r.Code,
		"name":         r.Name,
		"rate":         r.Rate,
		"pct":          r.Pct,
		"rank_chg":     r.RankChg,
		"hot_rank_chg": r.HotRankChg,
		"price":        r.Price,
	}
}

// Quote 是补全行情所需的字段。
type Quote struct {
	Name  string
	Price *float64
	Pct   *float64
}

// QuoteProvider 批量获取行情（腾讯源的适配器在路由层注入）。
type QuoteProvider func(ctx context.Context, codes []string) (map[string]Quote, error)

// tgbTimeoutCap 是 TGB 单次请求的超时上限。
//
// TGB 最慢且最容易抽风，用更短的超时避免它拖垮整个实时榜单。
const tgbTimeoutCap = 8 * time.Second

// Fetcher 抓取三平台热榜。
type Fetcher struct {
	client  *http.Client
	retries int
	quotes  QuoteProvider
	log     *slog.Logger

	// tgbClient 用更短超时抓 TGB（避免单平台拖垮整体）。
	tgbClient *http.Client
	tgbRetry  int

	thsURL  string
	dfcfURL string
	tgbURL  string
}

// NewFetcher 创建抓取器。timeout<=0 用 20s，retries<1 用 1。
func NewFetcher(timeout time.Duration, retries int, quotes QuoteProvider, log *slog.Logger) *Fetcher {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if retries < 1 {
		retries = 1
	}
	if log == nil {
		log = slog.Default()
	}
	tgbTimeout := timeout
	if tgbTimeout > tgbTimeoutCap {
		tgbTimeout = tgbTimeoutCap
	}
	tgbRetry := retries
	if tgbRetry > 1 {
		tgbRetry = 1
	}
	return &Fetcher{
		client:    &http.Client{Timeout: timeout},
		retries:   retries,
		quotes:    quotes,
		log:       log,
		tgbClient: &http.Client{Timeout: tgbTimeout},
		tgbRetry:  tgbRetry,
		thsURL:    defaultTHSURL,
		dfcfURL:   defaultDFCFURL,
		tgbURL:    defaultTGBURL,
	}
}

// All 抓取三平台。某平台失败返回 nil，不影响其他平台；成功后统一补行情。
//
// 三平台互不依赖，并发抓取以把总耗时从“串行累加”压到“最慢的那个”。
func (f *Fetcher) All(ctx context.Context, limit int) map[string][]RankRow {
	srcs := []struct {
		name string
		fn   func(context.Context, int) ([]RankRow, error)
	}{
		{SourceTHS, f.THS},
		{SourceDFCF, f.DFCF},
		{SourceTGB, f.TGB},
	}

	var mu sync.Mutex
	out := make(map[string][]RankRow, len(srcs))
	var wg sync.WaitGroup
	for _, src := range srcs {
		wg.Add(1)
		go func(name string, fn func(context.Context, int) ([]RankRow, error)) {
			defer wg.Done()
			rows, err := fn(ctx, limit)
			if err != nil {
				f.log.Warn("热榜抓取失败", "source", name, "error", err)
				mu.Lock()
				out[name] = nil
				mu.Unlock()
				return
			}
			enriched := f.enrich(ctx, rows)
			mu.Lock()
			out[name] = enriched
			mu.Unlock()
		}(src.name, src.fn)
	}
	wg.Wait()
	return out
}

// THS 抓取同花顺热股榜。
func (f *Fetcher) THS(ctx context.Context, limit int) ([]RankRow, error) {
	params := url.Values{"list_type": {"normal"}, "stock_type": {"a"}, "type": {"hour"}}
	var resp struct {
		Data struct {
			StockList []map[string]any `json:"stock_list"`
		} `json:"data"`
	}
	if err := f.getJSON(ctx, http.MethodGet, f.thsURL, params, nil, &resp); err != nil {
		return nil, err
	}

	out := make([]RankRow, 0, limit)
	for _, item := range resp.Data.StockList {
		if len(out) >= limit {
			break
		}
		code := strings.TrimSpace(asString(item["code"]))
		if code == "" || stockcode.IsExcludedCode(code) {
			continue
		}
		rank := asInt(item["order"])
		if rank == 0 {
			rank = asInt(item["display_order"])
		}
		if rank == 0 {
			rank = len(out) + 1
		}
		chg := asInt(item["hot_rank_chg"])
		out = append(out, RankRow{
			Rank:       rank,
			Code:       code,
			Name:       strings.TrimSpace(asString(item["name"])),
			Rate:       pyStr(item["rate"]),
			Pct:        asFloatPtr(item["rise_and_fall"]),
			RankChg:    chg,
			HotRankChg: &chg,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("同花顺热榜无数据")
	}
	return out, nil
}

// DFCF 抓取东方财富人气榜。
func (f *Fetcher) DFCF(ctx context.Context, limit int) ([]RankRow, error) {
	body := map[string]any{
		"appId":      "appId01",
		"globalId":   "786e4c21-70dc-435a-93bb-38",
		"marketType": "",
		"pageNo":     1,
		"pageSize":   100,
	}
	var resp struct {
		Data []map[string]any `json:"data"`
	}
	if err := f.getJSON(ctx, http.MethodPost, f.dfcfURL, nil, body, &resp); err != nil {
		return nil, err
	}

	out := make([]RankRow, 0, limit)
	for _, item := range resp.Data {
		if len(out) >= limit {
			break
		}
		sc := strings.ToUpper(strings.TrimSpace(asString(item["sc"])))
		if len(sc) < 8 {
			continue
		}
		code := sc[len(sc)-6:]
		if stockcode.IsExcludedCode(sc) || stockcode.IsExcludedCode(code) {
			continue
		}
		rc := asInt(item["rc"])
		if rc == 0 {
			rc = asInt(item["hisRc"])
		}
		out = append(out, RankRow{
			Rank:    asInt(item["rk"]),
			Code:    code,
			RankChg: rc,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("东方财富人气榜无数据")
	}
	return out, nil
}

var tgbSymbolRe = regexp.MustCompile(`([A-Za-z]{2})(\d{6})`)

func tgbSymbolToCode(symbol string) string {
	up := strings.ToUpper(symbol)
	if m := tgbSymbolRe.FindStringSubmatch(up); m != nil {
		return m[2]
	}
	if len(symbol) > 6 {
		return symbol[len(symbol)-6:]
	}
	return symbol
}

// TGB 抓取淘股吧人气榜。
func (f *Fetcher) TGB(ctx context.Context, limit int) ([]RankRow, error) {
	type tgbResp struct {
		Status       bool             `json:"status"`
		DTO          []map[string]any `json:"dto"`
		ErrorMessage string           `json:"errorMessage"`
	}
	var (
		data *tgbResp
		last error
	)
	for i := 0; i < f.tgbRetry; i++ {
		var resp tgbResp
		err := f.attempt(ctx, f.tgbClient, http.MethodGet, f.tgbURL, url.Values{"type": {"H"}}, nil, &resp,
			"https://www.tgb.cn/new/nrnt/toPopularityBoard?type=SP")
		if err == nil && resp.Status && len(resp.DTO) > 0 {
			data = &resp
			break
		}
		if err != nil {
			last = err
		} else {
			last = fmt.Errorf("接口返回异常: %s", resp.ErrorMessage)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(i+1) * time.Second):
		}
	}
	if data == nil {
		return nil, fmt.Errorf("淘股吧热榜抓取失败: %w", last)
	}

	out := make([]RankRow, 0, limit)
	for _, it := range data.DTO {
		rawCode := asString(it["fullCode"])
		code := tgbSymbolToCode(rawCode)
		if code == "" || stockcode.IsExcludedCode(rawCode) || stockcode.IsExcludedCode(code) {
			continue
		}
		name := strings.TrimSpace(asString(it["stockName"]))
		if name == "" {
			continue
		}
		rank := asInt(it["ranking"])
		if rank == 0 {
			rank = len(out) + 1
		}
		rate := pyStr(it["popularValue"])
		if rate == nil {
			zero := "0"
			rate = &zero
		}
		hot := asInt(it["continuenum"])
		out = append(out, RankRow{
			Rank: rank, Code: code, Name: name, Rate: rate, HotRankChg: &hot,
		})
		if len(out) >= limit {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("淘股吧热榜无数据")
	}
	return out, nil
}

// enrich 用行情补齐现价；缺失的涨跌幅与名称也一并补全。
func (f *Fetcher) enrich(ctx context.Context, rows []RankRow) []RankRow {
	if f.quotes == nil || len(rows) == 0 {
		return rows
	}
	// 过滤北交所/新三板后再补行情。
	clean := rows[:0]
	for _, r := range rows {
		if !stockcode.IsExcludedCode(r.Code) {
			clean = append(clean, r)
		}
	}
	rows = clean
	codes := make([]string, 0, len(rows))
	for _, r := range rows {
		codes = append(codes, r.Code)
	}
	quotes, err := f.quotes(ctx, codes)
	if err != nil {
		return rows
	}
	for i := range rows {
		q, ok := quotes[rows[i].Code]
		if !ok {
			continue
		}
		if rows[i].Price == nil {
			rows[i].Price = q.Price
		}
		if rows[i].Pct == nil {
			rows[i].Pct = q.Pct
		}
		if rows[i].Name == "" && q.Name != "" {
			rows[i].Name = q.Name
		}
	}
	return rows
}

func (f *Fetcher) getJSON(ctx context.Context, method, rawURL string, params url.Values, body any, dst any) error {
	return f.doJSON(ctx, f.client, f.retries, method, rawURL, params, body, dst)
}

// doJSON 用指定 client 与重试次数发起请求。
func (f *Fetcher) doJSON(ctx context.Context, client *http.Client, retries int, method, rawURL string, params url.Values, body any, dst any) error {
	if retries < 1 {
		retries = 1
	}
	var last error
	for i := 0; i < retries; i++ {
		err := f.attempt(ctx, client, method, rawURL, params, body, dst, "")
		if err == nil {
			return nil
		}
		last = err
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(i+1) * time.Second):
		}
	}
	return fmt.Errorf("热榜抓取失败 %s: %w", rawURL, last)
}

func (f *Fetcher) attempt(ctx context.Context, client *http.Client, method, rawURL string, params url.Values, body any, dst any, referer string) error {
	var bodyReader io.Reader
	if method == http.MethodPost {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = strings.NewReader(string(raw))
	} else if params != nil {
		rawURL += "?" + params.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", marketdata.BrowserUA)
	if referer == "" {
		referer = "https://www.taoguba.com.cn/"
	}
	req.Header.Set("Referer", referer)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber() // 保留原始数字文本，复刻 Python 的 int/float 区分
	return dec.Decode(dst)
}

// ---- 动态 JSON 值转换 ----

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	default:
		return ""
	}
}

func asInt(v any) int {
	switch x := v.(type) {
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	default:
		return 0
	}
}

func asFloatPtr(v any) *float64 {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return nil
		}
		return &f
	case float64:
		return &x
	case string:
		f, err := strconv.ParseFloat(x, 64)
		if err != nil {
			return nil
		}
		return &f
	default:
		return nil
	}
}

// pyStr 复刻 Python 的 str(v)（None → nil）。
func pyStr(v any) *string {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		return &x
	case json.Number:
		s := x.String()
		return &s
	case float64:
		s := strconv.FormatFloat(x, 'f', -1, 64)
		return &s
	case bool:
		s := strconv.FormatBool(x)
		return &s
	default:
		s := fmt.Sprint(x)
		return &s
	}
}
