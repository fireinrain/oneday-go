package eastmoney

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// FreeFloatShares 拉取全市场自由流通股本（code → 股）。
//
// 数据源：东财 F10 权益表 RPT_F10_EH_EQUITY 的 FREELIQCI_SHARES。
// 同一只票有多期报告，按 END_DATE 倒序，首次出现即最新。
// 抓取失败返回已取到的部分（可能为空），不抛错（与原实现一致）。
func (s *Source) FreeFloatShares(ctx context.Context) (map[string]float64, error) {
	out := make(map[string]float64)
	pages := 1
	for page := 1; page <= pages && page <= 12; page++ {
		params := url.Values{
			"type":   {"RPT_F10_EH_EQUITY"},
			"sty":    {"SECURITY_CODE,END_DATE,FREELIQCI_SHARES"},
			"filter": {"(FREELIQCI_SHARES>0)"},
			"ps":     {"20000"}, "st": {"END_DATE"}, "sr": {"-1"},
			"source": {"SELECT_SECU_DATA"}, "client": {"WEB"},
			"p": {strconv.Itoa(page)},
		}
		var payload struct {
			Result struct {
				Pages int              `json:"pages"`
				Data  []map[string]any `json:"data"`
			} `json:"result"`
		}
		var lastErr error
		ok := false
		for attempt := 0; attempt < 2; attempt++ {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet,
				s.datacenterURL+"?"+params.Encode(), nil)
			if err != nil {
				lastErr = err
				break
			}
			marketdata.SetBrowserHeaders(req, "https://data.eastmoney.com/")
			resp, err := s.client.Do(req)
			if err != nil {
				lastErr = err
				continue
			}
			dec := jsonDecode(resp.Body, &payload)
			resp.Body.Close()
			if dec != nil {
				lastErr = dec
				continue
			}
			ok = true
			break
		}
		if !ok {
			// 与原实现一致：抓取失败返回已取到的部分，但记录失败原因。
			slog.Default().Warn("自由流通股本: 东财分页抓取失败，返回已取部分", "page", page, "error", lastErr)
			break
		}
		pages = payload.Result.Pages
		for _, x := range payload.Result.Data {
			code := pStr(x["SECURITY_CODE"])
			if len(code) != 6 || stockcode.IsExcludedCode(code) {
				continue
			}
			if _, exists := out[code]; exists {
				continue
			}
			if shares := pNum(x["FREELIQCI_SHARES"]); shares != nil && *shares > 0 {
				out[code] = *shares
			}
		}
	}
	return out, nil
}

func jsonDecode(body io.Reader, dst any) error {
	dec := json.NewDecoder(body)
	dec.UseNumber()
	return dec.Decode(dst)
}
