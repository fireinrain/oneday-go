package live

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// 财联社电报基础参数（与原实现一致）。
var telegraphBaseParams = map[string]string{
	"app":           "cailianpress",
	"sv":            "8.7.4",
	"os":            "android",
	"mb":            "Xiaomi-2206123SC",
	"ov":            "32",
	"channel":       "8",
	"motif":         "0",
	"net":           "",
	"province_code": "3205",
	"token":         "",
	"uid":           "",
}

var telegraphCategory = map[string]string{
	"all":       "",
	"important": "red",
	"company":   "announcement",
}

// TelegraphItem 是一条电报。
type TelegraphItem struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
	Time    string `json:"time"`
}

// TelegraphResult 是 /telegraph 的 data。
type TelegraphResult struct {
	Category string          `json:"category"`
	Items    []TelegraphItem `json:"items"`
	Cursor   *string         `json:"cursor"`
	HasMore  bool            `json:"has_more"`
	N        string          `json:"n,omitempty"`
}

// TelegraphSource 抓取财联社电报。
type TelegraphSource struct {
	client  *http.Client
	url     string
	retries int
	now     func() time.Time
}

// NewTelegraphSource 创建数据源。
func NewTelegraphSource(timeout time.Duration, retries int) *TelegraphSource {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if retries < 1 {
		retries = 1
	}
	return &TelegraphSource{
		client:  &http.Client{Timeout: timeout},
		url:     defaultTelegraphURL,
		retries: retries,
		now:     time.Now,
	}
}

// MakeSign 复刻财联社签名：参数按 key 排序拼接 → SHA1 → MD5。
func MakeSign(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(params[k])
	}
	sum := sha1.Sum([]byte(b.String()))
	md5sum := md5.Sum([]byte(hex.EncodeToString(sum[:])))
	return hex.EncodeToString(md5sum[:])
}

// Fetch 拉取当日电报，按时间从新到旧，最多 pages 页（每页 20 条）。
func (s *TelegraphSource) Fetch(ctx context.Context, category, before string, pages int) (TelegraphResult, error) {
	apiCategory, ok := telegraphCategory[category]
	if !ok {
		return TelegraphResult{}, fmt.Errorf("不支持的电报分类: %s", category)
	}
	if pages < 1 {
		pages = 1
	}

	now := s.now().In(timeutil.CN)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, timeutil.CN).Unix()
	dayEnd := dayStart + 86399

	lastTime := before
	if lastTime == "" {
		lastTime = strconv.FormatInt(dayEnd, 10)
	}

	items := make([]TelegraphItem, 0, pages*20)
	var cursor *string
	outOfDay := false

	for page := 0; page < pages; page++ {
		p := make(map[string]string, len(telegraphBaseParams)+4)
		for k, v := range telegraphBaseParams {
			p[k] = v
		}
		p["refresh_type"] = "1"
		p["last_time"] = lastTime
		p["rn"] = "20"
		if apiCategory != "" {
			p["category"] = apiCategory
		}
		p["sign"] = MakeSign(p)

		q := url.Values{}
		for k, v := range p {
			q.Set(k, v)
		}

		var resp struct {
			Data struct {
				RollData []map[string]any `json:"roll_data"`
			} `json:"data"`
		}
		if err := fetchJSON(ctx, s.client, s.url+"?"+q.Encode(), "okhttp/4.9.0", "", "api3.cls.cn", s.retries, &resp); err != nil {
			return TelegraphResult{}, err
		}
		roll := resp.Data.RollData
		if len(roll) == 0 {
			break
		}

		fullPage := len(roll) >= 20
		for _, it := range roll {
			ctime := asInt(it["ctime"])
			if int64(ctime) < dayStart {
				outOfDay = true
				break
			}
			if int64(ctime) <= dayEnd {
				title := asString(it["title"])
				content := asString(it["content"])
				if stockcode.ContainsBeijingText(title) || stockcode.ContainsBeijingText(content) {
					continue
				}
				items = append(items, TelegraphItem{
					ID:      asString(it["id"]),
					Title:   title,
					Content: content,
					Time:    time.Unix(int64(ctime), 0).In(timeutil.CN).Format("15:04:05"),
				})
			}
		}

		cur := asString(roll[len(roll)-1]["sort_score"])
		cursor = &cur
		// 修复原实现的分页缺陷：下一页必须用上一页的游标作为 last_time，
		// 否则 pages>1 会重复请求同一页。（Python 原实现未更新，见 K-020/D-017。）
		lastTime = cur
		if outOfDay || !fullPage {
			break
		}
	}

	return TelegraphResult{
		Category: category,
		Items:    items,
		Cursor:   cursor,
		HasMore:  !outOfDay && cursor != nil,
	}, nil
}
