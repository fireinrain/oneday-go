package tdx

import (
	"context"
	"errors"
	"testing"
	"time"

	tdxlib "github.com/injoyai/tdx/v2"
	"github.com/injoyai/tdx/v2/protocol"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// fakeClient 实现 marketClient，用于离线测试。
type fakeClient struct {
	codes      map[protocol.Exchange]*tdxlib.CodeResp
	quotes     []tdxlib.Quote
	quoteErr   error
	klineDay   *tdxlib.KlineResp
	klineUntil *tdxlib.KlineResp
	closed     bool
}

func (f *fakeClient) GetCodeAll(ex protocol.Exchange) (*tdxlib.CodeResp, error) {
	return f.codes[ex], nil
}

func (f *fakeClient) GetQuote(codes ...string) ([]tdxlib.Quote, error) {
	if f.quoteErr != nil {
		return nil, f.quoteErr
	}
	return f.quotes, nil
}

func (f *fakeClient) GetKlineDay(string, uint16, uint16) (*tdxlib.KlineResp, error) {
	return f.klineDay, nil
}

func (f *fakeClient) GetKlineDayUntil(_ string, pred func(tdxlib.Kline) bool) (*tdxlib.KlineResp, error) {
	list := f.klineUntil.List
	for i := len(list) - 1; i >= 0; i-- {
		if pred(list[i]) {
			return &tdxlib.KlineResp{Count: len(list) - i, List: list[i:]}, nil
		}
	}
	return f.klineUntil, nil
}

func (f *fakeClient) Close() error {
	f.closed = true
	return nil
}

func bar(date string, close, amount float64) tdxlib.Kline {
	return tdxlib.Kline{
		Time:   date[:4] + "-" + date[4:6] + "-" + date[6:],
		Open:   close - 0.2,
		High:   close + 0.3,
		Low:    close - 0.4,
		Close:  close,
		Amount: &amount,
		Volume: 100000, // 股 → 1000 手
	}
}

func fakeProvider(f *fakeClient) *Provider {
	p := New("")
	p.dial = func(context.Context) (marketClient, error) { return f, nil }
	return p
}

func TestCodes(t *testing.T) {
	f := &fakeClient{codes: map[protocol.Exchange]*tdxlib.CodeResp{
		protocol.ExchangeSH: {List: []tdxlib.Code{{Instrument: protocol.Instrument{Code: "600000"}, Name: "浦发银行"}}},
		protocol.ExchangeSZ: {List: []tdxlib.Code{{Instrument: protocol.Instrument{Code: "000001"}, Name: "平安银行"}}},
		protocol.ExchangeBJ: {List: []tdxlib.Code{{Instrument: protocol.Instrument{Code: "830001"}, Name: "北交"}}},
	}}
	p := fakeProvider(f)
	got, err := p.Codes(context.Background(), marketdata.ExchangeSH)
	if err != nil || len(got) != 1 || got[0].Code != "600000" || got[0].Exchange != marketdata.ExchangeSH {
		t.Fatalf("Codes = %v, %v", got, err)
	}
	if _, err := p.Codes(context.Background(), marketdata.Exchange("us")); err == nil {
		t.Fatal("不支持的交易所应报错")
	}
}

func TestQuotes(t *testing.T) {
	pre := 10.0
	f := &fakeClient{quotes: []tdxlib.Quote{{
		Instrument: protocol.Instrument{Code: "600000"},
		Price:      10.5, Open: 10.2, High: 10.8, Low: 10.1, PreClose: pre, Volume: 100000,
		Standard: &protocol.Quote{Kline: &protocol.Kline{Amount: 1e8}},
	}}}
	p := fakeProvider(f)
	got, err := p.Quotes(context.Background(), "600000")
	if err != nil || len(got) != 1 {
		t.Fatalf("Quotes = %v, %v", got, err)
	}
	if got[0].Last != 10.5 || got[0].High != 10.8 || got[0].Amount != 1e8 || got[0].Volume != 1000 {
		t.Fatalf("quote = %+v", got[0])
	}

	f.quoteErr = errors.New("down")
	if _, err := p.Quotes(context.Background(), "600000"); err == nil {
		t.Fatal("应传播数据源错误")
	}
}

func TestDailyKline(t *testing.T) {
	f := &fakeClient{klineDay: &tdxlib.KlineResp{List: []tdxlib.Kline{
		bar("20260105", 10.5, 1e8), bar("20260106", 11.0, 2e8),
	}}}
	p := fakeProvider(f)
	got, err := p.DailyKline(context.Background(), "600000", 0, 2)
	if err != nil || len(got) != 2 || got[1].Close != 11.0 || got[0].Amount != 1e8 {
		t.Fatalf("DailyKline = %v, %v", got, err)
	}
	if got[0].Volume != 1000 {
		t.Fatalf("volume = %d, want 1000 手", got[0].Volume)
	}
	if got[0].Time.In(timeutil.CN).Format(timeutil.DateLayout) != "20260105" {
		t.Fatalf("time = %v", got[0].Time)
	}
	if _, err := p.DailyKline(context.Background(), "600000", -1, 2); err == nil {
		t.Fatal("非法范围应报错")
	}
}

func TestDailyKlineRange(t *testing.T) {
	f := &fakeClient{klineUntil: &tdxlib.KlineResp{List: []tdxlib.Kline{
		bar("20260105", 10.0, 1e8), bar("20260106", 11.0, 1e8), bar("20260107", 12.0, 1e8),
	}}}
	p := fakeProvider(f)
	got, err := p.DailyKlineRange(context.Background(), "600000", "20260106", "20260107")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Time.In(timeutil.CN).Format(timeutil.DateLayout) != "20260106" {
		t.Fatalf("DailyKlineRange = %v", got)
	}
}

func TestIndexAmount(t *testing.T) {
	f := &fakeClient{klineUntil: &tdxlib.KlineResp{List: []tdxlib.Kline{
		bar("20260105", 10.0, 1.2e8), bar("20260106", 11.0, 3.4e8),
	}}}
	p := fakeProvider(f)
	got, err := p.IndexAmount(context.Background(), "sh000001", "20260106")
	if err != nil || got == nil || *got != 3.4e8 {
		t.Fatalf("IndexAmount = %v, %v", got, err)
	}
	if v, err := p.IndexAmount(context.Background(), "sh000001", "20260108"); err != nil || v != nil {
		t.Fatalf("缺失日期应为 nil: %v, %v", v, err)
	}
}

func TestDialOnceAndClose(t *testing.T) {
	calls := 0
	f := &fakeClient{codes: map[protocol.Exchange]*tdxlib.CodeResp{
		protocol.ExchangeSH: {List: []tdxlib.Code{{Instrument: protocol.Instrument{Code: "600000"}}}},
	}}
	p := New("")
	p.dial = func(context.Context) (marketClient, error) {
		calls++
		return f, nil
	}
	_, _ = p.Codes(context.Background(), marketdata.ExchangeSH)
	_, _ = p.Codes(context.Background(), marketdata.ExchangeSH)
	if calls != 1 {
		t.Fatalf("dial calls = %d, want 1", calls)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if !f.closed {
		t.Fatal("Close 应关闭底层连接")
	}
	if err := p.Close(); err != nil {
		t.Fatalf("重复 Close: %v", err)
	}
}

func TestDialError(t *testing.T) {
	p := New("")
	p.dial = func(context.Context) (marketClient, error) { return nil, errors.New("no server") }
	if _, err := p.Codes(context.Background(), marketdata.ExchangeSH); err == nil {
		t.Fatal("拨号失败应返回错误")
	}
}

// 确保 time 依赖被使用（日期解析在 parseKlineTime）。
var _ = time.Now
