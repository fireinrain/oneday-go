package nationaltm

import (
	"context"
	"fmt"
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
