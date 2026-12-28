// Package indices 提供指数分时与日 K 的只读接口。
package indices

import (
	"context"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// Index 是指数定义。
// Market 是东财 secid 的市场前缀（1=沪 / 0=深），供前端弹窗定位。
// 不能按代码首位猜：000001/000688 既是沪市指数也是深市个股代码。
type Index struct {
	Code   string
	Symbol string
	Market string
	Name   string
}

// Indexes 是复盘页展示的固定指数：两市 + 创业板 + 科创 50。
var Indexes = []Index{
	{Code: "000001", Symbol: "sh000001", Market: "1", Name: "上证指数"},
	{Code: "399001", Symbol: "sz399001", Market: "0", Name: "深证成指"},
	{Code: "399006", Symbol: "sz399006", Market: "0", Name: "创业板指"},
	{Code: "000688", Symbol: "sh000688", Market: "1", Name: "科创50"},
}

// Service 是指数业务逻辑。
type Service struct {
	src Source
	now func() time.Time
}

// NewService 创建服务。
func NewService(src Source) *Service {
	return &Service{src: src, now: time.Now}
}

// MarketStatus 返回当前市场状态：open / lunch / closed。
func (s *Service) MarketStatus() string {
	return marketStatus(s.now())
}

func marketStatus(now time.Time) string {
	t := now.In(timeutil.CN)
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return "closed"
	}
	hm := t.Hour()*100 + t.Minute()
	switch {
	case (hm >= 915 && hm <= 1130) || (hm >= 1300 && hm <= 1500):
		return "open"
	case hm > 1130 && hm < 1300:
		return "lunch"
	default:
		return "closed"
	}
}

// Minute 返回四大指数当日分时。单个指数失败会跳过；全部失败返回 502。
func (s *Service) Minute(ctx context.Context) (map[string]any, error) {
	type result struct {
		data *MinuteData
		err  error
	}
	// 四个指数相互独立：并发抓取，耗时约等于最慢的一个。
	results := make([]result, len(Indexes))
	var wg sync.WaitGroup
	for i, it := range Indexes {
		wg.Add(1)
		go func(i int, symbol string) {
			defer wg.Done()
			data, err := s.src.Minute(ctx, symbol)
			results[i] = result{data: data, err: err}
		}(i, it.Symbol)
	}
	wg.Wait()

	items := make([]map[string]any, 0, len(Indexes))
	lastErr := ""
	for i, it := range Indexes {
		data, err := results[i].data, results[i].err
		if err != nil {
			lastErr = err.Error()
			continue
		}
		rows := make([]map[string]any, 0, len(data.Rows))
		for _, r := range data.Rows {
			rows = append(rows, map[string]any{
				"t":   r.Time,
				"p":   r.Price,
				"pct": pct(data.PrevClose, r.Price),
			})
		}
		items = append(items, map[string]any{
			"code":       it.Code,
			"name":       it.Name,
			"market":     it.Market,
			"price":      data.Price,
			"prev_close": data.PrevClose,
			"pct":        pct(data.PrevClose, data.Price),
			"rows":       rows,
		})
	}
	if len(items) == 0 {
		return nil, apperr.New(502, 502, "腾讯指数行情暂不可用："+lastErr)
	}
	return map[string]any{
		"date":          s.now().In(timeutil.CN).Format("2006-01-02"),
		"market_status": s.MarketStatus(),
		"items":         items,
	}, nil
}

// Kline 返回指数日 K。days 由调用方校验（30~750）。
func (s *Service) Kline(ctx context.Context, code string, days int) (map[string]any, error) {
	idx, ok := findIndex(code)
	if !ok {
		return nil, apperr.New(400, 400, "不支持的指数代码，已按规则排除北交所/北证指数及非白名单指数")
	}
	rows, err := s.src.Kline(ctx, idx.Symbol, days)
	if err != nil {
		return nil, apperr.New(502, 502, "指数日K暂不可用："+err.Error())
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{
			"code":   code,
			"date":   r.Date,
			"open":   r.Open,
			"close":  r.Close,
			"high":   r.High,
			"low":    r.Low,
			"volume": r.Volume,
			"amount": r.Amount,
		})
	}
	return map[string]any{"code": code, "kline": out}, nil
}

// findIndex 按代码在白名单指数中查找；白名单仅含沪深主要指数，
// 从根本上排除北证指数（如 899050）及其他未授权指数。
func findIndex(code string) (Index, bool) {
	for _, it := range Indexes {
		if it.Code == code {
			return it, true
		}
	}
	return Index{}, false
}
