// Package coinlore 实现 CoinLore 行情数据源。
package coinlore

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
)

const defaultBase = "https://api.coinlore.net/api"

// Source 访问 CoinLore 公共 API。
type Source struct {
	client  *http.Client
	baseURL string
}

// New 创建数据源。
func New(timeout time.Duration) *Source {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Source{client: &http.Client{Timeout: timeout}, baseURL: defaultBase}
}

// Tickers 返回市值前 limit 的币种。
func (s *Source) Tickers(ctx context.Context, limit int) ([]map[string]any, error) {
	params := url.Values{"start": {"0"}, "limit": {strconv.Itoa(limit)}}
	var payload struct {
		Data []map[string]any `json:"data"`
	}
	if err := s.get(ctx, "/tickers", params, &payload); err != nil {
		return nil, err
	}
	return payload.Data, nil
}

// Global 返回全市场概览（API 返回单元素列表）。
func (s *Source) Global(ctx context.Context) ([]map[string]any, error) {
	var payload []map[string]any
	if err := s.get(ctx, "/global", nil, &payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func (s *Source) get(ctx context.Context, path string, params url.Values, dst any) error {
	u := s.baseURL + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	marketdata.SetBrowserHeaders(req, "https://www.coinlore.com/")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return &httpError{status: resp.StatusCode}
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	return dec.Decode(dst)
}

type httpError struct{ status int }

func (e *httpError) Error() string { return "coinlore HTTP " + strconv.Itoa(e.status) }
