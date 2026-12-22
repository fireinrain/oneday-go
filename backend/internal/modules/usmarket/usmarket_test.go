package usmarket

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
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

func fieldsWith(vals map[int]string) []string {
	f := make([]string, 46)
	for i, v := range vals {
		f[i] = v
	}
	return f
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestQuoteMapping(t *testing.T) {
	f := fieldsWith(map[int]string{
		1: "苹果", 3: "100", 30: "2026-01-05 16:00:00", 31: "1", 32: "1.2",
		33: "101", 34: "99", 37: "5000", 45: "500",
	})
	q := quote(f, "AAPL", "")
	if q["name"] != "苹果" || q["price"] != 100.0 || q["change"] != 1.0 || q["pct"] != 1.2 {
		t.Fatalf("quote = %v", q)
	}
	if q["high"] != 101.0 || q["low"] != 99.0 || q["amount"] != 5000.0 {
		t.Fatalf("quote = %v", q)
	}
	if q["market_cap"] != 500e8 || q["updated_at"] != "2026-01-05 16:00:00" {
		t.Fatalf("quote = %v", q)
	}

	empty := quote(nil, "MSFT", "")
	if empty["name"] != "MSFT" || empty["price"] != nil || empty["updated_at"] != nil {
		t.Fatalf("empty = %v", empty)
	}
	if idx := quote(f, "DJI", "道琼斯"); idx["name"] != "道琼斯" {
		t.Fatalf("index name = %v", idx["name"])
	}
}

func countStocks(v any) int {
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
	svc := NewService(newTestCache(t))

	svc.WithQuoteSource(func(_ context.Context, batch []string) (map[string][]string, error) {
		out := map[string][]string{}
		if contains(batch, "AAPL") {
			out["AAPL"] = fieldsWith(map[int]string{1: "苹果", 3: "100", 30: "2026-01-05 16:00:00", 32: "1.2", 37: "5000"})
		}
		if contains(batch, "MSFT") {
			out["MSFT"] = fieldsWith(map[int]string{1: "微软", 3: "200", 30: "2026-01-05 17:00:00", 32: "-0.5", 37: "9000"})
		}
		return out, nil
	})

	data := svc.Snapshot(ctx)
	stocks := data["stocks"].([]map[string]any)
	if len(stocks) != 2 || stocks[0]["code"] != "MSFT" {
		t.Fatalf("stocks = %v（应按成交额降序）", stocks)
	}
	if data["pool_size"] != 312 {
		t.Fatalf("pool_size = %v", data["pool_size"])
	}
	breadth := data["breadth"].(map[string]any)
	if breadth["up"] != 1 || breadth["down"] != 1 || breadth["avg_pct"] != 0.35 {
		t.Fatalf("breadth = %v", breadth)
	}
	if data["updated_at"] != "2026-01-05 17:00:00" {
		t.Fatalf("updated_at = %v", data["updated_at"])
	}
	if data["source"] != "tencent" || data["error"] != nil {
		t.Fatalf("meta = %v", data)
	}
	if hot := data["hot"].([]map[string]any); len(hot) != 2 {
		t.Fatalf("hot = %v", hot)
	}
	if idx := data["indices"].([]map[string]any); len(idx) != 4 || idx[0]["name"] != "道琼斯" {
		t.Fatalf("indices = %v", idx)
	}

	// 源抓空 → last_good 兜底
	svc.WithQuoteSource(func(context.Context, []string) (map[string][]string, error) { return nil, nil })
	stale := svc.Snapshot(ctx)
	if stale["stale"] != true || !strings.Contains(stale["error"].(string), "上次成功快照") {
		t.Fatalf("stale = %v", stale)
	}
	if countStocks(stale["stocks"]) != 2 {
		t.Fatalf("fallback stocks = %v", stale["stocks"])
	}

	// 无 last_good
	svc2 := NewService(newTestCache(t)).WithQuoteSource(
		func(context.Context, []string) (map[string][]string, error) { return nil, nil })
	third := svc2.Snapshot(ctx)
	if third["stale"] != false || !strings.Contains(third["error"].(string), "无历史快照") {
		t.Fatalf("third = %v", third)
	}
}
