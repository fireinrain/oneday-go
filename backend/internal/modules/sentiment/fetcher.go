// Package sentiment 提供市场情绪指数接口。
//
// 数据来自 AShareHub 公开页内嵌的 sent_idx 日序列（不是付费 API）。
// 日序列一天更新一次，缓存 10 分钟；上游失败时回退上一次成功的缓存并
// 标注 stale，避免整张图变成 502。
package sentiment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
)

// SourceURL 是数据来源页面。
const SourceURL = "https://asharehub.com/zh/market"

// Point 是情绪指数序列中的一个点。
type Point struct {
	Date string  `json:"date"`
	J    float64 `json:"j"`
}

// Fetcher 拉取并解析原始序列。
type Fetcher func(ctx context.Context) ([]Point, error)

var moDataRe = regexp.MustCompile(`(?s)<script\s+id="mo-data"\s+type="application/json"\s*>(.*?)</script>`)

// ParseSentIdx 从公开页 HTML 的 mo-data JSON 中提取 sent_idx。
// 单行字段缺失/非法时跳过；整体为空返回错误。
func ParseSentIdx(html string) ([]Point, error) {
	m := moDataRe.FindStringSubmatch(html)
	if m == nil {
		return nil, errors.New("mo-data script not found")
	}
	var payload struct {
		SentIdx []map[string]any `json:"sent_idx"`
	}
	if err := json.Unmarshal([]byte(m[1]), &payload); err != nil {
		return nil, fmt.Errorf("解析 mo-data: %w", err)
	}
	out := make([]Point, 0, len(payload.SentIdx))
	for _, r := range payload.SentIdx {
		date, ok := r["date"].(string)
		if !ok || date == "" {
			continue
		}
		j, ok := toFloat(r["j"])
		if !ok {
			continue
		}
		out = append(out, Point{Date: date, J: math.Round(j*10) / 10})
	}
	if len(out) == 0 {
		return nil, errors.New("sent_idx empty")
	}
	return out, nil
}

// HTTPFetcher 从 AShareHub 公开页抓取。
type HTTPFetcher struct {
	client *http.Client
	url    string
}

// NewHTTPFetcher 创建抓取器；timeout <= 0 时使用 20s。
func NewHTTPFetcher(timeout time.Duration) *HTTPFetcher {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &HTTPFetcher{client: &http.Client{Timeout: timeout}, url: SourceURL}
}

// Fetch 实现 Fetcher。
func (f *HTTPFetcher) Fetch(ctx context.Context) ([]Point, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return nil, err
	}
	marketdata.SetBrowserHeaders(req, "https://asharehub.com/")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return ParseSentIdx(string(body))
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	default:
		return 0, false
	}
}
