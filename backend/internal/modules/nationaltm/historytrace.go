package nationaltm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
)

// HolderFetcher 拉取某只股票的历史十大股东（东财口径）。
type HolderFetcher func(ctx context.Context, secucode string) ([]map[string]any, error)

// WithHolderFetcher 注入股东历史抓取器。
func (s *Service) WithHolderFetcher(f HolderFetcher) *Service {
	s.fetchHolders = f
	return s
}

const traceCostDiscount = 0.95

// Secucode 把 6 位代码转为东财 SECUCODE。
func Secucode(code string) string {
	c := strings.TrimSpace(code)
	if strings.Contains(c, ".") {
		return c
	}
	if strings.HasPrefix(c, "6") || strings.HasPrefix(c, "5") || strings.HasPrefix(c, "9") {
		return c + ".SH"
	}
	if strings.HasPrefix(c, "8") || strings.HasPrefix(c, "4") {
		return c + ".BJ"
	}
	return c + ".SZ"
}

// NewEastmoneyHolderFetcher 返回东财历史股东抓取器。
func NewEastmoneyHolderFetcher(timeout time.Duration) HolderFetcher {
	client := &http.Client{Timeout: timeout}
	return func(ctx context.Context, secucode string) ([]map[string]any, error) {
		out := make([]map[string]any, 0)
		// 与 Python fetch_shareholder_data 一致：RPT_F10_EH_HOLDERS 不支持
		// HOLD_RATIO/HOLD_NUM_CHANGE，请求这些字段会报「返回字段不存在」，
		// 因此 FREEHOLDERS 才请求它们。
		for _, spec := range []struct{ api, reportType, sty string }{
			{"RPT_F10_EH_HOLDERS", "TOP10", "END_DATE,HOLDER_NAME,HOLD_NUM"},
			{"RPT_F10_EH_FREEHOLDERS", "TOP10_FLOAT", "END_DATE,HOLDER_NAME,HOLD_NUM,HOLD_RATIO,HOLD_NUM_CHANGE"},
		} {
			rptType := spec.api
			params := url.Values{
				"type":   {rptType},
				"sty":    {spec.sty},
				"filter": {`(SECUCODE="` + secucode + `")`},
				"p":      {"1"}, "ps": {"5000"}, "st": {"END_DATE"}, "sr": {"1"},
				"source": {"SELECT_SECU_DATA"}, "client": {"WEB"},
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet,
				"https://datacenter.eastmoney.com/securities/api/data/get?"+params.Encode(), nil)
			if err != nil {
				return out, err
			}
			marketdata.SetBrowserHeaders(req, "https://datacenter.eastmoney.com/")

			resp, err := client.Do(req)
			if err != nil {
				continue
			}
			var payload struct {
				Result struct {
					Data []map[string]any `json:"data"`
				} `json:"result"`
			}
			decErr := json.NewDecoder(resp.Body).Decode(&payload)
			resp.Body.Close()
			if decErr == nil {
				for _, row := range payload.Result.Data {
					row["_report_type"] = spec.reportType
					out = append(out, row)
				}
			}
		}
		return out, nil
	}
}

// NormalizeHolderName 全角转半角并去空格。
func NormalizeHolderName(name string) string {
	if name == "" {
		return ""
	}
	r := strings.NewReplacer("（", "(", "）", ")", " ", "")
	return strings.TrimSpace(r.Replace(name))
}

// IsHolderMatch 模糊匹配机构名称。
func IsHolderMatch(apiName, targetName string) bool {
	a, b := NormalizeHolderName(apiName), NormalizeHolderName(targetName)
	if a == b {
		return true
	}
	return strings.Contains(a, b) || strings.Contains(b, a)
}

// RunHistoryTrace 执行持仓考古批处理。
func (s *Service) RunHistoryTrace(ctx context.Context, mode string) (map[string]any, error) {
	if s.fetchHolders == nil {
		return nil, fmt.Errorf("股东历史抓取器未配置")
	}
	rows, err := s.store.NTHistoryTraceTargets(ctx, mode)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return map[string]any{"status": "done", "processed": 0, "mode": mode}, nil
	}

	codeToHolders := make(map[string][]string)
	codes := make([]string, 0)
	seen := make(map[string]bool)
	for _, r := range rows {
		code := dbval.String(r, "ts_code")
		if !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
		codeToHolders[code] = append(codeToHolders[code], dbval.String(r, "holder_name"))
	}
	sort.Strings(codes)

	processed := 0
	for _, code := range codes {
		marketRows, err := s.store.NTMarketRows(ctx, code)
		if err != nil || len(marketRows) == 0 {
			continue
		}
		apiRows, err := s.fetchHolders(ctx, Secucode(code))
		if err != nil || len(apiRows) == 0 {
			continue
		}
		// 东财原始行：END_DATE="YYYY-MM-DD 00:00:00"、HOLD_NUM=股。
		// 成本计算需要 end_date=YYYYMMDD、hold_amount=万股（与 Python
		// history_trace._fetch_history_holders 的标准化一致）。
		apiRows = normalizeTraceHolders(apiRows)
		if len(apiRows) == 0 {
			continue
		}

		matched := make([]map[string]any, 0)
		for _, ar := range apiRows {
			apiName := dbval.AsString(ar["HOLDER_NAME"])
			for _, th := range codeToHolders[code] {
				if !IsHolderMatch(apiName, th) {
					continue
				}
				cp := make(map[string]any, len(ar))
				for k, v := range ar {
					cp[k] = v
				}
				cp["HOLDER_NAME"] = th
				matched = append(matched, cp)
				break
			}
		}
		if len(matched) == 0 {
			continue
		}

		for _, g := range groupByHolder(matched) {
			histCost, firstDate, shares, invest := CalcSingleHolder(g.Rows, marketRows)
			if firstDate == nil || histCost <= 0 {
				continue
			}
			calcDate := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
			if err := s.store.UpsertNTHistoryCost(ctx, code, g.Holder,
				numutil.Round(histCost, 2), numutil.Round(invest, 2),
				numutil.Round(shares, 2), *firstDate, calcDate); err == nil {
				processed++
			}
		}
	}
	return map[string]any{
		"status": "done", "processed": processed, "mode": mode, "total_records": len(rows),
	}, nil
}

type holderGroup struct {
	Holder string
	Rows   []map[string]any
}

func groupByHolder(rows []map[string]any) []holderGroup {
	order := make([]string, 0)
	groups := make(map[string][]map[string]any)
	for _, r := range rows {
		name := dbval.AsString(r["HOLDER_NAME"])
		if _, ok := groups[name]; !ok {
			order = append(order, name)
		}
		groups[name] = append(groups[name], r)
	}
	out := make([]holderGroup, 0, len(order))
	for _, name := range order {
		out = append(out, holderGroup{Holder: name, Rows: groups[name]})
	}
	return out
}

// CalcSingleHolder 计算单个机构的加权平均成本。
// 返回 (hist_cost, first_buy_date, total_shares, total_invest)。
func CalcSingleHolder(holderRows, marketRows []map[string]any) (float64, *string, float64, float64) {
	if len(marketRows) == 0 {
		return 0, nil, 0, 0
	}

	type mv struct{ amount, volume float64 }
	marketMap := make(map[string]mv)
	for _, m := range marketRows {
		td := dbval.AsString(m["trade_date"])
		amt := dbval.OrZero(dbval.AsFloat(m["amount"]))
		vol := dbval.OrZero(dbval.AsFloat(m["volume"]))
		if vol > 0 {
			marketMap[td] = mv{amt, vol}
		}
	}

	sorted := make([]map[string]any, len(holderRows))
	copy(sorted, holderRows)
	sort.SliceStable(sorted, func(i, j int) bool {
		return dbval.AsString(sorted[i]["end_date"]) < dbval.AsString(sorted[j]["end_date"])
	})

	totalShares, totalCost := 0.0, 0.0
	var firstBuy, lastHoldDate *string
	lastShares := 0.0

	for _, row := range sorted {
		dateStr := dbval.AsString(row["end_date"])
		currShares := dbval.OrZero(dbval.AsFloat(row["hold_amount"]))

		if lastHoldDate != nil {
			d1, e1 := timeutil.ParseDate(*lastHoldDate)
			d2, e2 := timeutil.ParseDate(dateStr)
			if e1 == nil && e2 == nil && int(d2.Sub(d1).Hours()/24) > 180 {
				firstBuy, totalShares, totalCost, lastShares = nil, 0, 0, 0
			}
		}
		ds := dateStr
		lastHoldDate = &ds

		diff := currShares - lastShares
		if diff > 0 {
			if firstBuy == nil {
				fb := dateStr
				firstBuy = &fb
			}
			vwap := 0.0
			if d, err := timeutil.ParseDate(dateStr); err == nil {
				start := d.AddDate(0, 0, -90).Format(timeutil.DateLayout)
				totalAmt, totalVol := 0.0, 0.0
				for td, x := range marketMap {
					if start <= td && td <= dateStr {
						totalAmt += x.amount
						totalVol += x.volume
					}
				}
				if totalVol > 0 {
					vwap = totalAmt / (totalVol * 100)
				}
			}
			totalShares += diff
			totalCost += diff * vwap * traceCostDiscount
		} else if diff < 0 && totalShares > 0 {
			avgCost := totalCost / totalShares
			totalCost += diff * avgCost
			totalShares += diff
		}
		lastShares = currShares
	}

	histCost := 0.0
	if totalShares > 0 {
		histCost = totalCost / totalShares
	}
	return histCost, firstBuy, totalShares, totalCost
}
