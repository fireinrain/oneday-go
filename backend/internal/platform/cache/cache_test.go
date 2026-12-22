package cache

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func newTestCache(t *testing.T) (*Cache, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	cfg := DefaultConfig()
	cfg.Addr = mr.Addr()
	c := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	return c, mr
}

func TestKeyStableAndScopeAware(t *testing.T) {
	a := Key("api", "review/overview", map[string]any{"date": "20260101", "page": 1})
	b := Key("api", "review/overview", map[string]any{"page": 1, "date": "20260101"})
	if a != b {
		t.Fatalf("map 参数应按稳定顺序生成同一 key: %s != %s", a, b)
	}
	c := Key("api", "review/ladder", map[string]any{"date": "20260101", "page": 1})
	if a == c {
		t.Fatal("不同 scope 不应撞 key")
	}
	// 位置参数问题：不同参数值必须不同 key。
	d := Key("api", "review/overview", map[string]any{"date": "20260102", "page": 1})
	if a == d {
		t.Fatal("不同参数不应撞 key")
	}
}

func TestGetOrSetCachesValue(t *testing.T) {
	c, _ := newTestCache(t)
	ctx := context.Background()
	var calls int32
	fn := func(context.Context) (any, error) {
		atomic.AddInt32(&calls, 1)
		return map[string]any{"ok": true}, nil
	}

	v1, err := c.GetOrSet(ctx, "api:test/x:1", time.Minute, fn)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := c.GetOrSet(ctx, "api:test/x:1", time.Minute, fn)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("回源调用 = %d, want 1", calls)
	}
	if v1.(map[string]any)["ok"] != true || v2.(map[string]any)["ok"] != true {
		t.Fatalf("缓存值不一致: %v %v", v1, v2)
	}
}

func TestGetOrSetSingleFlight(t *testing.T) {
	c, _ := newTestCache(t)
	ctx := context.Background()
	var calls int32
	release := make(chan struct{})
	fn := func(context.Context) (any, error) {
		atomic.AddInt32(&calls, 1)
		<-release
		return "value", nil
	}

	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.GetOrSet(ctx, "api:test/sf:1", time.Minute, fn)
			errs <- err
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("并发回源 = %d, want 1", calls)
	}
}

func TestInvalidatePrefixBoundary(t *testing.T) {
	c, mr := newTestCache(t)
	ctx := context.Background()
	for _, k := range []string{"api:review/a:1", "api:review/b:2", "api:reviewx/c:3", "api:other/d:4"} {
		if err := mr.Set(k, "v"); err != nil {
			t.Fatal(err)
		}
	}
	n, err := c.InvalidatePrefix(ctx, "api:review")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("删除 = %d, want 2", n)
	}
	if !mr.Exists("api:reviewx/c:3") || !mr.Exists("api:other/d:4") {
		t.Fatal("边界外的 key 不应被删除")
	}
}

func TestBreakerFallsBack(t *testing.T) {
	mr := miniredis.RunT(t)
	cfg := DefaultConfig()
	cfg.Addr = mr.Addr()
	cfg.ProbeCooldown = time.Minute
	c := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer c.Close()
	ctx := context.Background()

	mr.Close() // Redis 不可用
	var calls int
	fn := func(context.Context) (any, error) {
		calls++
		return "fallback", nil
	}
	if v, err := c.GetOrSet(ctx, "k", time.Minute, fn); err != nil || v != "fallback" {
		t.Fatalf("应降级回源: %v %v", v, err)
	}
	if c.Available() {
		t.Fatal("失败后应进入冷却")
	}
	if _, err := c.GetOrSet(ctx, "k2", time.Minute, fn); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("冷却期内应直接回源, calls=%d", calls)
	}
}
