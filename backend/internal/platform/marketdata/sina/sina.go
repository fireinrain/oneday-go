// Package sina 实现新浪行情数据源。
package sina

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
)

const defaultRankURL = "https://vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/Market_Center.getHQNodeData"

// Source 通过新浪全市场排行获取数据。
type Source struct {
	client      *http.Client
	rankURL     string
	calendarURL string
}

// New 创建数据源。
func New(timeout time.Duration) *Source {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Source{
		client:      &http.Client{Timeout: timeout},
		rankURL:     defaultRankURL,
		calendarURL: defaultCalendarURL,
	}
}

// AmountTop 返回全市场成交额降序前 limit 只。
// 单位：amount 元，mktcap/nmc 万元（转成元后输出）。
func (s *Source) AmountTop(ctx context.Context, limit int) ([]map[string]any, error) {
	params := url.Values{
		"page": {"1"}, "num": {strconv.Itoa(limit)}, "sort": {"amount"},
		"asc": {"0"}, "node": {"hs_a"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.rankURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}

	marketdata.SetBrowserHeaders(req, "https://finance.sina.com.cn/")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, nil
	}
	var data []map[string]any
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if err := dec.Decode(&data); err != nil {
		return nil, nil
	}

	rows := make([]map[string]any, 0, len(data))
	for _, x := range data {
		code := strOf(x["code"])
		if code == "" || strings.HasPrefix(code, "4") || strings.HasPrefix(code, "8") || strings.HasPrefix(code, "92") {
			continue
		}
		rows = append(rows, map[string]any{
			"code": code, "name": strOf(x["name"]),
			"price": numOf(x["trade"]), "pct": numOf(x["changepercent"]),
			"amount":   numOf(x["amount"]),
			"total_mv": scaleOf(x["mktcap"], 1e4),
			"float_mv": scaleOf(x["nmc"], 1e4),
			"turnover": numOf(x["turnoverratio"]),
			"industry": "",
		})
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

func strOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func numOf(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return nil
		}
		return f
	case float64:
		return x
	case string:
		f, err := strconv.ParseFloat(x, 64)
		if err != nil {
			return nil
		}
		return f
	default:
		return nil
	}
}

func scaleOf(v any, scale float64) any {
	f, ok := numOf(v).(float64)
	if !ok {
		return nil
	}
	return f * scale
}
