package nationaltm

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// NTJob 是一次国家队后台任务。
type NTJob struct {
	JobID      string
	Kind       string
	Mode       string
	Status     string
	StartedAt  string
	FinishedAt *string
	Result     any
	Error      *string
}

// ntJobKeep 是已结束任务最多保留的条数，超出时丢弃最旧的已结束任务。
const ntJobKeep = 50

// NTJobManager 管理进程内任务；同一时间只允许一个运行中任务。
type NTJobManager struct {
	mu    sync.Mutex
	jobs  map[string]*NTJob
	order []string
	seq   int
	now   func() time.Time

	// rootCtx 由 SetRootContext 注入，Shutdown 时取消并等待后台任务退出。
	rootCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewNTJobManager 创建管理器。
func NewNTJobManager() *NTJobManager {
	return &NTJobManager{jobs: make(map[string]*NTJob), now: time.Now, rootCtx: context.Background()}
}

// SetRootContext 注入应用 root Context；取消它会让正在运行的任务收到取消信号。
func (m *NTJobManager) SetRootContext(ctx context.Context) *NTJobManager {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	m.rootCtx, m.cancel = context.WithCancel(ctx)
	m.mu.Unlock()
	return m
}

// Shutdown 取消正在运行的任务并等待退出（或 ctx 到期）。
func (m *NTJobManager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Unlock()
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

// pruneLocked 丢弃最旧的已结束任务，保证任务表有界（调用方持锁）。
func (m *NTJobManager) pruneLocked() {
	excess := len(m.order) - ntJobKeep
	if excess <= 0 {
		return
	}
	kept := make([]string, 0, len(m.order))
	for _, id := range m.order {
		if excess > 0 {
			if job := m.jobs[id]; job != nil && job.Status != "running" {
				delete(m.jobs, id)
				excess--
				continue
			}
		}
		kept = append(kept, id)
	}
	m.order = kept
}

// Start 提交任务；已有运行中任务时复用并返回说明。
func (m *NTJobManager) Start(kind, mode string, fn func(context.Context) (any, error)) map[string]any {
	m.mu.Lock()
	for _, id := range m.order {
		if job := m.jobs[id]; job != nil && job.Status == "running" {
			view := ntJobView(job)
			m.mu.Unlock()
			return map[string]any{
				"job_id": id, "status": "running", "reused": true,
				"message": "已有国家队任务运行中，请等待完成后再试", "running_job": view,
			}
		}
	}
	m.seq++
	id := fmt.Sprintf("nt%d", m.seq)
	job := &NTJob{
		JobID: id, Kind: kind, Mode: mode, Status: "running",
		StartedAt: m.now().In(timeutil.CN).Format(time.RFC3339),
	}
	m.jobs[id] = job
	m.order = append(m.order, id)
	m.pruneLocked()
	runCtx := m.rootCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		res, err := fn(runCtx)
		m.mu.Lock()
		defer m.mu.Unlock()
		finished := m.now().In(timeutil.CN).Format(time.RFC3339)
		job.FinishedAt = &finished
		if err != nil {
			slog.Default().Error("国家队后台任务失败", "job_id", job.JobID, "kind", job.Kind, "error", err)
			msg := "后台任务执行失败，请稍后重试"
			job.Error = &msg
			job.Status = "error"
			return
		}
		job.Result = res
		job.Status = "done"
	}()
	return map[string]any{"job_id": id, "status": "running"}
}

// Get 返回任务视图。
func (m *NTJobManager) Get(jobID string) (map[string]any, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job := m.jobs[jobID]
	if job == nil {
		return nil, false
	}
	return ntJobView(job), true
}

func ntJobView(j *NTJob) map[string]any {
	return map[string]any{
		"job_id": j.JobID, "status": j.Status, "kind": j.Kind, "mode": j.Mode,
		"started_at": j.StartedAt, "finished_at": j.FinishedAt,
		"result": j.Result, "error": j.Error,
	}
}
