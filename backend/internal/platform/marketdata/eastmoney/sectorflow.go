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

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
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
// 优先 emdatah5 镜像，失败后退 push2 直连（代理链未迁移）。
func (s *Source) RealtimeCapitalFlow(ctx context.Context) ([]string, error) {
	params := url.Values{
		"secid": {"1.000001"}, "secid2": {"0.399001"}, "klt": {"1"}, "lmt": {"0"},
		"fields1": {"f1,f2,f3,f7"}, "fields2": {"f51,f52,f53,f54,f55,f56"}, "ut": {clistUT},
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
