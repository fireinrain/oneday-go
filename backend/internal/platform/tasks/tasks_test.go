package tasks

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testClock 是并发安全的测试时钟（worker 与测试主协程都会读）。
type testClock struct{ ns atomic.Int64 }

func (c *testClock) now() time.Time  { return time.Unix(0, c.ns.Load()) }
func (c *testClock) set(t time.Time) { c.ns.Store(t.UnixNano()) }

func newTestManager(t *testing.T, cfg Config) *Manager {
	t.Helper()
	m := NewManager(cfg)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = m.Shutdown(ctx)
	})
	return m
}

func TestSubmitAndGet(t *testing.T) {
	m := newTestManager(t, DefaultConfig())
	done := make(chan struct{})
	id, err := m.Submit(context.Background(), SubmitOptions{Kind: "test"}, func(context.Context) (any, error) {
		close(done)
		return map[string]any{"n": 1}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 16 {
		t.Fatalf("task id = %q, want 16 hex chars", id)
	}
	<-done
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, ok := m.Get(id)
	if !ok || task.Status != StatusDone || task.Finished == nil {
		t.Fatalf("task = %+v, ok=%v", task, ok)
	}
	if task.Result.(map[string]any)["n"] != 1 {
		t.Fatalf("result = %v", task.Result)
	}
}

func TestSubmitError(t *testing.T) {
	m := newTestManager(t, DefaultConfig())
	id, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
		return nil, errors.New("boom")
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _ := m.Get(id)
	if task.Status != StatusError || task.Error == nil || *task.Error != "任务执行失败，请稍后重试" {
		t.Fatalf("task = %+v", task)
	}
}

func TestTaskStatusHidesRawErrorDetails(t *testing.T) {
	m := newTestManager(t, DefaultConfig())
	id, err := m.Submit(context.Background(), SubmitOptions{Kind: "test"}, func(context.Context) (any, error) {
		return nil, errors.New(`open /var/lib/oneday/stock.db: permission denied; dsn=postgres://root:secret@db:5432/prod`)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _ := m.Get(id)
	if task.Status != StatusError || task.Error == nil {
		t.Fatalf("task = %+v", task)
	}
	if *task.Error != "任务执行失败，请稍后重试" {
		t.Fatalf("task error = %q", *task.Error)
	}
	for _, leaked := range []string{"/var/lib", "postgres://", "secret", "permission denied"} {
		if strings.Contains(*task.Error, leaked) {
			t.Fatalf("task error leaked %q: %s", leaked, *task.Error)
		}
	}
}

func TestWorkerConcurrencyLimit(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Workers = 2
	cfg.QueueSize = 20
	m := newTestManager(t, cfg)

	var running, peak int32
	release := make(chan struct{})
	ids := make([]TaskID, 0, 10)
	for i := 0; i < 10; i++ {
		id, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
			cur := atomic.AddInt32(&running, 1)
			for {
				old := atomic.LoadInt32(&peak)
				if cur <= old || atomic.CompareAndSwapInt32(&peak, old, cur) {
					break
				}
			}
			<-release
			atomic.AddInt32(&running, -1)
			return "ok", nil
		})
		if err != nil {
			t.Fatalf("submit %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	time.Sleep(100 * time.Millisecond)
	if got := atomic.LoadInt32(&peak); got > 2 {
		t.Fatalf("并发数 = %d, 上限 2", got)
	}
	close(release)
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if task, ok := m.Get(id); !ok || task.Status != StatusDone {
			t.Fatalf("task %s = %+v", id, task)
		}
	}
}

func TestQueueFull(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Workers = 1
	cfg.QueueSize = 1
	m := newTestManager(t, cfg)

	release := make(chan struct{})
	block := func(context.Context) (any, error) { <-release; return nil, nil }
	// 第一个被 worker 取走并阻塞，第二个占满队列。
	if _, err := m.Submit(context.Background(), SubmitOptions{}, block); err != nil {
		t.Fatal(err)
	}
	// 等 worker 取走第一个任务。
	deadline := time.Now().Add(2 * time.Second)
	for m.Pending() < 1 || len(m.queue) != 0 {
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
		if len(m.queue) == 0 && m.Pending() >= 1 {
			break
		}
	}
	if _, err := m.Submit(context.Background(), SubmitOptions{}, block); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Submit(context.Background(), SubmitOptions{}, block); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("第三个任务应队列满, got %v", err)
	}
	close(release)
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestShutdownRejectsAndDrains(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Workers = 2
	cfg.QueueSize = 10
	cfg.ShutdownGracePeriod = time.Second
	m := NewManager(cfg)

	release := make(chan struct{})
	var done int32
	for i := 0; i < 4; i++ {
		if _, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
			<-release
			atomic.AddInt32(&done, 1)
			return nil, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(30 * time.Millisecond)
	go func() {
		time.Sleep(30 * time.Millisecond)
		close(release)
	}()

	shutErr := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		shutErr <- m.Shutdown(ctx)
	}()

	// 关闭开始后（短等待确保进入 Shutdown），Submit 必须返回 ErrClosed。
	deadline := time.Now().Add(time.Second)
	for {
		if _, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) { return nil, nil }); err != nil {
			if !errors.Is(err, ErrClosed) {
				t.Fatalf("Shutdown 期间 Submit = %v, want ErrClosed", err)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Shutdown 后仍可 Submit")
		}
		time.Sleep(time.Millisecond)
	}
	if err := <-shutErr; err != nil {
		t.Fatalf("Shutdown = %v", err)
	}
	if atomic.LoadInt32(&done) != 4 {
		t.Fatalf("已接纳任务未全部执行: done=%d", done)
	}
}

func TestShutdownTimeoutCancelsAndReports(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Workers = 1
	cfg.ShutdownGracePeriod = 50 * time.Millisecond
	m := NewManager(cfg)

	canceled := make(chan struct{})
	started := make(chan struct{})
	if _, err := m.Submit(context.Background(), SubmitOptions{}, func(ctx context.Context) (any, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		// 模拟忽略取消片刻，触发 Shutdown 超时。
		time.Sleep(300 * time.Millisecond)
		return nil, ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := m.Shutdown(ctx)
	if err == nil {
		t.Fatal("应返回关闭超时错误")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("超时后应取消任务 Context")
	}
	if _, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) { return nil, nil }); !errors.Is(err, ErrClosed) {
		t.Fatalf("Shutdown 后 Submit = %v", err)
	}
}

func TestTaskTimeout(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TaskTimeout = 30 * time.Millisecond
	m := newTestManager(t, cfg)

	id, err := m.Submit(context.Background(), SubmitOptions{}, func(ctx context.Context) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, ok := m.Get(id)
	if !ok || task.Status != StatusError || task.Error == nil {
		t.Fatalf("task = %+v", task)
	}
}

func TestBackupTimeout(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TaskTimeout = 30 * time.Millisecond
	m := newTestManager(t, cfg)

	id, err := m.Submit(context.Background(), SubmitOptions{}, func(ctx context.Context) (any, error) {
		<-ctx.Done()
		return "partial", nil // 忽略错误，但 ctx 已超时 → 仍应标记失败
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _ := m.Get(id)
	if task.Status != StatusError || task.Error == nil {
		t.Fatalf("task = %+v", task)
	}
}

func TestPanicRecoverWorkerContinues(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Workers = 1
	m := newTestManager(t, cfg)

	bad, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
		panic("boom")
	})
	if err != nil {
		t.Fatal(err)
	}
	good, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
		return "ok", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if task, _ := m.Get(bad); task.Status != StatusError || task.Error == nil {
		t.Fatalf("panic task = %+v", task)
	}
	if task, _ := m.Get(good); task.Status != StatusDone || task.Result != "ok" {
		t.Fatalf("following task = %+v", task)
	}
}

func TestPruneByTTL(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ResultTTL = time.Minute
	m := newTestManager(t, cfg)
	base := time.Unix(1_700_000_000, 0)
	clk := &testClock{}
	clk.set(base)
	m.SetNow(clk.now)

	id, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) { return "x", nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Get(id); !ok {
		t.Fatal("任务应存在")
	}

	// 超过 TTL 后，下一次 Submit 触发惰性清理。
	clk.set(base.Add(2 * time.Minute))
	if _, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Get(id); ok {
		t.Fatal("过期任务应被清理")
	}
}

func TestMaxRetainedTasksKeepsNewestTerminal(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRetainedTasks = 2
	m := newTestManager(t, cfg)

	base := time.Unix(1_700_000_000, 0)
	clk := &testClock{}
	clk.set(base)
	m.SetNow(clk.now)

	ids := make([]TaskID, 0, 4)
	release := make(chan struct{})
	// 第一个任务保持运行中，不应被清理。
	running, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
		<-release
		return "run", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ids = append(ids, running)
	for i := 0; i < 3; i++ {
		clk.set(base.Add(time.Duration(i+1) * time.Second))
		id, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
			return i, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		// 等待该任务完成（不要用 Wait：运行中的任务还在阻塞）。
		deadline := time.Now().Add(2 * time.Second)
		for {
			if task, ok := m.Get(id); ok && task.Status != StatusRunning && task.Status != StatusQueued {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("任务未在期望时间内完成")
			}
			time.Sleep(time.Millisecond)
		}
	}
	if _, ok := m.Get(running); !ok {
		t.Fatal("运行中的任务不应被清理")
	}
	if m.Len() > 2 {
		t.Fatalf("保留任务数 = %d, 上限 2", m.Len())
	}
	if _, ok := m.Get(ids[1]); ok {
		t.Fatal("最旧的终态任务应被清理")
	}
	close(release)
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentSubmitGetShutdown(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Workers = 4
	cfg.QueueSize = 64
	m := NewManager(cfg)

	var wg sync.WaitGroup
	var accepted, completed int64
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				id, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
					atomic.AddInt64(&completed, 1)
					return "ok", nil
				})
				if err == nil {
					atomic.AddInt64(&accepted, 1)
					_, _ = m.Get(id)
				}
			}
		}()
	}
	time.Sleep(2 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	shutErr := make(chan error, 1)
	go func() { shutErr <- m.Shutdown(ctx) }()
	wg.Wait()
	if err := <-shutErr; err != nil {
		t.Fatalf("Shutdown = %v", err)
	}
	if accepted == 0 {
		t.Fatal("应至少接纳一个任务")
	}
	if atomic.LoadInt64(&completed) != atomic.LoadInt64(&accepted) {
		t.Fatalf("已接纳 %d 个任务，但只执行了 %d 个", accepted, completed)
	}
}

func TestGetReturnsIndependentSnapshot(t *testing.T) {
	m := newTestManager(t, DefaultConfig())
	id, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
		return map[string]any{"items": []map[string]any{{"code": "600000"}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	first, _ := m.Get(id)
	res := first.Result.(map[string]any)
	res["items"].([]map[string]any)[0]["code"] = "HACK"
	second, _ := m.Get(id)
	if second.Result.(map[string]any)["items"].([]map[string]any)[0]["code"] != "600000" {
		t.Fatal("修改 Get 返回值不应影响任务记录")
	}
}

func TestWaitContextCancel(t *testing.T) {
	m := newTestManager(t, DefaultConfig())
	block := make(chan struct{})
	if _, err := m.Submit(context.Background(), SubmitOptions{}, func(context.Context) (any, error) {
		<-block
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := m.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait = %v, want deadline exceeded", err)
	}
	close(block)
}

func TestTaskIDFormat(t *testing.T) {
	id := newID()
	if len(id) != 16 {
		t.Fatalf("task id = %q, want 16 hex chars", id)
	}
	if _, err := hex.DecodeString(id); err != nil {
		t.Fatalf("task id 不是十六进制: %v", err)
	}
}

func TestQueuedStatus(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Workers = 1
	cfg.QueueSize = 4
	m := newTestManager(t, cfg)

	release := make(chan struct{})
	started := make(chan struct{})
	first, err := m.Submit(context.Background(), SubmitOptions{Kind: "first"}, func(context.Context) (any, error) {
		close(started)
		<-release
		return "first", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	second, err := m.Submit(context.Background(), SubmitOptions{Kind: "second"}, func(context.Context) (any, error) {
		return "second", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if task, _ := m.Get(first); task.Status != StatusRunning {
		t.Fatalf("first status = %s, want running", task.Status)
	}
	if task, _ := m.Get(second); task.Status != StatusQueued {
		t.Fatalf("second status = %s, want queued", task.Status)
	}
	close(release)
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if task, _ := m.Get(second); task.Status != StatusDone {
		t.Fatalf("second status = %s, want done", task.Status)
	}
}

func TestSubmitTimeoutOption(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TaskTimeout = time.Hour
	m := newTestManager(t, cfg)

	id, err := m.Submit(context.Background(), SubmitOptions{Timeout: 30 * time.Millisecond},
		func(ctx context.Context) (any, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _ := m.Get(id)
	if task.Status != StatusError || task.Error == nil || !strings.Contains(*task.Error, "任务超时") {
		t.Fatalf("task = %+v", task)
	}
}

func TestSanitizeErrorText(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"boom", "boom"},
		{"login failed: password=admin123", "login failed: password=***"},
		{"token: abc.def", "token=***"},
		{"api_key=sk-12345&x=1", "api_key=***"},
		{"Authorization: Bearer eyJhbGciOi.payload.sig", "Authorization=***"},
		{"GET https://user:pass@example.com/a", "GET https://***:***@example.com/a"},
		{"postgres://root:secret@127.0.0.1:5432/ffs", "postgres://***:***@127.0.0.1:5432/ffs"},
		{`{"password":"x","api_key":"y"}`, `{password=***,api_key=***}`},
	}
	for _, tc := range cases {
		got := sanitizeErrorText(errors.New(tc.in))
		if got != tc.want {
			t.Errorf("sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	long := strings.Repeat("a", 800)
	if got := sanitizeErrorText(errors.New(long)); len(got) != 500 {
		t.Errorf("len = %d, want 500", len(got))
	}
}
