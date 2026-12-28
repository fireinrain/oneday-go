package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// YesterdayItem 是昨涨停今日表现的一行。
type YesterdayItem struct {
	Code          string   `json:"code"`
	Name          string   `json:"name"`
	Price         *float64 `json:"price"`
	ZTPrice       *float64 `json:"zt_price"`
	ChangePct     *float64 `json:"change_pct"`
	Amount        *float64 `json:"amount"`
	TurnoverRate  *float64 `json:"turnover_rate"`
	Amplitude     *float64 `json:"amplitude"`
	OpenRatio     *float64 `json:"open_ratio"`
	YesterdayCont *float64 `json:"yesterday_cont"`
	Sector        string   `json:"sector"`
	ZTDays        any      `json:"zt_days"`
	ZTCount       any      `json:"zt_count"`
}

// YesterdayResult 是 /yesterday-zt 的 data。
type YesterdayResult struct {
	Date  *string         `json:"date"`
	Items []YesterdayItem `json:"items"`
	N     string          `json:"n,omitempty"`
}

// Quote 是高开比所需的行情字段。
type Quote struct {
	Open      *float64
	PrevClose *float64
}

// QuoteProvider 批量获取行情。
type QuoteProvider func(ctx context.Context, codes []string) (map[string]Quote, error)

// YesterdaySource 抓取东财昨涨停池，并用行情补高开比。
type YesterdaySource struct {
	client  *http.Client
	url     string
	retries int
	quotes  QuoteProvider
	now     func() time.Time
}

// NewYesterdaySource 创建数据源；quotes 可为 nil。
func NewYesterdaySource(timeout time.Duration, retries int, quotes QuoteProvider) *YesterdaySource {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if retries < 1 {
		retries = 1
	}
	return &YesterdaySource{
		client:  &http.Client{Timeout: timeout},
		url:     defaultYesterdayURL,
		retries: retries,
		quotes:  quotes,
		now:     time.Now,
	}
}

// Fetch 拉取昨涨停表现。date 为空取今天；无数据时向前回退最多 fallbackDays 天。
func (s *YesterdaySource) Fetch(ctx context.Context, date string, fallbackDays int) (YesterdayResult, error) {
	if fallbackDays < 1 {
		fallbackDays = 7
	}
	target := date
	if target == "" {
		target = s.now().In(timeutil.CN).Format("20060102")
	}

	for i := 0; i < fallbackDays; i++ {
		params := url.Values{
			"ut":        {"7eea3edcaed734bea9cbfc24409ed989"},
			"dpt":       {"wz.ztzt"},
			"Pageindex": {"0"},
			"pagesize":  {"3000"},
			"sort":      {"zs:desc"},
			"date":      {target},
		}
		var payload struct {
			RC   int `json:"rc"`
			Data struct {
				Pool []map[string]any `json:"pool"`
			} `json:"data"`
		}
		if err := fetchJSON(ctx, s.client, s.url+"?"+params.Encode(), userAgent,
			"https://quote.eastmoney.com/", "", s.retries, &payload); err != nil {
			return YesterdayResult{}, err
		}
		if payload.RC != 0 {
			return YesterdayResult{}, fmt.Errorf("东财昨涨停接口异常 rc=%d", payload.RC)
		}

		if len(payload.Data.Pool) > 0 {
			items := make([]YesterdayItem, 0, len(payload.Data.Pool))
			for _, it := range payload.Data.Pool {
				code := asString(it["c"])
				if stockcode.IsExcludedCode(code) {
					continue
				}
				var ztDays, ztCount any
				if zttj, ok := it["zttj"].(map[string]any); ok {
					ztDays, ztCount = zttj["days"], zttj["ct"]
				}
				items = append(items, YesterdayItem{
					Code:          code,
					Name:          asString(it["n"]),
					Price:         flHundred(it["p"]),
					ZTPrice:       flHundred(it["ztp"]),
					ChangePct:     r2(it["zdp"]),
					Amount:        r2(it["amount"]),
					TurnoverRate:  r2(it["hs"]),
					Amplitude:     r2(it["zf"]),
					YesterdayCont: r2(it["ylbc"]),
					Sector:        asString(it["hybk"]),
					ZTDays:        ztDays,
					ZTCount:       ztCount,
				})
			}
			s.enrichOpenRatio(ctx, items)
			d := target
			return YesterdayResult{Date: &d, Items: items}, nil
		}

		prev, err := time.ParseInLocation("20060102", target, timeutil.CN)
		if err != nil {
			break
		}
		target = prev.AddDate(0, 0, -1).Format("20060102")
	}
	return YesterdayResult{Items: []YesterdayItem{}}, nil
}

// enrichOpenRatio 用今开/昨收计算高开比；行情失败时保持 nil。
func (s *YesterdaySource) enrichOpenRatio(ctx context.Context, items []YesterdayItem) {
	if s.quotes == nil || len(items) == 0 {
		return
	}
	codes := make([]string, 0, len(items))
	for _, it := range items {
		codes = append(codes, it.Code)
	}
	quotes, err := s.quotes(ctx, codes)
	if err != nil {
		return
	}
	for i := range items {
		q, ok := quotes[items[i].Code]
		if !ok || q.Open == nil || q.PrevClose == nil || *q.Open == 0 || *q.PrevClose == 0 {
			continue
		}
		v := round2((*q.Open/(*q.PrevClose) - 1) * 100)
		items[i].OpenRatio = &v
	}
}

func asFloat(v any) *float64 {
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

// r2 对应 Python 的 round(float(v), 2)。
func r2(v any) *float64 {
	f := asFloat(v)
	if f == nil {
		return nil
	}
	x := round2(*f)
	return &x
}

// flHundred 对应东财价格 /1000 还原。
func flHundred(v any) *float64 {
	f := asFloat(v)
	if f == nil {
		return nil
	}
	x := round2(*f / 1000)
	return &x
}
