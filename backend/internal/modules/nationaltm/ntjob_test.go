package nationaltm

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNTJobManagerShutdownCancelsRunningJob(t *testing.T) {
	m := NewNTJobManager().SetRootContext(context.Background())
	started := make(chan struct{})
	res := m.Start("test", "sync", func(ctx context.Context) (any, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	id, _ := res["job_id"].(string)
	<-started

	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := m.Shutdown(sctx); err != nil {
		t.Fatalf("Shutdown = %v（应取消运行中的任务并等待退出）", err)
	}
	view, ok := m.Get(id)
	if !ok || view["status"] != "error" {
		t.Fatalf("被取消的任务应结束为 error: %v", view)
	}
}

func TestNTJobManagerKeepsJobsBounded(t *testing.T) {
	m := NewNTJobManager()
	m.mu.Lock()
	for i := 0; i < ntJobKeep+5; i++ {
		id := fmt.Sprintf("nt%d", i+1)
		m.jobs[id] = &NTJob{JobID: id, Status: "done"}
		m.order = append(m.order, id)
	}
	m.jobs["running"] = &NTJob{JobID: "running", Status: "running"}
	m.order = append(m.order, "running")
	m.pruneLocked()
	got := len(m.order)
	_, runningKept := m.jobs["running"]
	_, oldest := m.jobs["nt1"]
	m.mu.Unlock()

	if got != ntJobKeep || len(m.jobs) != ntJobKeep {
		t.Fatalf("prune 后应保留 %d 条: order=%d jobs=%d", ntJobKeep, got, len(m.jobs))
	}
	if !runningKept {
		t.Fatal("运行中的任务不应被淘汰")
	}
	if oldest {
		t.Fatal("最旧的已结束任务应被淘汰")
	}
}

// 并发 Start 只能启动一个运行中的任务，其余调用必须复用同一个 job_id。
func TestNTJobManagerConcurrentStartSingleFlight(t *testing.T) {
	const callers = 16
	m := NewNTJobManager().SetRootContext(context.Background())
	release := make(chan struct{})
	entered := make(chan struct{})
	var runs int32
	fn := func(ctx context.Context) (any, error) {
		atomic.AddInt32(&runs, 1)
		close(entered)
		select {
		case <-release:
			return map[string]any{"ok": true}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	startGate := make(chan struct{})
	results := make([]map[string]any, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-startGate
			results[i] = m.Start("sync", "full", fn)
		}(i)
	}
	close(startGate)
	// 等待首个任务真正进入执行函数，确保其余 Start 都观测到 running。
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("任务未启动")
	}
	wg.Wait()

	firstID, _ := results[0]["job_id"].(string)
	fresh := 0
	for i, res := range results {
		id, _ := res["job_id"].(string)
		if id == "" || id != firstID {
			t.Fatalf("result[%d] job_id = %q, want %q (%+v)", i, id, firstID, res)
		}
		reused, _ := res["reused"].(bool)
		if !reused {
			fresh++
		}
	}
	if fresh != 1 || atomic.LoadInt32(&runs) != 1 {
		t.Fatalf("fresh starts = %d, runs = %d; want 1/1", fresh, atomic.LoadInt32(&runs))
	}
	close(release)
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := m.Shutdown(sctx); err != nil {
		t.Fatalf("Shutdown = %v", err)
	}
	view, ok := m.Get(firstID)
	if !ok || view["status"] != "done" {
		t.Fatalf("final job = %v, ok=%v", view, ok)
	}
}
