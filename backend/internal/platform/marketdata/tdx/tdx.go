// Package tdx 实现基于通达信协议的行情数据源（首选数据源）。
package tdx

import (
	"context"
	"fmt"
	"sync"

	tdxlib "github.com/injoyai/tdx"
	"github.com/injoyai/tdx/protocol"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// marketClient 是适配器用到的通达信客户端能力（便于离线测试）。
type marketClient interface {
	GetCodeAll(protocol.Exchange) (*protocol.CodeResp, error)
	GetQuote(codes ...string) (protocol.QuotesResp, error)
	GetKlineDay(code string, start, count uint16) (*protocol.KlineResp, error)
	GetKlineDayUntil(code string, f func(k *protocol.Kline) bool) (*protocol.KlineResp, error)
	GetIndexDayUntil(code string, f func(k *protocol.Kline) bool) (*protocol.KlineResp, error)
	CloseAll() error
}

// Provider 通过通达信行情服务器提供数据。
// 连接按需建立并复用；addr 为空时从库内置服务器列表中随机选择。
type Provider struct {
	addr string

	mu     sync.Mutex
	client marketClient
	dial   func(ctx context.Context) (marketClient, error)
}

// New 创建通达信数据源。addr 形如 "124.71.187.122:7709"，为空表示自动选择。
func New(addr string) *Provider {
	p := &Provider{addr: addr}
	p.dial = func(ctx context.Context) (marketClient, error) {
		var (
			c   *tdxlib.Client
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
		if item == nil {
			continue
		}
		out = append(out, marketdata.Security{Code: item.Code, Name: item.Name, Exchange: ex})
	}
	return out, nil
}

// Quotes 返回实时盘口。
func (p *Provider) Quotes(ctx context.Context, codes ...string) ([]marketdata.Quote, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c, err := p.conn(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetQuote(codes...)
	if err != nil {
		return nil, fmt.Errorf("tdx: 获取盘口: %w", err)
	}
	out := make([]marketdata.Quote, 0, len(resp))
	for _, q := range resp {
		if q == nil || q.Kline == nil {
			continue
		}
		k := q.Kline
		out = append(out, marketdata.Quote{
			Code:   q.Code,
			Last:   k.Close.Float64(),
			Open:   k.Open.Float64(),
			High:   k.High.Float64(),
			Low:    k.Low.Float64(),
			Close:  k.Last.Float64(),
			Volume: k.Volume,
			Amount: k.Amount.Float64(),
			Time:   k.Time,
		})
	}
	return out, nil
}

// DailyKline 返回日 K 线。start 为偏移（0 表示从最新往前的起点），count 为条数。
func (p *Provider) DailyKline(ctx context.Context, code string, start, count int) ([]marketdata.DailyBar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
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
	out := make([]marketdata.DailyBar, 0, len(resp.List))
	for _, k := range resp.List {
		if k == nil {
			continue
		}
		out = append(out, marketdata.DailyBar{
			Code:   code,
			Time:   k.Time,
			Open:   k.Open.Float64(),
			High:   k.High.Float64(),
			Low:    k.Low.Float64(),
			Close:  k.Close.Float64(),
			Volume: k.Volume,
			Amount: k.Amount.Float64(),
		})
	}
	return out, nil
}

// Close 释放行情连接。
func (p *Provider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client == nil {
		return nil
	}
	err := p.client.CloseAll()
	p.client = nil
	return err
}

// IndexAmount 返回指数某日成交额（元）。找不到返回 nil。
// 通过逐页拉取日线并在目标日期处停止，避免全量历史传输。
func (p *Provider) IndexAmount(ctx context.Context, code, date string) (*float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c, err := p.conn(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetIndexDayUntil(code, func(k *protocol.Kline) bool {
		return k.Time.In(timeutil.CN).Format(timeutil.DateLayout) <= date
	})
	if err != nil {
		return nil, fmt.Errorf("tdx: 获取指数日线 %s: %w", code, err)
	}
	for _, k := range resp.List {
		if k.Time.In(timeutil.CN).Format(timeutil.DateLayout) != date {
			continue
		}
		v := k.Amount.Float64()
		if v <= 0 {
			return nil, nil
		}
		return &v, nil
	}
	return nil, nil
}

// DailyKlineRange 返回 [startDate, endDate] 的日线（升序）。
// 通过 GetKlineDayUntil 在目标起点处停止，避免全量历史传输。
func (p *Provider) DailyKlineRange(ctx context.Context, code, startDate, endDate string) ([]marketdata.DailyBar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c, err := p.conn(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetKlineDayUntil(code, func(k *protocol.Kline) bool {
		return k.Time.In(timeutil.CN).Format(timeutil.DateLayout) <= startDate
	})
	if err != nil {
		return nil, fmt.Errorf("tdx: 获取日线 %s: %w", code, err)
	}
	out := make([]marketdata.DailyBar, 0, len(resp.List))
	for _, k := range resp.List {
		d := k.Time.In(timeutil.CN).Format(timeutil.DateLayout)
		if d < startDate || d > endDate {
			continue
		}
		out = append(out, marketdata.DailyBar{
			Code: code, Time: k.Time,
			Open: k.Open.Float64(), High: k.High.Float64(),
			Low: k.Low.Float64(), Close: k.Close.Float64(),
			Volume: k.Volume, Amount: k.Amount.Float64(),
		})
	}
	return out, nil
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
		return protocol.ExchangeBJ, nil
	default:
		return 0, fmt.Errorf("tdx: 不支持的交易所 %q", ex)
	}
}
