// Package live 迁移「盘面动态」接口。
//
// 已迁移：/api/live/changes（东财盘口异动）、/yesterday-zt/stats、
// /yesterday-zt/detail（落库数据）。
// /ths/* 使用同花顺官方 hithink（未配置 API Key 时返回 503）。
package live

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/marketclock"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
)

const (
	defaultChangesURL   = "https://push2ex.eastmoney.com/getAllStockChanges"
	defaultYesterdayURL = "https://push2ex.eastmoney.com/getYesterdayZTPool"
	defaultTelegraphURL = "https://api3.cls.cn/v1/roll/get_roll_list"
	userAgent           = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
)

// ChangeTypeMap 是东财异动类型。
var ChangeTypeMap = map[string]string{
	"8201": "火箭发射", "8202": "快速反弹", "8203": "加速下跌", "8204": "高台跳水",
	"8193": "大笔买入", "8194": "大笔卖出", "8205": "封涨停板", "8206": "封跌停板",
	"8207": "打开跌停板", "8208": "打开涨停板", "64": "有大买盘", "128": "有大卖盘",
	"8209": "竞价上涨", "8210": "竞价下跌", "8211": "高开5日线", "8212": "低开5日线",
	"8213": "向上缺口", "8214": "向下缺口", "8215": "60日新高", "8216": "60日新低",
	"8217": "60日大幅上涨", "8218": "60日大幅下跌",
}

// MarketStatus 返回 open / lunch / closed（东八区）。
func MarketStatus(now time.Time) string {
	return marketclock.Status(now)
}

// ChangeItem 是一条盘口异动。
type ChangeItem struct {
	Code  string   `json:"code"`
	Name  string   `json:"name"`
	Time  string   `json:"time"`
	Pct   *float64 `json:"pct"`
	Times int      `json:"times"`
}

// ChangesResult 是 /changes 的 data。
type ChangesResult struct {
	Type     string       `json:"type"`
	TypeName string       `json:"type_name"`
	Items    []ChangeItem `json:"items"`
	Total    int          `json:"total"`
	N        string       `json:"n,omitempty"`
}

// ChangesSource 抓取东财盘口异动。
type ChangesSource struct {
	client  *http.Client
	url     string
	retries int
	log     *slog.Logger
}

// NewChangesSource 创建数据源。
func NewChangesSource(timeout time.Duration, retries int, log *slog.Logger) *ChangesSource {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if retries < 1 {
		retries = 1
	}
	if log == nil {
		log = slog.Default()
	}
	return &ChangesSource{client: &http.Client{Timeout: timeout}, url: defaultChangesURL, retries: retries, log: log}
}

// Fetch 返回按时间倒序的异动列表。
func (s *ChangesSource) Fetch(ctx context.Context, changeType string, filterST bool, limit int) (ChangesResult, error) {
	typeName, ok := ChangeTypeMap[changeType]
	if !ok {
		return ChangesResult{}, fmt.Errorf("不支持的异动类型: %s", changeType)
	}

	params := url.Values{
		"type":      {changeType},
		"ut":        {"7eea3edcaed734bea9cbfc24409ed989"},
		"pageindex": {"0"},
		"pagesize":  {"10000"},
		"dpt":       {"wzchanges"},
	}
	var payload struct {
		RC   int `json:"rc"`
		Data struct {
			AllStock []map[string]any `json:"allstock"`
		} `json:"data"`
	}
	if err := s.getJSON(ctx, s.url+"?"+params.Encode(), &payload); err != nil {
		return ChangesResult{}, err
	}
	if payload.RC != 0 {
		return ChangesResult{}, fmt.Errorf("东财异动接口异常 rc=%d", payload.RC)
	}

	items := make([]ChangeItem, 0, len(payload.Data.AllStock))
	for _, it := range payload.Data.AllStock {
		code := asString(it["c"])
		name := asString(it["n"])
		if stockcode.IsExcludedCode(code) {
			continue
		}
		if filterST {
			if strings.HasPrefix(code, "9") {
				continue
			}
			if strings.HasPrefix(name, "ST") || strings.HasPrefix(name, "*ST") {
				continue
			}
		}
		tm := asString(it["tm"])
		if len(tm) == 5 {
			tm = "0" + tm
		}
		items = append(items, ChangeItem{
			Code: code,
			Name: name,
			Time: tm,
			Pct:  changesPct(it["i"]),
		})
	}

	sort.SliceStable(items, func(i, j int) bool { return items[i].Time > items[j].Time })

	// times = 同一只股票当日第几次出现（在 limit 截断之前计算）。
	perCode := make(map[string]int)
	for _, it := range items {
		perCode[it.Code]++
	}
	seen := make(map[string]int)
	for i := range items {
		seen[items[i].Code]++
		items[i].Times = perCode[items[i].Code] - seen[items[i].Code] + 1
	}

	total := len(items)
	if limit < total {
		items = items[:limit]
	}
	return ChangesResult{Type: changeType, TypeName: typeName, Items: items, Total: total}, nil
}

func (s *ChangesSource) getJSON(ctx context.Context, rawURL string, dst any) error {
	return fetchJSON(ctx, s.client, rawURL, userAgent, "https://quote.eastmoney.com/", "", s.retries, dst)
}

// fetchJSON 执行带重试的 GET JSON 请求。
// ua/referer 为空则不设置；host 非空时覆盖 Host 头（部分接口要求固定 Host）。
func fetchJSON(ctx context.Context, client *http.Client, rawURL, ua, referer, host string, retries int, dst any) error {
	if retries < 1 {
		retries = 1
	}
	var last error
	for i := 0; i < retries; i++ {
		err := func() error {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
			if err != nil {
				return err
			}
			_ = ua // 统一使用 Chrome UA
			marketdata.SetBrowserHeaders(req, referer)
			if host != "" {
				req.Host = host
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
			dec.UseNumber()
			return dec.Decode(dst)
		}()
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
	return fmt.Errorf("请求失败 %s: %w", rawURL, last)
}

// changesPct 解析东财 i 字段 "涨幅(小数),现价,..." → 百分比。
func changesPct(raw any) *float64 {
	if raw == nil {
		return nil
	}
	head := strings.Split(asString(raw), ",")[0]
	v, err := strconv.ParseFloat(head, 64)
	if err != nil {
		return nil
	}
	p := round2(v * 100)
	return &p
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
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

// round2 复刻 Python round(x, 2)。
func round2(v float64) float64 {
	return numutil.Round(v, 2)
}
