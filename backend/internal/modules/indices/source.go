package indices

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
)

// MinuteRow 是分时序列中的一点。Price 为 nil 表示原始数据缺失。
type MinuteRow struct {
	Time  string
	Price *float64
}

// MinuteData 是单个指数的当日分时。
type MinuteData struct {
	Price     *float64
	PrevClose *float64
	Rows      []MinuteRow
}

// KlineRow 是日 K 行；字段为 nil 表示缺失。
type KlineRow struct {
	Date   string
	Open   *float64
	Close  *float64
	High   *float64
	Low    *float64
	Volume *float64
	Amount *float64
}

// Source 是指数行情数据源。
//
// tdx 也可提供指数行情；当前实现使用与原系统一致的腾讯接口，
// 后续可按需增加 tdx 实现并在 Service 中组合降级。
type Source interface {
	Minute(ctx context.Context, symbol string) (*MinuteData, error)
	Kline(ctx context.Context, symbol string, days int) ([]KlineRow, error)
}

const (
	tencentMinuteURL = "https://web.ifzq.gtimg.cn/appstock/app/minute/query"
	tencentKlineURL  = "https://web.ifzq.gtimg.cn/appstock/app/fqkline/get"
)

// TencentSource 通过腾讯行情接口获取指数数据。
type TencentSource struct {
	client    *http.Client
	retries   int
	minuteURL string
	klineURL  string
}

// NewTencentSource 创建腾讯数据源。timeout <= 0 用 20s，retries < 1 用 1 次。
func NewTencentSource(timeout time.Duration, retries int) *TencentSource {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if retries < 1 {
		retries = 1
	}
	return &TencentSource{
		client:    &http.Client{Timeout: timeout},
		retries:   retries,
		minuteURL: tencentMinuteURL,
		klineURL:  tencentKlineURL,
	}
}

// Minute 获取指数当日分时。
func (s *TencentSource) Minute(ctx context.Context, symbol string) (*MinuteData, error) {
	var resp struct {
		Data map[string]struct {
			QT   map[string][]string `json:"qt"`
			Data struct {
				Data []string `json:"data"`
			} `json:"data"`
		} `json:"data"`
	}
	if err := s.getJSON(ctx, s.minuteURL, url.Values{"code": {symbol}}, &resp); err != nil {
		return nil, err
	}
	node, ok := resp.Data[symbol]
	if !ok {
		return nil, fmt.Errorf("腾讯返回空数据")
	}
	out := &MinuteData{}
	if qt := node.QT[symbol]; len(qt) > 4 {
		out.PrevClose = parseFloat(qt[4])
		if len(qt) > 3 {
			out.Price = parseFloat(qt[3])
		}
	}
	for _, line := range node.Data.Data {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		ts := parts[0]
		if len(ts) == 4 {
			ts = ts[:2] + ":" + ts[2:]
		}
		out.Rows = append(out.Rows, MinuteRow{Time: ts, Price: parseFloat(parts[1])})
	}
	if len(out.Rows) == 0 && out.Price == nil {
		return nil, fmt.Errorf("腾讯分时数据为空")
	}
	return out, nil
}

// Kline 获取指数前复权日 K。
func (s *TencentSource) Kline(ctx context.Context, symbol string, days int) ([]KlineRow, error) {
	var resp struct {
		Data map[string]struct {
			Day    [][]any `json:"day"`
			QfqDay [][]any `json:"qfqday"`
		} `json:"data"`
	}
	params := url.Values{"param": {fmt.Sprintf("%s,day,,,%d,qfq", symbol, days)}}
	if err := s.getJSON(ctx, s.klineURL, params, &resp); err != nil {
		return nil, err
	}
	node, ok := resp.Data[symbol]
	if !ok {
		return nil, fmt.Errorf("腾讯返回空数据")
	}
	rows := node.QfqDay
	if len(rows) == 0 {
		rows = node.Day
	}
	out := make([]KlineRow, 0, len(rows))
	for _, row := range rows {
		if len(row) < 6 {
			continue
		}
		out = append(out, KlineRow{
			Date:   strings.ReplaceAll(strVal(row[0]), "-", ""),
			Open:   anyToFloat(row[1]),
			Close:  anyToFloat(row[2]),
			High:   anyToFloat(row[3]),
			Low:    anyToFloat(row[4]),
			Volume: anyToFloat(row[5]),
			Amount: anyToFloat(at(row, 6)),
		})
	}
	return out, nil
}

func (s *TencentSource) getJSON(ctx context.Context, rawURL string, params url.Values, dst any) error {
	var last error
	for i := 0; i < s.retries; i++ {
		err := s.tryGet(ctx, rawURL, params, dst)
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
	return fmt.Errorf("指数行情抓取失败 %s: %w", rawURL, last)
}

func (s *TencentSource) tryGet(ctx context.Context, rawURL string, params url.Values, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL+"?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	marketdata.SetBrowserHeaders(req, "https://web.ifzq.gtimg.cn/")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func parseFloat(s string) *float64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

func anyToFloat(v any) *float64 {
	switch x := v.(type) {
	case float64:
		return &x
	case string:
		return parseFloat(x)
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return nil
		}
		return &f
	default:
		return nil
	}
}

func strVal(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	default:
		return ""
	}
}

func at(row []any, i int) any {
	if i < len(row) {
		return row[i]
	}
	return nil
}

// pct 计算相对昨收的涨跌幅（百分比，保留两位小数）。
func pct(prev, cur *float64) *float64 {
	if prev == nil || cur == nil || *prev == 0 {
		return nil
	}
	v := math.Round((*cur-*prev)/(*prev)*100*100) / 100
	return &v
}
