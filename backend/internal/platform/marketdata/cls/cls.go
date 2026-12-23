// Package cls 实现财联社板块资金快照（东财不可用时的降级源）。
package cls

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
)

const (
	defaultURL       = "https://x-quote.cls.cn/web_quote/plate/plate_list"
	defaultReasonURL = "https://x-quote.cls.cn/quote/index/up_down_analysis"
	clsSign          = "ef1ec7886be706a0b722d7e7bf3c0054"
	reasonSign       = "a6ab28604a6dbe891cdbd7764799eda1"
)

// Source 拉取财联社板块行情。
type Source struct {
	client    *http.Client
	url       string
	reasonURL string
}

// New 创建数据源。
func New(timeout time.Duration) *Source {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Source{
		client:    &http.Client{Timeout: timeout},
		url:       defaultURL,
		reasonURL: defaultReasonURL,
	}
}

// SectorFlow 返回行业+概念板块最新资金快照。
// 只有 main_net/pct/name 有值，其余字段为 nil（与原实现一致）。
func (s *Source) SectorFlow(ctx context.Context) ([]map[string]any, error) {
	out := make([]map[string]any, 0, 128)
	for _, biz := range []string{"industry", "concept"} {
		params := url.Values{
			"app": {"CailianpressWeb"}, "os": {"web"}, "page": {"20"},
			"rever": {"1"}, "sv": {"8.4.6"}, "type": {biz}, "way": {"change"},
			"sign": {clsSign},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"?"+params.Encode(), nil)
		if err != nil {
			return nil, err
		}

		marketdata.SetBrowserHeaders(req, "https://www.cls.cn/")
		resp, err := s.client.Do(req)
		if err != nil {
			return nil, err
		}
		var payload struct {
			Data struct {
				PlateData []map[string]any `json:"plate_data"`
			} `json:"data"`
		}
		dec := json.NewDecoder(resp.Body)
		dec.UseNumber()
		decErr := dec.Decode(&payload)
		resp.Body.Close()
		if decErr != nil {
			continue
		}
		for _, row := range payload.Data.PlateData {
			code := stringOf(row["secu_code"])
			if code == "" {
				continue
			}
			out = append(out, map[string]any{
				"biz": biz, "code": code, "name": stringOf(row["secu_name"]),
				"index_price": nil, "pct": pctOf(row["change"]),
				"main_net":   floatOf(row["main_fund_diff"]),
				"main_ratio": nil, "super_net": nil, "big_net": nil,
				"mid_net": nil, "small_net": nil, "net_5d": nil, "net_10d": nil,
			})
		}
	}
	return out, nil
}

func stringOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if n, ok := v.(json.Number); ok {
		return n.String()
	}
	return ""
}

func floatOf(v any) any {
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

// pctOf 财联社 change 为小数，转成百分数。
func pctOf(v any) any {
	if f, ok := floatOf(v).(float64); ok {
		return f * 100
	}
	return nil
}

// UpReasons 返回当日涨停原因（代码 → 原因）。接口只支持当天数据。
// 上游异常时返回空表（与原实现一致，不影响主池抓取）。
func (s *Source) UpReasons(ctx context.Context) (map[string]string, error) {
	params := url.Values{
		"app": {"CailianpressWeb"}, "os": {"web"}, "rever": {"1"}, "sv": {"8.4.6"},
		"type": {"up_pool"}, "way": {"last_px"}, "sign": {reasonSign},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.reasonURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://www.cls.cn/")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("财联社涨停原因 HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Code int `json:"code"`
		Data []struct {
			SecuCode string `json:"secu_code"`
			UpReason string `json:"up_reason"`
		} `json:"data"`
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return nil, err
	}
	out := make(map[string]string)
	if payload.Code != 200 {
		return out, nil
	}
	for _, it := range payload.Data {
		secu := strings.TrimSpace(it.SecuCode)
		reason := strings.TrimSpace(it.UpReason)
		if secu == "" || reason == "" {
			continue
		}
		code := secu
		if len(secu) >= 6 {
			code = secu[len(secu)-6:]
		}
		if !isDigits(code) {
			continue
		}
		out[code] = reason
	}
	return out, nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
