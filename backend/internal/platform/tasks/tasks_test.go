package tasks

import (
	"context"
	"encoding/hex"
	"errors"
	"testing"
	"time"
)

func TestSubmitAndGet(t *testing.T) {
	m := NewManager(time.Hour)
	done := make(chan struct{})
	id := m.Submit(func() (any, error) {
		close(done)
		return map[string]any{"n": 1}, nil
	})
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
	m := NewManager(time.Hour)
	id := m.Submit(func() (any, error) { return nil, errors.New("boom") })
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _ := m.Get(id)
	if task.Status != StatusError || task.Error == nil || *task.Error != "boom" {
		t.Fatalf("task = %+v", task)
	}
}

func TestPruneByTTL(t *testing.T) {
	m := NewManager(time.Minute)
	base := time.Unix(1_700_000_000, 0)
	m.now = func() time.Time { return base }

	id := m.Submit(func() (any, error) { return "x", nil })
	if err := m.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Get(id); !ok {
		t.Fatal("任务应存在")
	}

	// 超过 TTL 后，下一次 Submit 触发惰性清理。
	m.now = func() time.Time { return base.Add(2 * time.Minute) }
	_ = m.Submit(func() (any, error) { return nil, nil })
	if _, ok := m.Get(id); ok {
		t.Fatal("过期任务应被清理")
	}
}

func TestWaitContextCancel(t *testing.T) {
	m := NewManager(time.Hour)
	block := make(chan struct{})
	m.Submit(func() (any, error) { <-block; return nil, nil })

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
