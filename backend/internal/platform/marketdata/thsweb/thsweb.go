// Package thsweb 访问同花顺网页数据接口（非原生 SDK）。
//
// 原 thsdk 的 hq.so 依赖 glibc，Go 无法加载；但同花顺数据中心是普通 HTTP JSON，
// 可以正常抓取。可转债列表端点参考 data.10jqka.com.cn/ipo/kzz/。
package thsweb

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

const defaultCBURL = "https://data.10jqka.com.cn/ipo/kzz/"

// Source 访问同花顺网页接口。
type Source struct {
	client *http.Client
	cbURL  string
}

// New 创建数据源。
func New(timeout time.Duration) *Source {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Source{client: &http.Client{Timeout: timeout}, cbURL: defaultCBURL}
}

// CBUniverse 返回可转债 → 正股映射（同花顺数据中心）。
func (s *Source) CBUniverse(ctx context.Context) ([]map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cbURL, nil)
	if err != nil {
		return nil, err
	}
	marketdata.SetBrowserHeaders(req, "https://data.10jqka.com.cn/ipo/bond/")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, &statusError{status: resp.StatusCode}
	}
	var payload struct {
		List []map[string]any `json:"list"`
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return nil, err
	}

	out := make([]map[string]any, 0, len(payload.List))
	for _, x := range payload.List {
		code := str(x["bond_code"])
		stock := str(x["code"])
		if !strings.HasPrefix(code, "11") && !strings.HasPrefix(code, "12") {
			continue
		}
		if stock == "" || stockcode.IsExcludedCode(stock) ||
			stockcode.ContainsBeijingText(str(x["name"])) ||
			stockcode.ContainsBeijingText(str(x["bond_name"])) {
			continue
		}
		listed := strings.ToLower(strings.TrimSpace(str(x["listing_date"])))
		switch listed {
		case "", "nat", "nan", "none":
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
			"code": code, "name": str(x["bond_name"]), "market": market,
			"stock_code": stock, "stock_name": str(x["name"]),
			"stock_market": stockMarket, "list_date": listed,
		})
	}
	return out, nil
}

type statusError struct{ status int }

func (e *statusError) Error() string { return "同花顺网页接口 HTTP " + strconv.Itoa(e.status) }

func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	default:
		return ""
	}
}
