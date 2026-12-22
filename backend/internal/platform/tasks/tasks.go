// Package tasks 提供进程内后台任务池。
//
// 契约与迁移前的 Python 实现（app/tasks.py）一致：
//   - Submit 立即返回 task_id，任务在后台执行；
//   - Get 返回 {status, result, error, started, finished}；
//   - 结果保留 TTL（默认 2 小时），过期惰性清理。
//
// 单实例部署（D-014）下进程内状态即可；若未来多副本，
// 只需把存储换成 Redis/DB，HTTP 契约不变。
package tasks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Status 是任务状态。
type Status string

const (
	StatusRunning Status = "running"
	StatusDone    Status = "done"
	StatusError   Status = "error"
)

// Task 是任务的对外快照。时间字段为 Unix 秒（浮点），与原前端契约一致。
type Task struct {
	Status   Status   `json:"status"`
	Result   any      `json:"result"`
	Error    *string  `json:"error"`
	Started  float64  `json:"started"`
	Finished *float64 `json:"finished"`
}

type entry struct {
	task     Task
	finished time.Time
}

// Manager 是并发安全的任务池。
type Manager struct {
	mu    sync.Mutex
	tasks map[string]*entry
	ttl   time.Duration
	now   func() time.Time
	wg    sync.WaitGroup
}

// NewManager 创建任务池；ttl <= 0 时使用 2 小时。
func NewManager(ttl time.Duration) *Manager {
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	return &Manager{
		tasks: make(map[string]*entry),
		ttl:   ttl,
		now:   time.Now,
	}
}

// Submit 在后台执行 fn，立即返回 16 位十六进制的 task_id。
func (m *Manager) Submit(fn func() (any, error)) string {
	id := newID()
	started := m.now()

	m.mu.Lock()
	m.pruneLocked()
	m.tasks[id] = &entry{task: Task{Status: StatusRunning, Started: float64(started.Unix())}}
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		result, err := fn()
		finished := m.now()

		m.mu.Lock()
		defer m.mu.Unlock()
		e := m.tasks[id]
		if e == nil { // 已被清理（极端情况）
			return
		}
		if err != nil {
			msg := errorText(err)
			e.task.Error = &msg
			e.task.Status = StatusError
		} else {
			e.task.Result = result
			e.task.Status = StatusDone
		}
		f := float64(finished.Unix())
		e.task.Finished = &f
		e.finished = finished
	}()
	return id
}

// Get 返回任务快照；不存在或已过期返回 false。
func (m *Manager) Get(id string) (Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.tasks[id]
	if !ok {
		return Task{}, false
	}
	return e.task, true
}

// Wait 等待所有已提交任务结束，或 ctx 取消。
func (m *Manager) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Len 返回当前保留的任务数（含运行中）。
func (m *Manager) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.tasks)
}

func (m *Manager) pruneLocked() {
	now := m.now()
	for id, e := range m.tasks {
		if !e.finished.IsZero() && now.Sub(e.finished) > m.ttl {
			delete(m.tasks, id)
		}
	}
}

func errorText(err error) string {
	s := err.Error()
	if len(s) > 500 {
		return s[:500]
	}
	return s
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic("tasks: 生成 task id: " + err.Error())
	}
	return hex.EncodeToString(b)
}
