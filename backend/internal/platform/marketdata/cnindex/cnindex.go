// Package cnindex 实现中证指数网成分权重抓取。
package cnindex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
)

const defaultSampleURL = "https://www.cnindex.com.cn/sample-detail/detail"

// Source 拉取指数样本权重。
type Source struct {
	client    *http.Client
	sampleURL string
}

// New 创建数据源。
func New(timeout time.Duration) *Source {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Source{client: &http.Client{Timeout: timeout}, sampleURL: defaultSampleURL}
}

// Constituents 返回指数成分权重（按权重降序）。
// 每项：code/name/industry/weight/weight_str/date。
func (s *Source) Constituents(ctx context.Context, indexCode string) ([]map[string]any, error) {
	params := url.Values{"indexcode": {indexCode}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.sampleURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}

	marketdata.SetBrowserHeaders(req, "https://www.cnindex.com.cn/")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, nil
	}
	var payload struct {
		Data struct {
			Rows []map[string]any `json:"rows"`
		} `json:"data"`
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return nil, err
	}

	out := make([]map[string]any, 0, len(payload.Data.Rows))
	for _, row := range payload.Data.Rows {
		code := strings.TrimSpace(strOf(row["seccode"]))
		if code != "" && len(code) < 6 {
			code = strings.Repeat("0", 6-len(code)) + code
		}
		if len(code) != 6 {
			continue
		}
		var weight *float64
		switch w := row["weight"].(type) {
		case json.Number:
			if f, err := w.Float64(); err == nil {
				weight = &f
			}
		case float64:
			weight = &w
		case string:
			if w != "" {
				if f, err := strconv.ParseFloat(w, 64); err == nil {
					weight = &f
				}
			}
		}
		weightStr := "-"
		if weight != nil {
			weightStr = strconv.FormatFloat(*weight, 'f', 2, 64) + "%"
		} else if raw := strOf(row["weight"]); raw != "" {
			weightStr = raw + "%"
		}
		out = append(out, map[string]any{
			"code": code, "name": strOf(row["secname"]),
			"industry": strOf(row["trade"]), "weight": weight,
			"weight_str": weightStr, "date": strOf(row["dateStr"]),
		})
	}
	sortByWeight(out)
	return out, nil
}

func sortByWeight(rows []map[string]any) {
	// 稳定排序：权重降序，nil 视为 0。
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0; j-- {
			a, b := rows[j-1]["weight"], rows[j]["weight"]
			av, bv := 0.0, 0.0
			if p, ok := a.(*float64); ok && p != nil {
				av = *p
			}
			if p, ok := b.(*float64); ok && p != nil {
				bv = *p
			}
			if av >= bv {
				break
			}
			rows[j-1], rows[j] = rows[j], rows[j-1]
		}
	}
}

func strOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	default:
		return ""
	}
}
