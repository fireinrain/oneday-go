package dataadmin

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// ErrPurgeNotFound 表示清理任务不存在或已过期。
var ErrPurgeNotFound = errors.New("purge task not found")

// PurgeStatus 是北交所数据清理任务对外状态。
type PurgeStatus struct {
	TaskID       string           `json:"task_id"`
	Status       string           `json:"status"` // running / done / failed / cancelled
	Progress     int              `json:"progress"`
	Stage        string           `json:"stage"`
	Finished     bool             `json:"finished"`
	TotalDeleted int64            `json:"total_deleted"`
	Tables       map[string]int64 `json:"tables"`
	Refreshed    map[string]any   `json:"refreshed"`
	Warnings     []string         `json:"warnings,omitempty"`
	Error        *string          `json:"error"`
	Created      string           `json:"created"`
	FinishedAt   *string          `json:"finished_at,omitempty"`
}

type purgeState struct {
	taskID     string
	status     string
	progress   int
	stage      string
	finished   bool
	created    time.Time
	finishedAt *time.Time
	result     *store.PurgeBeijingResult
	errMsg     string
}

// PurgeManager 管理北交所数据清理后台任务：同一时间只允许一个任务，
// 请求只负责启动和轮询，不再让 HTTP 长连接等待完整清理。
type PurgeManager struct {
	mu      sync.Mutex
	state   *purgeState
	store   Store
	cache   *cache.Cache
	now     func() time.Time
	keep    time.Duration
	rootCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewPurgeManager 创建清理任务管理器。
func NewPurgeManager(st Store) *PurgeManager {
	return &PurgeManager{
		store:   st,
		now:     time.Now,
		keep:    60 * time.Minute,
		rootCtx: context.Background(),
	}
}

// WithCache 注入接口缓存；清理结束后失效 api: 前缀，避免读到旧统计。
func (m *PurgeManager) WithCache(c *cache.Cache) *PurgeManager {
	m.cache = c
	return m
}

// SetRootContext 注入应用 root Context；Shutdown 时取消并等待后台任务。
func (m *PurgeManager) SetRootContext(ctx context.Context) *PurgeManager {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	m.rootCtx, m.cancel = context.WithCancel(ctx)
	m.mu.Unlock()
	return m
}

func (m *PurgeManager) workerContext() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rootCtx == nil {
		return context.Background()
	}
	return m.rootCtx
}

// Shutdown 取消进行中的清理任务并等待后台 goroutine 退出（或 ctx 到期）。
func (m *PurgeManager) Shutdown(ctx context.Context) error {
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

// Start 启动清理任务；已有任务在跑时返回同一个 task_id，避免重复执行。
func (m *PurgeManager) Start() map[string]any {
	m.mu.Lock()
	if m.state != nil && !m.state.finished {
		id, status, stage := m.state.taskID, m.state.status, m.state.stage
		m.mu.Unlock()
		return map[string]any{
			"task_id": id, "status": status, "stage": stage,
			"message": "已有清理任务在运行，请使用同一个 task_id 轮询",
		}
	}
	st := &purgeState{
		taskID: "p" + m.now().Format("20060102150405"), status: "running",
		progress: 2, stage: "准备清理", created: m.now(),
	}
	m.state = st
	m.mu.Unlock()

	m.wg.Add(1)
	go m.worker(st)
	return map[string]any{"task_id": st.taskID, "status": "running"}
}

// Get 返回任务状态；不存在或过期返回 ErrPurgeNotFound。
func (m *PurgeManager) Get(taskID string) (PurgeStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.state
	if st == nil || st.taskID != taskID {
		return PurgeStatus{}, ErrPurgeNotFound
	}
	if st.finished && st.finishedAt != nil && m.now().Sub(*st.finishedAt) > m.keep {
		m.state = nil
		return PurgeStatus{}, ErrPurgeNotFound
	}
	return m.viewLocked(st), nil
}

func (m *PurgeManager) viewLocked(st *purgeState) PurgeStatus {
	out := PurgeStatus{
		TaskID: st.taskID, Status: st.status, Progress: st.progress, Stage: st.stage,
		Finished: st.finished, Created: st.created.In(timeutil.CN).Format(timeutil.DateTimeLayout),
		Tables: map[string]int64{}, Refreshed: map[string]any{},
	}
	if st.finishedAt != nil {
		s := st.finishedAt.In(timeutil.CN).Format(timeutil.DateTimeLayout)
		out.FinishedAt = &s
	}
	if st.errMsg != "" {
		msg := st.errMsg
		out.Error = &msg
	}
	if st.result != nil {
		out.TotalDeleted = st.result.TotalDeleted
		for k, v := range st.result.Tables {
			out.Tables[k] = v
		}
		for k, v := range st.result.Refreshed {
			out.Refreshed[k] = v
		}
		out.Warnings = append([]string(nil), st.result.Warnings...)
	}
	return out
}

func (m *PurgeManager) worker(st *purgeState) {
	defer m.wg.Done()
	ctx := m.workerContext()
	res, err := m.store.PurgeBeijingDataWithProgress(ctx, func(stage string, percent int) {
		if percent < 0 {
			percent = 0
		}
		if percent > 100 {
			percent = 100
		}
		m.mu.Lock()
		if m.state == st && !st.finished {
			st.stage = stage
			if percent > st.progress {
				st.progress = percent
			}
		}
		m.mu.Unlock()
	})
	// 无论删除事务是否报错，都可能已经提交了部分数据（例如提交后 ctx 被取消），
	// 因此始终失效 api: 缓存，避免页面继续读取旧统计。
	m.invalidateCache()

	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != st {
		return
	}
	st.finished = true
	st.finishedAt = &now
	if err != nil {
		slog.Default().Error("清理北交所数据任务失败", "task_id", st.taskID, "error", err)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			st.status = "cancelled"
			st.stage = "任务已取消"
			st.errMsg = "清理任务已取消，请确认数据状态后重试"
		} else {
			st.status = "failed"
			st.stage = "清理失败"
			st.errMsg = "清理失败，请查看服务端日志"
		}
		return
	}
	st.status = "done"
	st.progress = 100
	st.stage = "清理完成"
	st.result = res
}

func (m *PurgeManager) invalidateCache() {
	if m.cache == nil || !m.cache.Available() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := m.cache.InvalidatePrefix(ctx, "api:"); err != nil {
		slog.Default().Warn("清理北交所数据后失效缓存失败", "error", err)
	}
}
