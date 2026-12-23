package tdx

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/injoyai/tdx/protocol"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// fakeClient 实现 marketClient，用于离线测试。
type fakeClient struct {
	codes      map[protocol.Exchange]*protocol.CodeResp
	quotes     protocol.QuotesResp
	quoteErr   error
	klineDay   *protocol.KlineResp
	klineUntil *protocol.KlineResp
	indexUntil *protocol.KlineResp
	closed     bool
}

func (f *fakeClient) GetCodeAll(ex protocol.Exchange) (*protocol.CodeResp, error) {
	return f.codes[ex], nil
}

func (f *fakeClient) GetQuote(codes ...string) (protocol.QuotesResp, error) {
	if f.quoteErr != nil {
		return nil, f.quoteErr
	}
	return f.quotes, nil
}

func (f *fakeClient) GetKlineDay(string, uint16, uint16) (*protocol.KlineResp, error) {
	return f.klineDay, nil
}

func (f *fakeClient) GetKlineDayUntil(_ string, pred func(*protocol.Kline) bool) (*protocol.KlineResp, error) {
	list := f.klineUntil.List
	for i := len(list) - 1; i >= 0; i-- {
		if pred(list[i]) {
			return &protocol.KlineResp{Count: uint16(len(list) - i), List: list[i:]}, nil
		}
	}
	return f.klineUntil, nil
}

func (f *fakeClient) GetIndexDayUntil(string, func(*protocol.Kline) bool) (*protocol.KlineResp, error) {
	return f.indexUntil, nil
}

func (f *fakeClient) CloseAll() error {
	f.closed = true
	return nil
}

func bar(date string, close, amount float64) *protocol.Kline {
	ts, _ := time.ParseInLocation("20060102", date, timeutil.CN)
	return &protocol.Kline{
		Time: ts, Open: protocol.Price(int64((close - 0.2) * 1000)),
		High:  protocol.Price(int64((close + 0.3) * 1000)),
		Low:   protocol.Price(int64((close - 0.4) * 1000)),
		Close: protocol.Price(int64(close * 1000)), Amount: protocol.Price(int64(amount * 1000)),
		Volume: 1000,
	}
}

func fakeProvider(f *fakeClient) *Provider {
	p := New("")
	p.dial = func(context.Context) (marketClient, error) { return f, nil }
	return p
}

func TestCodes(t *testing.T) {
	f := &fakeClient{codes: map[protocol.Exchange]*protocol.CodeResp{
		protocol.ExchangeSH: {List: []*protocol.Code{{Name: "浦发银行", Code: "600000"}}},
		protocol.ExchangeSZ: {List: []*protocol.Code{{Name: "平安银行", Code: "000001"}}},
		protocol.ExchangeBJ: {List: []*protocol.Code{{Name: "北交", Code: "830001"}}},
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
	f := &fakeClient{quotes: protocol.QuotesResp{
		{Code: "600000", Kline: bar("20260105", 10.5, 1e8)},
	}}
	p := fakeProvider(f)
	got, err := p.Quotes(context.Background(), "600000")
	if err != nil || len(got) != 1 {
		t.Fatalf("Quotes = %v, %v", got, err)
	}
	if got[0].Last != 10.5 || got[0].High != 10.8 || got[0].Amount != 1e8 {
		t.Fatalf("quote = %+v", got[0])
	}

	f.quoteErr = errors.New("down")
	if _, err := p.Quotes(context.Background(), "600000"); err == nil {
		t.Fatal("应传播数据源错误")
	}
}

func TestDailyKline(t *testing.T) {
	f := &fakeClient{klineDay: &protocol.KlineResp{List: []*protocol.Kline{
		bar("20260105", 10.5, 1e8), bar("20260106", 11.0, 2e8),
	}}}
	p := fakeProvider(f)
	got, err := p.DailyKline(context.Background(), "600000", 0, 2)
	if err != nil || len(got) != 2 || got[1].Close != 11.0 || got[0].Amount != 1e8 {
		t.Fatalf("DailyKline = %v, %v", got, err)
	}
	if _, err := p.DailyKline(context.Background(), "600000", -1, 2); err == nil {
		t.Fatal("非法范围应报错")
	}
}

func TestDailyKlineRange(t *testing.T) {
	f := &fakeClient{klineUntil: &protocol.KlineResp{List: []*protocol.Kline{
		bar("20260105", 10.0, 1e8), bar("20260106", 11.0, 1e8), bar("20260107", 12.0, 1e8),
	}}}
	p := fakeProvider(f)
	got, err := p.DailyKlineRange(context.Background(), "600000", "20260106", "20260107")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Time.In(timeutil.CN).Format("20060102") != "20260106" {
		t.Fatalf("DailyKlineRange = %v", got)
	}
}

func TestIndexAmount(t *testing.T) {
	f := &fakeClient{indexUntil: &protocol.KlineResp{List: []*protocol.Kline{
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
	f := &fakeClient{codes: map[protocol.Exchange]*protocol.CodeResp{
		protocol.ExchangeSH: {List: []*protocol.Code{{Code: "600000"}}},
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
		t.Fatal("Close 应调用 CloseAll")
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

// TestIndexAmountIntegration 需要真实通达信行情服务器；默认跳过。
// 运行：TDX_INTEGRATION=1 go test ./internal/platform/marketdata/tdx -run TestIndexAmountIntegration -v
func TestIndexAmountIntegration(t *testing.T) {
	if os.Getenv("TDX_INTEGRATION") != "1" {
		t.Skip("设置 TDX_INTEGRATION=1 运行真实行情测试")
	}
	p := New(os.Getenv("TDX_ADDR"))
	defer func() { _ = p.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	now := time.Now().In(timeutil.CN)
	found := false
	for i := 1; i <= 14 && !found; i++ {
		d := now.AddDate(0, 0, -i).Format(timeutil.DateLayout)
		v, err := p.IndexAmount(ctx, "sh000001", d)
		if err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		if v != nil && *v > 0 {
			found = true
			t.Logf("%s 上证指数成交额 = %.0f 元", d, *v)
		}
	}
	if !found {
		t.Fatal("近 14 天未取到指数成交额")
	}
}
