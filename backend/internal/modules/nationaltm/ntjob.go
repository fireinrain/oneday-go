package nationaltm

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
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

// NTJobManager 管理进程内任务；同一时间只允许一个运行中任务。
type NTJobManager struct {
	mu    sync.Mutex
	jobs  map[string]*NTJob
	order []string
	seq   int
	now   func() time.Time
}

// NewNTJobManager 创建管理器。
func NewNTJobManager() *NTJobManager {
	return &NTJobManager{jobs: make(map[string]*NTJob), now: time.Now}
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
	m.mu.Unlock()

	go func() {
		res, err := fn(context.Background())
		m.mu.Lock()
		defer m.mu.Unlock()
		finished := m.now().In(timeutil.CN).Format(time.RFC3339)
		job.FinishedAt = &finished
		if err != nil {
			msg := err.Error()
			if len(msg) > 500 {
				msg = msg[:500]
			}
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
