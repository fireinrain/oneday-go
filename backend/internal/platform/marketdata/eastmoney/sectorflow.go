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
)

const (
	clistUT     = "b2884a393a59ad64002292a3e90d46a5"
	clistFields = "f12,f14,f2,f3,f62,f184,f66,f69,f72,f75,f78,f81,f84,f164,f165,f174,f175"
)

var sectorFS = []struct{ biz, fs string }{
	{"industry", "m:90+t:2+f:!50"},
	{"concept", "m:90+t:3+f:!50"},
}

// SectorFlowSnapshot 拉取行业+概念板块资金流最新快照。
func (s *Source) SectorFlowSnapshot(ctx context.Context) ([]map[string]any, error) {
	base := s.clistURL
	if base == "" {
		base = "https://push2delay.eastmoney.com/api/qt/clist/get"
	}
	out := make([]map[string]any, 0, 256)

	for gi, item := range sectorFS {
		if gi > 0 {
			// 与原实现一致的限频保护。
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Second):
			}
		}
		for page := 1; ; page++ {
			params := url.Values{
				"pn": {strconv.Itoa(page)}, "pz": {"100"}, "po": {"1"}, "np": {"1"},
				"fltt": {"2"}, "invt": {"2"}, "fid": {"f62"}, "ut": {clistUT},
				"fs": {item.fs}, "fields": {clistFields},
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+params.Encode(), nil)
			if err != nil {
				return nil, err
			}
			marketdata.SetBrowserHeaders(req, "https://data.eastmoney.com/")

			resp, err := s.client.Do(req)
			if err != nil {
				return nil, err
			}
			var payload struct {
				Data *struct {
					Diff []map[string]any `json:"diff"`
				} `json:"data"`
			}
			dec := json.NewDecoder(resp.Body)
			dec.UseNumber()
			decErr := dec.Decode(&payload)
			resp.Body.Close()
			if decErr != nil {
				return nil, fmt.Errorf("板块资金非JSON响应: %w", decErr)
			}
			if payload.Data == nil {
				break
			}

			batch := 0
			for _, row := range payload.Data.Diff {
				code := pStr(row["f12"])
				if code == "" {
					continue
				}
				out = append(out, map[string]any{
					"biz": item.biz, "code": code, "name": pStr(row["f14"]),
					"index_price": flOf(row["f2"]), "pct": flOf(row["f3"]),
					"main_net": flOf(row["f62"]), "main_ratio": flOf(row["f184"]),
					"super_net": flOf(row["f66"]), "big_net": flOf(row["f72"]),
					"mid_net": flOf(row["f78"]), "small_net": flOf(row["f84"]),
					"net_5d": flOf(row["f164"]), "net_10d": flOf(row["f174"]),
				})
				batch++
			}
			if batch < 100 || page >= 12 {
				break
			}
		}
	}
	return out, nil
}

// flOf 把东财字段转成 float；"-"、空、非法返回 nil。
func flOf(v any) any {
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

// AmountTop 全市场成交额榜（东财 clist，唯一自带 f100 行业的源）。
func (s *Source) AmountTop(ctx context.Context, limit int) ([]map[string]any, error) {
	pz := limit * 2
	if pz > 100 {
		pz = 100
	}
	params := url.Values{
		"pn": {"1"}, "pz": {strconv.Itoa(pz)}, "po": {"1"}, "np": {"1"},
		"fltt": {"2"}, "invt": {"2"}, "fid": {"f6"}, "ut": {clistUT},
		"fs":     {"m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23"},
		"fields": {"f2,f3,f6,f8,f12,f14,f20,f21,f100"},
	}
	bases := []string{s.clistURL}
	if s.clistPush2URL != "" {
		bases = append(bases, s.clistPush2URL)
	}
	for _, base := range bases {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+params.Encode(), nil)
		if err != nil {
			continue
		}
		marketdata.SetBrowserHeaders(req, "https://quote.eastmoney.com/")
		resp, err := s.client.Do(req)
		if err != nil {
			continue
		}
		var payload struct {
			Data *struct {
				Diff []map[string]any `json:"diff"`
			} `json:"data"`
		}
		dec := json.NewDecoder(resp.Body)
		dec.UseNumber()
		decErr := dec.Decode(&payload)
		resp.Body.Close()
		if decErr != nil || payload.Data == nil {
			continue
		}
		rows := make([]map[string]any, 0, limit)
		for _, x := range payload.Data.Diff {
			code := pStr(x["f12"])
			if code == "" || strings.HasPrefix(code, "4") || strings.HasPrefix(code, "8") || strings.HasPrefix(code, "92") {
				continue
			}
			rows = append(rows, map[string]any{
				"code": code, "name": pStr(x["f14"]),
				"price": flOf(x["f2"]), "pct": flOf(x["f3"]), "amount": flOf(x["f6"]),
				"turnover": flOf(x["f8"]), "total_mv": flOf(x["f20"]),
				"float_mv": flOf(x["f21"]), "industry": pStr(x["f100"]),
			})
			if len(rows) >= limit {
				break
			}
		}
		if len(rows) > 0 {
			return rows, nil
		}
	}
	return nil, nil
}

// RealtimeCapitalFlow 返回大盘实时资金流分时的原始 klines 行。
// 优先 emdatah5 镜像，失败后退 push2 直连；配置了代理池时，直连全部失败后
// 再按 socks5 代理池（cn 节点）降级重试（仅限本数据，与 Python 一致）。
func (s *Source) RealtimeCapitalFlow(ctx context.Context) ([]string, error) {
	params := url.Values{
		"secid": {"1.000001"}, "secid2": {"0.399001"}, "klt": {"1"}, "lmt": {"0"},
		"fields1": {"f1,f2,f3,f7"}, "fields2": {"f51,f52,f53,f54,f55,f56"}, "ut": {clistUT},
	}
	if s.proxyPool != nil {
		data, err := s.proxyPool.FetchCapitalFlow(ctx,
			[]string{s.fflowMirrorURL, s.fflowURL}, params,
			marketdata.BrowserHeaders("https://quote.eastmoney.com/"))
		if err != nil {
			return nil, fmt.Errorf("资金流接口无数据: %w", err)
		}
		list, _ := data["klines"].([]any)
		out := make([]string, 0, len(list))
		for _, x := range list {
			if line, ok := x.(string); ok {
				out = append(out, line)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("资金流接口无数据")
		}
		return out, nil
	}
	for _, base := range []string{s.fflowMirrorURL, s.fflowURL} {
		if base == "" {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+params.Encode(), nil)
		if err != nil {
			continue
		}
		marketdata.SetBrowserHeaders(req, "https://quote.eastmoney.com/")
		resp, err := s.client.Do(req)
		if err != nil {
			continue
		}
		var payload struct {
			Data *struct {
				Klines []string `json:"klines"`
			} `json:"data"`
		}
		decErr := json.NewDecoder(resp.Body).Decode(&payload)
		resp.Body.Close()
		if decErr == nil && payload.Data != nil && len(payload.Data.Klines) > 0 {
			return payload.Data.Klines, nil
		}
	}
	return nil, fmt.Errorf("资金流接口无数据")
}

// CBUniverse 可转债 → 正股映射：东财 clist 优先，空/失败时退 datacenter-web。
// 同花顺兜底无法在 Go 中使用（D-018）。
func (s *Source) CBUniverse(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.cbUniverseClist(ctx)
	if err == nil && len(rows) > 0 {
		return rows, nil
	}
	fallback, ferr := s.CBUniverseFromDatacenter(ctx)
	if ferr != nil {
		return rows, ferr
	}
	return fallback, nil
}

// cbUniverseClist 东财 clist b:MK0354（最多 7 页）。
func (s *Source) cbUniverseClist(ctx context.Context) ([]map[string]any, error) {
	base := s.clistURL
	if base == "" {
		base = "https://push2delay.eastmoney.com/api/qt/clist/get"
	}
	out := make([]map[string]any, 0, 512)
	for page := 1; page <= 7; page++ {
		params := url.Values{
			"pn": {strconv.Itoa(page)}, "pz": {"100"}, "po": {"1"}, "np": {"1"},
			"ut": {"bd1d9ddb04089700cf9c27f6f7426281"}, "fltt": {"2"}, "invt": {"2"},
			"fid": {"f243"}, "fs": {"b:MK0354"},
			"fields": {"f12,f13,f14,f26,f232,f233,f234"},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+params.Encode(), nil)
		if err != nil {
			return out, err
		}
		marketdata.SetBrowserHeaders(req, "https://quote.eastmoney.com/")
		resp, err := s.client.Do(req)
		if err != nil {
			return out, err
		}
		var payload struct {
			Data *struct {
				Total int              `json:"total"`
				Diff  []map[string]any `json:"diff"`
			} `json:"data"`
		}
		dec := json.NewDecoder(resp.Body)
		dec.UseNumber()
		decErr := dec.Decode(&payload)
		resp.Body.Close()
		if decErr != nil {
			return out, decErr
		}
		if payload.Data == nil || len(payload.Data.Diff) == 0 {
			break
		}
		for _, x := range payload.Data.Diff {
			code := pStr(x["f12"])
			stock := pStr(x["f232"])
			if code == "" || stock == "" {
				continue
			}
			market := pInt(x["f13"])
			if market == 0 {
				market = 1
			}
			stockMarket := pInt(x["f233"])
			if stockMarket == 0 {
				stockMarket = 1
			}
			out = append(out, map[string]any{
				"code": code, "name": pStr(x["f14"]), "market": market,
				"stock_code": stock, "stock_name": pStr(x["f234"]),
				"stock_market": stockMarket, "list_date": pStr(x["f26"]),
			})
		}
		if len(out) >= payload.Data.Total {
			break
		}
	}
	return out, nil
}

// CBUniverseFromDatacenter 是可转债列表的第二级来源（东财 datacenter-web，
// 对应 akshare bond_cb_list_em 的 RPT_BOND_CB_LIST）。
func (s *Source) CBUniverseFromDatacenter(ctx context.Context) ([]map[string]any, error) {
	base := s.datacenterDataURL
	if base == "" {
		base = "https://datacenter-web.eastmoney.com/api/data/v1/get"
	}
	out := make([]map[string]any, 0, 512)
	pages := 1
	for page := 1; page <= pages && page <= 20; page++ {
		params := url.Values{
			"sortColumns": {"PUBLIC_START_DATE"}, "sortTypes": {"-1"},
			"pageSize": {"500"}, "pageNumber": {strconv.Itoa(page)},
			"reportName": {"RPT_BOND_CB_LIST"}, "columns": {"ALL"},
			"source": {"WEB"}, "client": {"WEB"},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+params.Encode(), nil)
		if err != nil {
			return out, err
		}
		marketdata.SetBrowserHeaders(req, "https://data.eastmoney.com/")
		resp, err := s.client.Do(req)
		if err != nil {
			return out, err
		}
		var payload struct {
			Result *struct {
				Pages int              `json:"pages"`
				Data  []map[string]any `json:"data"`
			} `json:"result"`
		}
		dec := json.NewDecoder(resp.Body)
		dec.UseNumber()
		decErr := dec.Decode(&payload)
		resp.Body.Close()
		if decErr != nil {
			return out, decErr
		}
		if payload.Result == nil {
			break
		}
		pages = payload.Result.Pages
		for _, x := range payload.Result.Data {
			code := pStr(x["SECURITY_CODE"])
			stock := pStr(x["CONVERT_STOCK_CODE"])
			if !strings.HasPrefix(code, "11") && !strings.HasPrefix(code, "12") {
				continue
			}
			if stock == "" {
				continue
			}
			listed := strings.ToLower(strings.TrimSpace(pStr(x["LISTING_DATE"])))
			switch listed {
			case "", "nat", "nan", "none":
				continue
			}
			// 与原实现一致：无现价或现价 <= 0 的不进观察池。
			price := pNum(x["CURRENT_BOND_PRICE"])
			if price == nil || *price <= 0 {
				continue
			}
			market := 0
			if strings.HasPrefix(code, "11") || strings.HasPrefix(code, "118") {
				market = 1
			}
			stockMarket := 0
			if strings.HasPrefix(stock, "6") {
				stockMarket = 1
			}
			out = append(out, map[string]any{
				"code": code, "name": pStr(x["SECURITY_NAME_ABBR"]), "market": market,
				"stock_code": stock, "stock_name": "", "stock_market": stockMarket,
				"list_date": listed,
			})
		}
	}
	return out, nil
}
