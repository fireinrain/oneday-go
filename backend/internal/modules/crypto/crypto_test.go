package crypto

import (
	"context"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

func newTestCache(t *testing.T) *cache.Cache {
	t.Helper()
	mr := miniredis.RunT(t)
	cfg := cache.DefaultConfig()
	cfg.Addr = mr.Addr()
	c := cache.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestCoinMapping(t *testing.T) {
	svc := NewService(nil)
	row := map[string]any{
		"symbol": "BTC", "name": "Bitcoin", "rank": "1",
		"price_usd": "100", "percent_change_24h": "10", "volume24": "1000",
		"csupply": "10", "market_cap_usd": "1000",
		"percent_change_1h": "1", "percent_change_7d": "5",
	}
	gate := map[string]any{"last": "200", "change_percentage": "20", "quote_volume": "999"}

	got := svc.coin(row, "stamp", gate)
	if got["price"] != 200.0 || got["market_cap"] != 2000.0 || got["pct"] != 20.0 {
		t.Fatalf("gate 覆盖 = %v", got)
	}
	if got["amount"] != 1000.0 {
		t.Fatalf("成交额应保持 CoinLore 口径: %v", got["amount"])
	}
	if ch, ok := got["change"].(float64); !ok || math.Abs(ch-33.33333333) > 1e-9 {
		t.Fatalf("change = %v", got["change"])
	}
	if got["rank"] != 1 {
		t.Fatalf("rank = %v", got["rank"])
	}

	// 缺 volume24 时用 Gate 的 quote_volume
	row2 := map[string]any{"symbol": "BTC"}
	for k, v := range row {
		row2[k] = v
	}
	delete(row2, "volume24")
	if c := svc.coin(row2, "stamp", gate); c["amount"] != 999.0 {
		t.Fatalf("amount = %v", c["amount"])
	}

	// 无 Gate：保持 CoinLore 原值
	plain := svc.coin(row, "stamp", nil)
	if plain["price"] != 100.0 || plain["market_cap"] != 1000.0 || plain["pct"] != 10.0 {
		t.Fatalf("plain = %v", plain)
	}
}

func TestGlobalOf(t *testing.T) {
	raw := []map[string]any{{
		"total_mcap": "1000000", "total_volume": "5000", "btc_d": "50", "eth_d": "20",
		"mcap_change": "1.5", "volume_change": "2", "coins_count": "300",
	}}
	g := globalOf(raw, "stamp").(map[string]any)
	if g["total_mcap"] != 1e6 || g["coins_count"] != 300 || g["btc_d"] != 50.0 {
		t.Fatalf("global = %v", g)
	}
	if globalOf(nil, "stamp") != nil {
		t.Fatal("空数据应返回 nil")
	}
}

func countCoins(v any) int {
	switch x := v.(type) {
	case []map[string]any:
		return len(x)
	case []any:
		return len(x)
	default:
		return -1
	}
}

func TestSnapshotAndFallback(t *testing.T) {
	ctx := context.Background()
	c := newTestCache(t)
	svc := NewService(c)
	svc.now = func() time.Time { return time.Date(2026, 1, 5, 10, 0, 0, 0, timeutil.CN) }

	rows := []map[string]any{
		{"symbol": "A", "price_usd": "10", "percent_change_24h": "10", "csupply": "1", "market_cap_usd": "500"},
		{"symbol": "B", "price_usd": "5", "percent_change_24h": "-5", "market_cap_usd": "900"},
	}
	globalFn := func(context.Context) ([]map[string]any, error) {
		return []map[string]any{{"total_mcap": "1000000", "coins_count": "100"}}, nil
	}
	gateFn := func(context.Context) (map[string]map[string]any, error) {
		return map[string]map[string]any{}, nil
	}

	svc.WithSources(func(context.Context) ([]map[string]any, error) { return rows, nil }, globalFn, gateFn)
	first := svc.Snapshot(ctx)
	coins := first["coins"].([]map[string]any)
	if len(coins) != 2 || coins[0]["code"] != "B" {
		t.Fatalf("排序 = %v", coins)
	}
	breadth := first["breadth"].(map[string]any)
	if breadth["up"] != 1 || breadth["down"] != 1 || breadth["avg_pct"] != 2.5 {
		t.Fatalf("breadth = %v", breadth)
	}
	if first["source"] != "coinlore" || first["error"] == nil {
		t.Fatalf("source/error = %v / %v", first["source"], first["error"])
	}
	if g := first["global"].(map[string]any); g["coins_count"] != 100 {
		t.Fatalf("global = %v", g)
	}

	// 行情源为空 → 回退 last_good 并标记 stale
	svc.WithSources(func(context.Context) ([]map[string]any, error) { return nil, nil }, globalFn, gateFn)
	second := svc.Snapshot(ctx)
	if second["stale"] != true {
		t.Fatalf("stale = %v", second["stale"])
	}
	if !strings.Contains(second["error"].(string), "上次成功快照") {
		t.Fatalf("error = %v", second["error"])
	}
	if countCoins(second["coins"]) != 2 {
		t.Fatalf("coins = %v", second["coins"])
	}

	// 新缓存：无 last_good
	svc2 := NewService(newTestCache(t)).WithSources(
		func(context.Context) ([]map[string]any, error) { return nil, nil }, globalFn, gateFn)
	third := svc2.Snapshot(ctx)
	if third["stale"] != false || !strings.Contains(third["error"].(string), "无历史快照") {
		t.Fatalf("third = %v", third)
	}
}
