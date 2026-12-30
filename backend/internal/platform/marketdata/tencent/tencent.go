// Package tencent 实现腾讯行情数据源。
package tencent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
)

const defaultQuoteURL = "https://qt.gtimg.cn/q="

const defaultMinuteURL = "https://web.ifzq.gtimg.cn/appstock/app/minute/query"

const defaultCBKlineURL = "https://proxy.finance.qq.com/ifzqgtimg/appstock/app/newfqkline/get"

// Source 通过 qt.gtimg.cn 获取实时行情字段。
type Source struct {
	client     *http.Client
	quoteURL   string
	minuteURL  string
	cbKlineURL string
}

// New 创建腾讯数据源。
func New(timeout time.Duration) *Source {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Source{
		client:     &http.Client{Timeout: timeout},
		quoteURL:   defaultQuoteURL,
		minuteURL:  defaultMinuteURL,
		cbKlineURL: defaultCBKlineURL,
	}
}

// MarketAmount 返回当日两市成交额（亿元）。
//
// 与 Python 实现一致，必须用行情自带时间戳 [30] 双重校验：
//   - 日期必须等于目标交易日（否则补抓历史日会把今天的数据写进历史行）；
//   - 时间必须 >= 15:00（否则盘中会把半天量当全天量）。
//
// 深市使用 sz399106（深证综指，全市场口径）。字段 [37] 单位为万元。
func (s *Source) MarketAmount(ctx context.Context, date string) (marketdata.MarketAmount, error) {
	raw, err := s.rawQuotes(ctx, "sh000001", "sz399106")
	if err != nil {
		return marketdata.MarketAmount{}, err
	}
	out := marketdata.MarketAmount{}
	for _, item := range []struct {
		code string
		dst  **float64
	}{
		{"000001", &out.SH},
		{"399106", &out.SZ},
	} {
		f := raw[item.code]
		if len(f) <= 37 {
			continue
		}
		ts := f[30]
		if len(ts) < 14 || ts[:8] != date || ts[8:] < "150000" {
			continue
		}
		v, err := strconv.ParseFloat(f[37], 64)
		if err != nil || v <= 0 {
			continue
		}
		v /= 1e4 // 万元 → 亿元
		*item.dst = &v
	}
	return out, nil
}

// USQuotes 批量获取美股行情（代码形如 AAPL / BRK.B）。
//
// 美股响应的 f[2] 带交易所后缀（AAPL.OQ），不能像 A 股那样拿 f[2] 当键；
// 这里按请求变量名 `v_usAAPL` 还原为纯 ticker。
func (s *Source) USQuotes(ctx context.Context, tickers ...string) (map[string][]string, error) {
	symbols := make([]string, 0, len(tickers))
	for _, t := range tickers {
		symbols = append(symbols, "us"+t)
	}
	text, err := s.rawQuoteText(ctx, symbols)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(tickers))
	for _, line := range strings.Split(text, ";") {
		key, rest, ok := strings.Cut(line, `="`)
		if !ok {
			continue
		}
		name := strings.TrimPrefix(strings.TrimSpace(key), "v_us")
		if name == strings.TrimSpace(key) {
			continue
		}
		out[name] = strings.Split(strings.TrimRight(rest, `";
`), "~")
	}
	return out, nil
}

// RawBatch 批量获取带市场前缀代码的原始字段（键为响应里的代码字段）。
func (s *Source) RawBatch(ctx context.Context, symbols []string) (map[string][]string, error) {
	return s.rawQuotesBySymbols(ctx, symbols)
}

// rawQuotes 返回 {code: fields}。响应为 GBK 编码，必须先转 UTF-8 再按 ~ 切分。
func (s *Source) rawQuotes(ctx context.Context, codes ...string) (map[string][]string, error) {
	symbols := make([]string, 0, len(codes))
	for _, c := range codes {
		if stockcode.IsExcludedCode(c) {
			continue
		}
		if sym := txSymbol(c); sym != "" {
			symbols = append(symbols, sym)
		}
	}
	return s.rawQuotesBySymbols(ctx, symbols)
}

func (s *Source) rawQuotesBySymbols(ctx context.Context, symbols []string) (map[string][]string, error) {
	filtered := make([]string, 0, len(symbols))
	for _, sym := range symbols {
		lower := strings.ToLower(strings.TrimSpace(sym))
		if lower == "" || strings.HasPrefix(lower, "bj") || strings.Contains(lower, "bse") {
			continue
		}
		filtered = append(filtered, sym)
	}
	if len(filtered) == 0 {
		return map[string][]string{}, nil
	}
	text, err := s.rawQuoteText(ctx, filtered)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string)
	for _, line := range strings.Split(text, ";") {
		if !strings.Contains(line, `="`) {
			continue
		}
		parts := strings.SplitN(line, `="`, 2)
		f := strings.Split(strings.TrimSuffix(parts[1], `"`), "~")
		if len(f) < 33 {
			continue
		}
		out[f[2]] = f
	}
	return out, nil
}

// rawQuoteText 请求腾讯行情并解码为 UTF-8 文本。
func (s *Source) rawQuoteText(ctx context.Context, symbols []string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.quoteURL+strings.Join(symbols, ","), nil)
	if err != nil {
		return "", err
	}

	marketdata.SetBrowserHeaders(req, "https://gu.qq.com/")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return "", fmt.Errorf("腾讯行情 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(body)
	if err != nil {
		return "", fmt.Errorf("腾讯行情 GBK 解码: %w", err)
	}
	return string(decoded), nil
}

// Snapshot 是腾讯批量行情的常用字段；nil 表示原始值为空或非法。
type Snapshot struct {
	Name      string
	Price     *float64
	PrevClose *float64
	Open      *float64
	High      *float64
	Low       *float64
	Change    *float64
	Pct       *float64
	Time      string
	Amount    *float64 // 元
	Turnover  *float64 // %
	FloatMV   *float64 // 元
	TotalMV   *float64 // 元
	PE        *float64 // 市盈率（TTM，字段 39；缺失为 nil）
	PB        *float64 // 市净率（字段 46；缺失为 nil）
}

// Snapshots 批量获取行情快照。
//
// 字段下标与原项目唯一解析点一致：
// [1]名称 [3]现价 [4]昨收 [5]今开 [30]时间戳 [31]涨跌额 [32]涨跌幅
// [33]最高 [34]最低 [37]成交额(万元) [38]换手% [39]PE(TTM) [44]流通市值(亿)
// [45]总市值(亿) [46]PB
func (s *Source) Snapshots(ctx context.Context, codes ...string) (map[string]Snapshot, error) {
	raw, err := s.rawQuotes(ctx, codes...)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Snapshot, len(raw))
	for code, f := range raw {
		if len(f) < 35 || stockcode.IsExcludedCode(code) {
			continue
		}
		out[code] = Snapshot{
			Name:      fieldStr(f, 1),
			Price:     fieldNum(f, 3),
			PrevClose: fieldNum(f, 4),
			Open:      fieldNum(f, 5),
			High:      fieldNum(f, 33),
			Low:       fieldNum(f, 34),
			Change:    fieldNum(f, 31),
			Pct:       fieldNum(f, 32),
			Time:      fieldStr(f, 30),
			Amount:    fieldNumScale(f, 37, 1e4),
			Turnover:  fieldNum(f, 38),
			FloatMV:   fieldNumScale(f, 44, 1e8),
			TotalMV:   fieldNumScale(f, 45, 1e8),
			PE:        fieldNum(f, 39),
			PB:        fieldNum(f, 46),
		}
	}
	return out, nil
}

// Intraday 获取个股当日分时（腾讯 web.ifzq）。
// 返回项格式为 "HHMM price volume amount"。
func (s *Source) Intraday(ctx context.Context, code string) (marketdata.IntradayTrend, error) {
	if stockcode.IsExcludedCode(code) {
		return marketdata.IntradayTrend{}, fmt.Errorf("不支持北交所/北证/新三板股票")
	}
	key := txSymbol(code)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.minuteURL+"?code="+key, nil)
	if err != nil {
		return marketdata.IntradayTrend{}, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return marketdata.IntradayTrend{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return marketdata.IntradayTrend{}, fmt.Errorf("腾讯分时 HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Data map[string]struct {
			Data struct {
				Date string   `json:"date"`
				Data []string `json:"data"`
			} `json:"data"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return marketdata.IntradayTrend{}, err
	}
	node := payload.Data[key]

	points := make([]marketdata.IntradayPoint, 0, len(node.Data.Data))
	for _, item := range node.Data.Data {
		parts := strings.Fields(item)
		if len(parts) < 3 {
			continue
		}
		price, err := strconv.ParseFloat(parts[1], 64)
		if err != nil {
			return marketdata.IntradayTrend{}, fmt.Errorf("腾讯分时价格 %q: %w", parts[1], err)
		}
		volume, err := strconv.ParseFloat(parts[2], 64)
		if err != nil {
			return marketdata.IntradayTrend{}, fmt.Errorf("腾讯分时成交量 %q: %w", parts[2], err)
		}
		pt := marketdata.IntradayPoint{
			Time: parts[0], Open: &price, Price: &price, Volume: &volume,
		}
		if len(parts) > 3 {
			if amount, err := strconv.ParseFloat(parts[3], 64); err == nil {
				pt.Amount = &amount
			}
		}
		points = append(points, pt)
	}
	if len(points) == 0 {
		return marketdata.IntradayTrend{}, nil
	}

	date := node.Data.Date
	if date == "" {
		date = points[0].Time
	}
	// 原实现用首个分钟价作为 pre_price（不是昨收）。
	return marketdata.IntradayTrend{Date: date, PrePrice: points[0].Price, Points: points}, nil
}

func fieldStr(f []string, i int) string {
	if i >= len(f) {
		return ""
	}
	return f[i]
}

func fieldNum(f []string, i int) *float64 {
	return fieldNumScale(f, i, 1)
}

func fieldNumScale(f []string, i int, scale float64) *float64 {
	if i >= len(f) {
		return nil
	}
	v := strings.TrimSpace(f[i])
	if v == "" || v == "-" {
		return nil
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return nil
	}
	n *= scale
	return &n
}

// txSymbol 把 6 位代码映射为腾讯市场前缀（与原项目一致）：
// 6/9/11 → 沪，0/3/12 → 深，4/8 → 北，其余 → 沪。
func txSymbol(code string) string {
	if stockcode.IsExcludedCode(code) {
		return ""
	}
	switch {
	case strings.HasPrefix(code, "6"), strings.HasPrefix(code, "9"), strings.HasPrefix(code, "11"):
		return "sh" + code
	case strings.HasPrefix(code, "0"), strings.HasPrefix(code, "3"), strings.HasPrefix(code, "12"):
		return "sz" + code
	default:
		return "sh" + code
	}
}

// CBKline 可转债日 K（腾讯 newfqkline，一次 640 根）。
// 返回 date/close/volume(手)/amount(元)/pct。
func (s *Source) CBKline(ctx context.Context, symbol, beg string) ([]map[string]any, error) {
	if strings.Contains(strings.ToLower(symbol), "bj") {
		return nil, fmt.Errorf("不支持北交所/北证/新三板标的")
	}
	if len(beg) != 8 {
		return nil, fmt.Errorf("起始日期须为 YYYYMMDD")
	}
	year := beg[:4]
	params := url.Values{
		"_var":  {"kline_day" + year},
		"param": {fmt.Sprintf("%s,day,%s-01-01,%d-12-31,640,", symbol, year, atoiYear(year)+1)},
		"r":     {"0.8205512681390605"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cbKlineURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	marketdata.SetBrowserHeaders(req, "https://gu.qq.com/")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("腾讯可转债日K HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	text := string(body)
	idx := strings.Index(text, "={")
	if idx < 0 {
		return nil, fmt.Errorf("腾讯可转债日K响应格式异常")
	}
	var payload struct {
		Data map[string]struct {
			Day [][]any `json:"day"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(text[idx+1:]), &payload); err != nil {
		return nil, err
	}
	node := payload.Data[symbol]
	out := make([]map[string]any, 0, len(node.Day))
	for _, item := range node.Day {
		if len(item) < 9 {
			continue
		}
		date := strings.ReplaceAll(strAny(item[0]), "-", "")
		if date[:4] < beg[:4] {
			continue
		}
		amountWan := numAny(item[8])
		var amount any
		if amountWan != nil {
			amount = *amountWan * 1e4
		}
		out = append(out, map[string]any{
			"date": date, "close": optNumPtr(numAny(item[2])),
			"volume": optNumPtr(numAny(item[5])), "amount": amount,
		})
	}
	for i := 1; i < len(out); i++ {
		prev, _ := out[i-1]["close"].(float64)
		cur, _ := out[i]["close"].(float64)
		if prev > 0 && cur > 0 {
			out[i]["pct"] = numutil.Round((cur/prev-1)*100, 2)
		} else {
			out[i]["pct"] = nil
		}
	}
	if len(out) > 0 {
		out[0]["pct"] = nil
	}
	filtered := out[:0]
	for _, x := range out {
		if x["date"].(string) >= beg {
			filtered = append(filtered, x)
		}
	}
	return filtered, nil
}

func strAny(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func numAny(v any) *float64 {
	switch x := v.(type) {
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

func atoiYear(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func optNumPtr(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}
