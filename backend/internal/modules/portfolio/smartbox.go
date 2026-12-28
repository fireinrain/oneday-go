package portfolio

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

const defaultSmartboxURL = "https://smartbox.gtimg.cn/s3/"

// smartboxTypes 是腾讯补全类型到本地 kind 的映射。
var smartboxTypes = map[string]string{
	"GP-A": "stock",
	"GP-B": "stock",
	"ETF":  "fund",
	"LOF":  "fund",
	"FJ":   "fund",
}

// SmartboxSource 调用腾讯智能补全。
type SmartboxSource struct {
	client *http.Client
	url    string
}

// NewSmartboxSource 创建数据源。
func NewSmartboxSource(timeout time.Duration) *SmartboxSource {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	return &SmartboxSource{client: &http.Client{Timeout: timeout}, url: defaultSmartboxURL}
}

// Search 返回补全结果；失败返回空切片（与原实现一致）。
func (s *SmartboxSource) Search(ctx context.Context, q string, limit int) []SearchItem {
	if strings.TrimSpace(q) == "" {
		return []SearchItem{}
	}
	params := url.Values{"v": {"2"}, "q": {q}, "t": {"all"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"?"+params.Encode(), nil)
	if err != nil {
		return []SearchItem{}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return []SearchItem{}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return []SearchItem{}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return []SearchItem{}
	}
	return ParseSmartbox(string(body), limit)
}

// ParseSmartbox 解析 `v_hint="seg^seg^"`：
// 记录以 ^ 分隔、字段以 ~ 分隔，名称是 \uXXXX 转义。
func ParseSmartbox(text string, limit int) []SearchItem {
	if limit <= 0 {
		limit = 12
	}
	out := make([]SearchItem, 0, limit)
	for _, seg := range strings.Split(text, "^") {
		fields := strings.Split(seg, "~")
		if len(fields) < 5 {
			continue
		}
		kind, ok := smartboxTypes[strings.Trim(fields[4], `";`)]
		if !ok {
			continue
		}
		code := strings.TrimSpace(fields[1])
		name := strings.Trim(strings.TrimSpace(fields[2]), `"`)
		if code == "" || name == "" || stockcode.IsExcludedCode(code) {
			continue
		}
		name = unescapeUnicode(name)
		if name == "" {
			continue
		}
		out = append(out, SearchItem{Code: code, Name: name, Kind: kind})
		if len(out) >= limit {
			break
		}
	}
	return out
}

// unescapeUnicode 把 \uXXXX 转为 UTF-8；失败时退回去掉转义前缀。
func unescapeUnicode(s string) string {
	if !strings.Contains(s, `\u`) {
		return s
	}
	if v, err := strconv.Unquote(`"` + s + `"`); err == nil {
		return v
	}
	return strings.ReplaceAll(s, `\u`, "")
}

// 编译期确保实现可注入的搜索函数类型。
var _ SmartboxSearcher = (&SmartboxSource{}).Search
