package hithink

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveIntegration 需要真实 API Key；默认跳过。
// 运行：HITHINK_API_KEY=... go test ./internal/platform/marketdata/hithink -run TestLiveIntegration -v
func TestLiveIntegration(t *testing.T) {
	key := os.Getenv("HITHINK_API_KEY")
	if key == "" {
		t.Skip("设置 HITHINK_API_KEY 运行真实接口测试")
	}
	c := New(key, 30*time.Second)
	ctx := context.Background()

	tickers, _, err := c.TickersSearch(ctx, "600519", "", "a-share", 1)
	if err != nil || len(tickers) == 0 {
		t.Fatalf("TickersSearch: %v", err)
	}
	t.Logf("search: %s %s", tickers[0].THSCode, tickers[0].Name)

	hot, _, err := c.HotStockList(ctx, "day", 3)
	if err != nil || len(hot) == 0 {
		t.Fatalf("HotStockList: %v", err)
	}
	t.Logf("hot[0]: %s %s rank=%d", hot[0].Ticker, hot[0].Name, hot[0].Rank)

	snaps, _, _, err := c.PriceSnapshots(ctx, []string{"600519.SH"}, 0, 0)
	if err != nil || len(snaps) == 0 {
		t.Fatalf("PriceSnapshots: %v", err)
	}
	t.Logf("600519 last=%.2f turnover=%.0f", snaps[0].LastPrice, snaps[0].Turnover)

	days, _, err := c.TradingDays(ctx)
	if err != nil || len(days) == 0 {
		t.Fatalf("TradingDays: %v", err)
	}
	t.Logf("trading days: %d (last %s)", len(days), days[len(days)-1].Date)
}
