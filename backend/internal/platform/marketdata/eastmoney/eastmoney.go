// Package eastmoney 实现东方财富行情数据源。
package eastmoney

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/proxypool"
)

const defaultKlineURL = "https://push2his.eastmoney.com/api/qt/stock/kline/get"

const defaultTrendsURL = "https://push2delay.eastmoney.com/api/qt/stock/trends2/get"

// Source 通过 push2his 获取指数日线。
type Source struct {
	client            *http.Client
	klineURL          string
	trendsURL         string
	push2exURL        string
	clistURL          string
	clistPush2URL     string
	fflowMirrorURL    string
	fflowURL          string
	datacenterURL     string
	datacenterDataURL string

	// proxyPool 为实时资金流直连失败后的 socks5 代理池（可为 nil）。
	proxyPool *proxypool.Pool
}

// WithProxyPool 注入 socks5 代理池（仅用于实时资金流直连失败时的降级）。
func (s *Source) WithProxyPool(p *proxypool.Pool) *Source {
	s.proxyPool = p
	return s
}

// New 创建东财数据源。
func New(timeout time.Duration) *Source {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Source{
		client:            &http.Client{Timeout: timeout},
		klineURL:          defaultKlineURL,
		trendsURL:         defaultTrendsURL,
		push2exURL:        push2exBase,
		clistURL:          "https://push2delay.eastmoney.com/api/qt/clist/get",
		clistPush2URL:     "https://push2.eastmoney.com/api/qt/clist/get",
		fflowMirrorURL:    "https://emdatah5.eastmoney.com/dc/ZJLX/getZJLKXData",
		fflowURL:          "http://push2.eastmoney.com/api/qt/stock/fflow/kline/get",
		datacenterURL:     "https://datacenter.eastmoney.com/securities/api/data/get",
		datacenterDataURL: "https://datacenter-web.eastmoney.com/api/data/v1/get",
	}
}

// IndexAmount 返回指定指数某日的成交额（亿元）。// secid 形如 "1.000001"（沪）/ "0.399001"（深）；fields2 末位 f57 是成交额（元）。
func (s *Source) IndexAmount(ctx context.Context, date, secid string) (*float64, error) {
	params := url.Values{
		"secid":   {secid},
		"fields1": {"f1,f2,f3"},
		"fields2": {"f51,f52,f53,f54,f55,f56,f57"},
		"klt":     {"101"},
		"fqt":     {"0"},
		"beg":     {date},
		"end":     {date},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.klineURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("东财行情 HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Data struct {
			Klines []string `json:"klines"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if len(payload.Data.Klines) == 0 {
		return nil, nil
	}
	fields := strings.Split(payload.Data.Klines[0], ",")
	if len(fields) < 7 {
		return nil, nil
	}
	raw, err := strconv.ParseFloat(fields[6], 64)
	if err != nil {
		return nil, nil
	}
	v := raw / 1e8
	if v <= 0 {
		return nil, nil
	}
	return &v, nil
}

// Intraday 获取个股分时（push2delay trends2）。
//
// 注意：原 Python 实现把 trend 当 dict 用 t["f51"] 取值，但接口实际返回
// 逗号分隔字符串；这里按字符串解析（f51..f58：
// 时间,开,现价,高,低,成交量,成交额,均价）。
func (s *Source) Intraday(ctx context.Context, code string) (marketdata.IntradayTrend, error) {
	secid := "0." + code
	if strings.HasPrefix(code, "6") {
		secid = "1." + code
	}
	params := url.Values{
		"secid":   {secid},
		"fields1": {"f1,f2,f3,f7,f8"},
		"fields2": {"f51,f52,f53,f54,f55,f56,f57,f58"},
		"klt":     {"1"},
		"lmt":     {"500"},
		"end":     {"20990101"},
		"iscca":   {"1"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.trendsURL+"?"+params.Encode(), nil)
	if err != nil {
		return marketdata.IntradayTrend{}, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return marketdata.IntradayTrend{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return marketdata.IntradayTrend{}, fmt.Errorf("东财分时 HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Data struct {
			PrePrice *float64 `json:"prePrice"`
			Trend    []string `json:"trend"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return marketdata.IntradayTrend{}, err
	}

	points := make([]marketdata.IntradayPoint, 0, len(payload.Data.Trend))
	for _, line := range payload.Data.Trend {
		f := strings.Split(line, ",")
		if len(f) < 8 {
			continue
		}
		points = append(points, marketdata.IntradayPoint{
			Time:   f[0],
			Open:   numPtr(f[1]),
			Price:  numPtr(f[2]),
			High:   numPtr(f[3]),
			Low:    numPtr(f[4]),
			Volume: numPtr(f[5]),
			Amount: numPtr(f[6]),
			Avg:    numPtr(f[7]),
		})
	}
	if len(points) == 0 {
		return marketdata.IntradayTrend{}, nil
	}
	date := ""
	if t := points[0].Time; len(t) >= 10 {
		date = strings.ReplaceAll(t[:10], "-", "")
	}
	return marketdata.IntradayTrend{Date: date, PrePrice: payload.Data.PrePrice, Points: points}, nil
}

func numPtr(s string) *float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return nil
	}
	return &v
}
