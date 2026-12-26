package cache

import (
	"context"
	"encoding/json"
	"errors"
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

// 首个调用者（leader）取消等待不应取消共享回源，其他 waiter 仍能拿到结果。
func TestSingleFlightLeaderCancelDoesNotCancelLoader(t *testing.T) {
	c, _ := newTestCache(t)
	release := make(chan struct{})
	var calls int32
	fn := func(ctx context.Context) (any, error) {
		atomic.AddInt32(&calls, 1)
		<-release
		return "value", nil
	}

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderErr := make(chan error, 1)
	go func() {
		_, err := c.GetOrSet(leaderCtx, "api:test/sf-leader:1", time.Minute, fn)
		leaderErr <- err
	}()
	// 等 leader 进入回源。
	for atomic.LoadInt32(&calls) == 0 {
		time.Sleep(time.Millisecond)
	}
	cancelLeader()
	if err := <-leaderErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("leader err = %v, want canceled", err)
	}

	// 第二个 waiter 继续等待共享回源。
	type res struct {
		v   any
		err error
	}
	waiter := make(chan res, 1)
	go func() {
		v, err := c.GetOrSet(context.Background(), "api:test/sf-leader:1", time.Minute, fn)
		waiter <- res{v, err}
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	got := <-waiter
	if got.err != nil || got.v != "value" {
		t.Fatalf("waiter = %v, %v", got.v, got.err)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

// 非 leader 的 waiter 取消不影响共享回源与 leader。
func TestSingleFlightFollowerCancel(t *testing.T) {
	c, _ := newTestCache(t)
	release := make(chan struct{})
	var calls int32
	fn := func(context.Context) (any, error) {
		atomic.AddInt32(&calls, 1)
		<-release
		return "value", nil
	}

	leader := make(chan any, 1)
	go func() {
		v, _ := c.GetOrSet(context.Background(), "api:test/sf-follower:1", time.Minute, fn)
		leader <- v
	}()
	for atomic.LoadInt32(&calls) == 0 {
		time.Sleep(time.Millisecond)
	}
	followerCtx, cancelFollower := context.WithCancel(context.Background())
	followerErr := make(chan error, 1)
	go func() {
		_, err := c.GetOrSet(followerCtx, "api:test/sf-follower:1", time.Minute, fn)
		followerErr <- err
	}()
	time.Sleep(10 * time.Millisecond)
	cancelFollower()
	if err := <-followerErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("follower err = %v", err)
	}
	close(release)
	if v := <-leader; v != "value" {
		t.Fatalf("leader = %v", v)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("calls = %d", calls)
	}
}

// 所有 waiter 取消后，已启动的共享回源仍会跑完并写入缓存（明确策略）。
func TestSingleFlightAllWaitersCancelStillCaches(t *testing.T) {
	c, mr := newTestCache(t)
	release := make(chan struct{})
	var calls int32
	fn := func(context.Context) (any, error) {
		atomic.AddInt32(&calls, 1)
		<-release
		return "value", nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := c.GetOrSet(ctx, "api:test/sf-all:1", time.Minute, fn)
		done <- err
	}()
	for atomic.LoadInt32(&calls) == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	close(release)

	// 等共享回源写入缓存。
	deadline := time.Now().Add(2 * time.Second)
	for !mr.Exists("api:test/sf-all:1") {
		if time.Now().After(deadline) {
			t.Fatal("共享回源未写入缓存")
		}
		time.Sleep(5 * time.Millisecond)
	}
	v, err := c.GetOrSet(context.Background(), "api:test/sf-all:1", time.Minute, fn)
	if err != nil || v != "value" || atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("后续读取 = %v %v calls=%d", v, err, calls)
	}
}

// 共享回源有独立超时上限。
func TestSingleFlightLoaderTimeout(t *testing.T) {
	mr := miniredis.RunT(t)
	cfg := DefaultConfig()
	cfg.Addr = mr.Addr()
	cfg.LoaderTimeout = 50 * time.Millisecond
	c := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer c.Close()

	_, err := c.GetOrSet(context.Background(), "api:test/timeout:1", time.Minute,
		func(ctx context.Context) (any, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}

// Cache.Close 取消在途回源，且之后不再接收新的共享回源。
func TestCloseCancelsLoaderAndRejectsNew(t *testing.T) {
	c, _ := newTestCache(t)
	started := make(chan struct{})
	loaderErr := make(chan error, 1)
	go func() {
		v, err := c.GetOrSet(context.Background(), "api:test/close:1", time.Minute,
			func(ctx context.Context) (any, error) {
				close(started)
				<-ctx.Done()
				return nil, ctx.Err()
			})
		_ = v
		loaderErr <- err
	}()
	<-started

	if err := c.Close(); err != nil && !errors.Is(err, context.Canceled) {
		// go-redis Close 通常返回 nil；其它错误才失败。
		t.Fatalf("Close = %v", err)
	}
	select {
	case err := <-loaderErr:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("在途回源 err = %v, want canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close 未取消在途回源")
	}

	called := false
	if _, err := c.GetOrSet(context.Background(), "api:test/close:2", time.Minute,
		func(context.Context) (any, error) {
			called = true
			return "v", nil
		}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Close 后 GetOrSet err = %v, want ErrClosed", err)
	}
	if called {
		t.Fatal("Close 后不应执行 loader")
	}
}

// 回源超时后，所有 waiter 收到同一个归一化错误。
func TestSingleFlightLoaderTimeoutSharedError(t *testing.T) {
	mr := miniredis.RunT(t)
	cfg := DefaultConfig()
	cfg.Addr = mr.Addr()
	cfg.LoaderTimeout = 60 * time.Millisecond
	c := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer c.Close()

	var calls int32
	started := make(chan struct{})
	fn := func(ctx context.Context) (any, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			close(started)
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}

	const n = 5
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			_, err := c.GetOrSet(context.Background(), "api:test/sf-timeout:1", time.Minute, fn)
			errs <- err
		}()
	}
	<-started
	for i := 0; i < n; i++ {
		if err := <-errs; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("waiter err = %v, want deadline exceeded", err)
		}
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestGetOrSetJSONStoresRawAndHitsWithoutReencode(t *testing.T) {
	c, mr := newTestCache(t)
	ctx := context.Background()
	var calls int32
	fn := func(context.Context) (any, error) {
		atomic.AddInt32(&calls, 1)
		return map[string]any{"rows": []int{1, 2, 3}, "name": "测试"}, nil
	}
	raw1, err := c.GetOrSetJSON(ctx, "api:test/raw:1", time.Minute, fn)
	if err != nil {
		t.Fatal(err)
	}
	raw2, err := c.GetOrSetJSON(ctx, "api:test/raw:1", time.Minute, fn)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("命中缓存不应再次回源，calls = %d", calls)
	}
	if string(raw1) != string(raw2) || !json.Valid(raw1) {
		t.Fatalf("raw1=%s raw2=%s", raw1, raw2)
	}
	stored, err := mr.Get("api:test/raw:1")
	if err != nil {
		t.Fatal(err)
	}
	if stored != string(raw1) {
		t.Fatalf("Redis 中应直接存原始 JSON 字节: %s", stored)
	}

	// 未启用缓存时也应直接返回可嵌入响应信封的 JSON。
	c2 := New(DefaultConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	raw3, err := c2.GetOrSetJSON(ctx, "any", time.Minute, func(context.Context) (any, error) {
		return map[string]any{"ok": true}, nil
	})
	if err != nil || string(raw3) != `{"ok":true}` {
		t.Fatalf("disabled cache raw = %s, %v", raw3, err)
	}
}
