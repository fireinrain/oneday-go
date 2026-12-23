// Package exchange 实现交易所官方成交额（上交所 / 深交所）。
//
// 对应 akshare 的 stock_sse_deal_daily 与 stock_szse_summary：
// - 上交所：query.sse.com.cn 的 JSON，取「股票」汇总行的 TRADE_AMT（亿元）；
// - 深交所：ShowReport 的 xlsx，取「证券类别=股票」行的成交金额(元) ÷ 1e8。
package exchange

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
)

const (
	defaultSSEURL  = "https://query.sse.com.cn/commonQuery.do"
	defaultSZSEURL = "http://www.szse.cn/api/report/ShowReport"
)

// Source 访问交易所接口。
type Source struct {
	client  *http.Client
	sseURL  string
	szseURL string
}

// New 创建数据源。
func New(timeout time.Duration) *Source {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Source{
		client:  &http.Client{Timeout: timeout},
		sseURL:  defaultSSEURL,
		szseURL: defaultSZSEURL,
	}
}

// SSEAmount 返回上交所股票成交额（亿元）。
func (s *Source) SSEAmount(ctx context.Context, date string) (*float64, error) {
	if len(date) != 8 {
		return nil, fmt.Errorf("日期须为 YYYYMMDD")
	}
	params := url.Values{
		"sqlId":        {"COMMON_SSE_SJ_GPSJ_CJGK_MRGK_C"},
		"PRODUCT_CODE": {"01,02,03,11,17"},
		"type":         {"inParams"},
		"SEARCH_DATE":  {date[:4] + "-" + date[4:6] + "-" + date[6:]},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.sseURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	marketdata.SetBrowserHeaders(req, "https://www.sse.com.cn/")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("上交所 HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Result []struct {
			ProductCode string `json:"PRODUCT_CODE"`
			TradeAmt    string `json:"TRADE_AMT"`
		} `json:"result"`
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return nil, err
	}
	if len(payload.Result) == 0 {
		return nil, nil
	}
	// 原实现取「股票」列，即产品列表的最后一列；优先认 PRODUCT_CODE=17。
	chosen := payload.Result[len(payload.Result)-1]
	for _, r := range payload.Result {
		if r.ProductCode == "17" {
			chosen = r
			break
		}
	}
	v, err := strconv.ParseFloat(chosen.TradeAmt, 64)
	if err != nil || v <= 0 {
		return nil, nil
	}
	return &v, nil
}

// SZSEAmount 返回深交所股票成交额（亿元）。
func (s *Source) SZSEAmount(ctx context.Context, date string) (*float64, error) {
	if len(date) != 8 {
		return nil, fmt.Errorf("日期须为 YYYYMMDD")
	}
	params := url.Values{
		"SHOWTYPE":     {"xlsx"},
		"CATALOGID":    {"1803_sczm"},
		"TABKEY":       {"tab1"},
		"txtQueryDate": {date[:4] + "-" + date[4:6] + "-" + date[6:]},
		"random":       {"0.39339437497296137"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.szseURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	marketdata.SetBrowserHeaders(req, "https://www.szse.cn/market/overview/index.html")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("深交所 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	rows, err := ReadXLSXRows(body)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}

	header := rows[0]
	colCategory, colAmount := -1, -1
	for i, h := range header {
		h = strings.TrimSpace(h)
		if h == "证券类别" {
			colCategory = i
		}
		if strings.HasPrefix(h, "成交金额") {
			colAmount = i
		}
	}
	if colCategory < 0 || colAmount < 0 {
		return nil, fmt.Errorf("深交所表格缺列（证券类别/成交金额）")
	}
	for _, row := range rows[1:] {
		if colCategory >= len(row) || colAmount >= len(row) {
			continue
		}
		if strings.TrimSpace(row[colCategory]) != "股票" {
			continue
		}
		raw := strings.ReplaceAll(strings.TrimSpace(row[colAmount]), ",", "")
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, nil
		}
		yi := v / 1e8
		return &yi, nil
	}
	return nil, nil
}

// ReadXLSXRows 解析 xlsx 的第一个工作表为二维字符串表。
// 支持 inlineStr 与 sharedStrings 两种常见单元格。
func ReadXLSXRows(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	read := func(name string) ([]byte, bool) {
		for _, f := range zr.File {
			if f.Name == name {
				rc, err := f.Open()
				if err != nil {
					return nil, false
				}
				defer rc.Close()
				b, err := io.ReadAll(rc)
				if err != nil {
					return nil, false
				}
				return b, true
			}
		}
		return nil, false
	}

	shared := make([]string, 0)
	if raw, ok := read("xl/sharedStrings.xml"); ok {
		var sst struct {
			SI []struct {
				T  string `xml:"t"`
				Rs []struct {
					T string `xml:"t"`
				} `xml:"r"`
			} `xml:"si"`
		}
		if err := xml.Unmarshal(raw, &sst); err == nil {
			for _, si := range sst.SI {
				var b strings.Builder
				b.WriteString(si.T)
				for _, r := range si.Rs {
					b.WriteString(r.T)
				}
				shared = append(shared, b.String())
			}
		}
	}

	sheetRaw, ok := read("xl/worksheets/sheet1.xml")
	if !ok {
		return nil, fmt.Errorf("xlsx 缺少 sheet1.xml")
	}
	var sheet struct {
		Rows []struct {
			Cells []struct {
				R  string `xml:"r,attr"`
				T  string `xml:"t,attr"`
				V  string `xml:"v"`
				IS struct {
					T string `xml:"t"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(sheetRaw, &sheet); err != nil {
		return nil, err
	}

	out := make([][]string, 0, len(sheet.Rows))
	for _, row := range sheet.Rows {
		cells := make([]string, 0, len(row.Cells))
		for _, c := range row.Cells {
			idx := columnIndex(c.R)
			for len(cells) <= idx {
				cells = append(cells, "")
			}
			switch c.T {
			case "inlineStr":
				cells[idx] = c.IS.T
			case "s":
				n, err := strconv.Atoi(c.V)
				if err == nil && n >= 0 && n < len(shared) {
					cells[idx] = shared[n]
				}
			default:
				cells[idx] = c.V
			}
		}
		out = append(out, cells)
	}
	return out, nil
}

// columnIndex 把 "C12" 转成 0 基列号。
func columnIndex(ref string) int {
	n := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		n = n*26 + int(r-'A'+1)
	}
	return n - 1
}
