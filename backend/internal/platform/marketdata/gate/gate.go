// Package gate 实现 Gate.io 现货币对行情。
package gate

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
)

const defaultURL = "https://api.gateio.ws/api/v4/spot/tickers"

// Source 访问 Gate.io 公共 API。
type Source struct {
	client *http.Client
	url    string
}

// New 创建数据源。
func New(timeout time.Duration) *Source {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Source{client: &http.Client{Timeout: timeout}, url: defaultURL}
}

// Tickers 返回 USDT 现货币对（基础币大写 → 原始行）。
func (s *Source) Tickers(ctx context.Context) (map[string]map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, err
	}
	marketdata.SetBrowserHeaders(req, "https://www.gate.io/")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, &httpError{status: resp.StatusCode}
	}
	var rows []map[string]any
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if err := dec.Decode(&rows); err != nil {
		return nil, err
	}
	out := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		pair, _ := row["currency_pair"].(string)
		if len(pair) < 5 || pair[len(pair)-5:] != "_USDT" {
			continue
		}
		base := pair[:len(pair)-5]
		out[base] = row
	}
	return out, nil
}

type httpError struct{ status int }

func (e *httpError) Error() string { return "gate HTTP " + http.StatusText(e.status) }
