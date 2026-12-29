// Package tdx 实现基于通达信协议的行情数据源（首选数据源）。
//
// 使用 injoyai/tdx v2。适配器的对外契约（marketdata 接口）保持不变：
// v2 已统一价格单位为元、成交量为最小单位（股票为股），这里统一换算回
// 本项目的既有单位（价格元、成交量手），并用黄金样本对照验证。
package tdx

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	tdxlib "github.com/injoyai/tdx/v2"
	"github.com/injoyai/tdx/v2/protocol"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// marketClient 是适配器用到的通达信客户端能力（便于离线测试）。
type marketClient interface {
	GetCodeAll(protocol.Exchange) (*tdxlib.CodeResp, error)
	GetQuote(codes ...string) ([]tdxlib.Quote, error)
	GetKlineDay(code string, start, count uint16) (*tdxlib.KlineResp, error)
	GetKlineDayUntil(code string, stop func(tdxlib.Kline) bool) (*tdxlib.KlineResp, error)
	Close() error
}

// Provider 通过通达信行情服务器提供数据。
// 连接按需建立并复用；addr 为空时从库内置服务器列表中随机选择。
type Provider struct {
	addr string

	mu     sync.Mutex
	client marketClient
	dial   func(ctx context.Context) (marketClient, error)

	// 全市场 GBBQ（除权除息）压缩包地址；测试可替换。
	gbbqURL    string
	httpClient *http.Client
}

// New 创建通达信数据源。addr 形如 "124.71.187.122:7709"，为空表示自动选择。
func New(addr string) *Provider {
	p := &Provider{
		addr:       addr,
		gbbqURL:    defaultGBBQURL,
		httpClient: &http.Client{Timeout: 60 * time.Second},
	}
	p.dial = func(ctx context.Context) (marketClient, error) {
		var (
			c   *tdxlib.StConn
			err error
		)
		if p.addr == "" {
			c, err = tdxlib.DialDefault(tdxlib.WithRedial())
		} else {
			c, err = tdxlib.Dial(p.addr, tdxlib.WithRedial())
		}
		if err != nil {
			return nil, fmt.Errorf("tdx: 连接行情服务器: %w", err)
		}
		return c, nil
	}
	return p
}

func (p *Provider) conn(ctx context.Context) (marketClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil {
		return p.client, nil
	}
	c, err := p.dial(ctx)
	if err != nil {
		return nil, err
	}
	p.client = c
	return c, nil
}

// Codes 返回指定交易所的全部证券代码。
func (p *Provider) Codes(ctx context.Context, ex marketdata.Exchange) ([]marketdata.Security, error) {
	if ex == marketdata.ExchangeBJ {
		return []marketdata.Security{}, nil
	}
	c, err := p.conn(ctx)
	if err != nil {
		return nil, err
	}
	pex, err := toProtocolExchange(ex)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetCodeAll(pex)
	if err != nil {
		return nil, fmt.Errorf("tdx: 获取代码列表: %w", err)
	}
	out := make([]marketdata.Security, 0, len(resp.List))
	for _, item := range resp.List {
		if item.Instrument.Code == "" || stockcode.IsExcludedCode(item.Instrument.Code) {
			continue
		}
		out = append(out, marketdata.Security{
			Code: item.Instrument.Code, Name: item.Name, Exchange: ex,
		})
	}
	return out, nil
}

// Quotes 返回实时盘口。v2 的价格已是元，成交量是股 → 换算为手。
func (p *Provider) Quotes(ctx context.Context, codes ...string) ([]marketdata.Quote, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	clean := make([]string, 0, len(codes))
	for _, code := range codes {
		if !stockcode.IsExcludedCode(code) {
			clean = append(clean, code)
		}
	}
	if len(clean) == 0 {
		return []marketdata.Quote{}, nil
	}
	c, err := p.conn(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetQuote(clean...)
	if err != nil {
		return nil, fmt.Errorf("tdx: 获取盘口: %w", err)
	}
	out := make([]marketdata.Quote, 0, len(resp))
	for _, q := range resp {
		code := q.Instrument.Code
		if stockcode.IsExcludedCode(code) {
			continue
		}
		var amount float64
		if q.Standard != nil && q.Standard.Kline != nil {
			amount = q.Standard.Kline.Amount
		}
		out = append(out, marketdata.Quote{
			Code:   code,
			Last:   q.Price,
			Open:   q.Open,
			High:   q.High,
			Low:    q.Low,
			Close:  q.PreClose,
			Volume: sharesToLots(q.Volume),
			Amount: amount,
		})
	}
	return out, nil
}

// DailyKline 返回日 K 线。start 为偏移（0 表示从最新往前的起点），count 为条数。
func (p *Provider) DailyKline(ctx context.Context, code string, start, count int) ([]marketdata.DailyBar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if stockcode.IsExcludedCode(code) {
		return nil, fmt.Errorf("已按规则排除北交所/北证/新三板股票")
	}
	if start < 0 || count < 0 || start > 0xFFFF || count > 0xFFFF {
		return nil, fmt.Errorf("tdx: 非法 K 线范围 start=%d count=%d", start, count)
	}
	c, err := p.conn(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetKlineDay(code, uint16(start), uint16(count))
	if err != nil {
		return nil, fmt.Errorf("tdx: 获取日 K 线 %s: %w", code, err)
	}
	return toDailyBars(code, resp.List), nil
}

// Close 释放行情连接。
func (p *Provider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client == nil {
		return nil
	}
	err := p.client.Close()
	p.client = nil
	return err
}

// IndexAmount 返回指数某日成交额（元）。找不到返回 nil。
func (p *Provider) IndexAmount(ctx context.Context, code, date string) (*float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if stockcode.IsExcludedCode(code) {
		return nil, nil
	}
	c, err := p.conn(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetKlineDayUntil(code, func(k tdxlib.Kline) bool {
		return klineDate(k) <= date
	})
	if err != nil {
		return nil, fmt.Errorf("tdx: 获取指数日线 %s: %w", code, err)
	}
	for _, k := range resp.List {
		if klineDate(k) != date || k.Amount == nil {
			continue
		}
		v := *k.Amount
		if v <= 0 {
			return nil, nil
		}
		return &v, nil
	}
	return nil, nil
}

// DailyKlineRange 返回 [startDate, endDate] 的日线（升序）。
func (p *Provider) DailyKlineRange(ctx context.Context, code, startDate, endDate string) ([]marketdata.DailyBar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if stockcode.IsExcludedCode(code) {
		return nil, fmt.Errorf("已按规则排除北交所/北证/新三板股票")
	}
	c, err := p.conn(ctx)
	if err != nil {
		return nil, err
	}
	client := c
	// 真实 StConn 支持 WithContext 视图：取消/超时会及时终止等待与后续分页。
	if cc, ok := c.(interface {
		WithContext(context.Context) *tdxlib.StConn
	}); ok {
		client = cc.WithContext(ctx)
	}
	resp, err := client.GetKlineDayUntil(code, func(k tdxlib.Kline) bool {
		return klineDate(k) <= startDate
	})
	if err != nil {
		return nil, fmt.Errorf("tdx: 获取日线 %s: %w", code, err)
	}
	bars := toDailyBars(code, resp.List)
	out := make([]marketdata.DailyBar, 0, len(bars))
	for _, b := range bars {
		d := b.Time.In(timeutil.CN).Format(timeutil.DateLayout)
		if d < startDate || d > endDate {
			continue
		}
		out = append(out, b)
	}
	return out, nil
}

// toDailyBars 统一换算：价格元、成交量手、成交额元。
func toDailyBars(code string, list []tdxlib.Kline) []marketdata.DailyBar {
	out := make([]marketdata.DailyBar, 0, len(list))
	for _, k := range list {
		ts, err := parseKlineTime(k.Time)
		if err != nil {
			continue
		}
		amount := 0.0
		if k.Amount != nil {
			amount = *k.Amount
		}
		out = append(out, marketdata.DailyBar{
			Code: code, Time: ts,
			Open: k.Open, High: k.High, Low: k.Low, Close: k.Close,
			Volume: sharesToLots(k.Volume), Amount: amount,
		})
	}
	return out
}

// sharesToLots 最小单位（股/份/张）→ 手（v1 口径）。
//
// 实测 v1/v2 比值：股票、ETF、LOF 均为 100（可转债样本无数据，未证实）。
func sharesToLots(v int64) int64 { return v / 100 }

func klineDate(k tdxlib.Kline) string {
	if len(k.Time) >= 10 {
		// v2 给的是 YYYY-MM-DD，本项目其余日期都是紧凑 YYYYMMDD。
		return strings.ReplaceAll(k.Time[:10], "-", "")
	}
	return k.Time
}

func parseKlineTime(raw string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, timeutil.CN); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("tdx: 无法解析时间 %q", raw)
}

// 能力断言：业务模块应按需接收小接口，而不是整个适配器。
var (
	_ marketdata.QuoteProvider       = (*Provider)(nil)
	_ marketdata.KlineProvider       = (*Provider)(nil)
	_ marketdata.InstrumentProvider  = (*Provider)(nil)
	_ marketdata.KlineRangeProvider  = (*Provider)(nil)
	_ marketdata.IndexAmountProvider = (*Provider)(nil)
	_ marketdata.Closer              = (*Provider)(nil)
)

func toProtocolExchange(ex marketdata.Exchange) (protocol.Exchange, error) {
	switch ex {
	case marketdata.ExchangeSH:
		return protocol.ExchangeSH, nil
	case marketdata.ExchangeSZ:
		return protocol.ExchangeSZ, nil
	case marketdata.ExchangeBJ:
		return 0, fmt.Errorf("tdx: 已按规则排除北交所/北证/新三板")
	default:
		return 0, fmt.Errorf("tdx: 不支持的交易所 %q", ex)
	}
}
