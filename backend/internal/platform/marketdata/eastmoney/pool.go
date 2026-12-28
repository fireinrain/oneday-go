package eastmoney

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

const (
	push2exBase = "https://push2ex.eastmoney.com"
	poolUT      = "7eea3edcaed734bea9cbfc24409ed989"
)

// LimitUpPool 抓取涨停池。字段映射已与生产库逐字段核对。
func (s *Source) LimitUpPool(ctx context.Context, date string) ([]map[string]any, error) {
	items, err := s.fetchPool(ctx, "getTopicZTPool", date, "fbt:asc")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		code := pStr(it["c"])
		if stockcode.IsExcludedCode(code) {
			continue
		}
		out = append(out, map[string]any{
			"date": date, "code": code, "name": pStr(it["n"]),
			"pct": pNum(it["zdp"]), "price": pPrice(it["p"]), "amount": pNum(it["amount"]),
			"float_mv": pNum(it["ltsz"]), "total_mv": pNum(it["tshare"]),
			"turnover": pNum(it["hs"]), "seal_amt": pNum(it["fund"]),
			"first_seal": sealTime(it["fbt"]), "last_seal": sealTime(it["lbt"]),
			"break_count": pInt(it["zbc"]), "up_count": upCount(it["zttj"]),
			"consecutive": pInt(it["lbc"]), "industry": pStr(it["hybk"]),
		})
	}
	return out, nil
}

// BreakPool 抓取炸板池。
func (s *Source) BreakPool(ctx context.Context, date string) ([]map[string]any, error) {
	items, err := s.fetchPool(ctx, "getTopicZBPool", date, "fbt:asc")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		code := pStr(it["c"])
		if stockcode.IsExcludedCode(code) {
			continue
		}
		out = append(out, map[string]any{
			"date": date, "code": code, "name": pStr(it["n"]),
			"pct": pNum(it["zdp"]), "price": pPrice(it["p"]),
			"limit_price": pPrice(it["ztp"]), "amount": pNum(it["amount"]),
			"float_mv": pNum(it["ltsz"]), "total_mv": pNum(it["tshare"]),
			"turnover": pNum(it["hs"]), "first_seal": sealTime(it["fbt"]),
			"break_count": pInt(it["zbc"]), "amplitude": pNum(it["zf"]),
			"industry": pStr(it["hybk"]),
		})
	}
	return out, nil
}

// LimitDownPool 抓取跌停池。
func (s *Source) LimitDownPool(ctx context.Context, date string) ([]map[string]any, error) {
	items, err := s.fetchPool(ctx, "getTopicDTPool", date, "zdp:asc")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		code := pStr(it["c"])
		if stockcode.IsExcludedCode(code) {
			continue
		}
		out = append(out, map[string]any{
			"date": date, "code": code, "name": pStr(it["n"]),
			"pct": pNum(it["zdp"]), "price": pPrice(it["p"]), "amount": pNum(it["amount"]),
			"float_mv": pNum(it["ltsz"]), "total_mv": pNum(it["tshare"]),
			"turnover": pNum(it["hs"]), "seal_amt": pNum(it["fund"]),
			"seal_time": sealTime(it["lbt"]), "break_count": pInt(it["oc"]),
			"industry": pStr(it["hybk"]),
		})
	}
	return out, nil
}

func (s *Source) fetchPool(ctx context.Context, endpoint, date, sortBy string) ([]map[string]any, error) {
	base := s.push2exURL
	if base == "" {
		base = push2exBase
	}
	params := url.Values{
		"ut": {poolUT}, "dpt": {"wz.ztzt"}, "Pageindex": {"0"},
		"pagesize": {"10000"}, "date": {date},
	}
	if sortBy != "" {
		params.Set("sort", sortBy)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	marketdata.SetBrowserHeaders(req, "https://quote.eastmoney.com/")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("东财池 %s HTTP %d", endpoint, resp.StatusCode)
	}
	var payload struct {
		Rc   int `json:"rc"`
		Data *struct {
			Pool []map[string]any `json:"pool"`
		} `json:"data"`
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return nil, err
	}
	if payload.Rc != 0 {
		return nil, fmt.Errorf("东财池 %s rc=%d", endpoint, payload.Rc)
	}
	if payload.Data == nil {
		return nil, nil
	}
	return payload.Data.Pool, nil
}

func pStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	default:
		return ""
	}
}

func pNum(v any) *float64 {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return nil
		}
		return &f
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

func pInt(v any) int {
	switch x := v.(type) {
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	case float64:
		return int(x)
	default:
		return 0
	}
}

// pPrice 东财价格字段是放大 1000 倍的整数。
func pPrice(v any) *float64 {
	f := pNum(v)
	if f == nil {
		return nil
	}
	out := *f / 1000
	return &out
}

// sealTime 把 92500 之类的整数补成 6 位 "092500"。
func sealTime(v any) string {
	var n int64
	switch x := v.(type) {
	case json.Number:
		n, _ = x.Int64()
	case float64:
		n = int64(x)
	default:
		return ""
	}
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("%06d", n)
}

// upCount 把 {"days":6,"ct":3} 拼成 "6/3"。
func upCount(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	return strconv.Itoa(pInt(m["days"])) + "/" + strconv.Itoa(pInt(m["ct"]))
}

// 防止 strings 依赖被 gofmt 移除（保留给后续扩展）。
var _ = strings.TrimSpace
