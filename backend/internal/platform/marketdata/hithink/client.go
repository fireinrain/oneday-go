// Package hithink 封装同花顺官方金融数据服务（fuyao.aicubes.cn）。
//
// 认证：X-api-key（https://fuyao.aicubes.cn/admin/ 申请）。
// 响应信封：{code, message, request_id, data}；code==0 为成功，
// 账户限额触发时返回 HTTP 429（message=rate_limited / daily_limited）。
//
// 本包只做「客户端 + 各业务域的取数方法」，不做业务判断。
package hithink

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const defaultBaseURL = "https://fuyao.aicubes.cn"

// Error 是 API 错误（含 HTTP 状态与业务 code）。
type Error struct {
	Status  int
	Code    int
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("hithink: HTTP %d code=%d %s", e.Status, e.Code, e.Message)
}

// RateLimited 判断是否触发限流。
func (e *Error) RateLimited() bool { return e.Status == http.StatusTooManyRequests }

// Client 访问同花顺官方数据服务。
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// New 创建客户端；apiKey 为空时所有请求返回「未配置」错误。
func New(apiKey string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{baseURL: defaultBaseURL, apiKey: apiKey, http: &http.Client{Timeout: timeout}}
}

// Configured 表示是否配置了 API Key。
func (c *Client) Configured() bool { return c != nil && c.apiKey != "" }

// get 发起 GET 并解包信封到 dst。
func (c *Client) get(ctx context.Context, path string, params url.Values, dst any) error {
	if !c.Configured() {
		return fmt.Errorf("hithink: 未配置 HITHINK_API_KEY")
	}
	u := c.baseURL + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-api-key", c.apiKey)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var envelope struct {
		Code      int             `json:"code"`
		Message   string          `json:"message"`
		RequestID string          `json:"request_id"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return &Error{Status: resp.StatusCode, Message: "响应不是合法 JSON: " + err.Error()}
	}
	if resp.StatusCode != http.StatusOK || envelope.Code != 0 {
		return &Error{Status: resp.StatusCode, Code: envelope.Code, Message: envelope.Message}
	}
	if dst == nil || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return nil
	}
	return json.Unmarshal(envelope.Data, dst)
}

func intStr(n int) string { return strconv.Itoa(n) }
