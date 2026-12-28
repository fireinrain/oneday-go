// Package tasks 提供进程内有界后台任务池。
//
// 契约与迁移前的 Python 实现（app/tasks.py）一致：
//   - Submit 立即返回 16 位十六进制 task_id，任务在后台执行；
//   - Get 返回 {status, result, error, started, finished}；
//   - 结果保留 TTL（默认 2 小时），过期惰性清理。
//
// 与初版相比，这里增加了：
//   - 固定数量 Worker + 有界队列（队列满返回 ErrQueueFull，关闭后返回 ErrClosed）；
//   - 任务函数接收 context.Context（由 Manager 的应用级 root Context 派生，带超时）；
//   - Shutdown：停止接纳 → 排空已接纳任务 → 超过期限后取消并报告未退出任务；
//   - panic recover（任务标记失败，Worker 继续存活）；
//   - MaxRetainedTasks 上限（只清理最旧的终态任务）。
//
// 单实例部署（D-014）下进程内状态即可；若未来多副本，
// 只需把存储换成 Redis/DB，HTTP 契约不变。
package tasks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
)

// Status 是任务状态（对外契约仍为 running/done/error）。
type Status string

const (
	// StatusQueued 表示任务已接纳、在队列中等待 Worker。
	StatusQueued Status = "queued"
	// StatusRunning 表示 Worker 正在执行。
	StatusRunning Status = "running"
	// StatusDone 表示任务成功完成。
	StatusDone Status = "done"
	// StatusError 表示任务失败（含超时、取消、panic）。
	StatusError Status = "error"
)

// TaskID 是 16 位十六进制任务标识。
type TaskID string

// TaskFunc 是任务函数，接收由 Manager 派生的 Context。
type TaskFunc func(ctx context.Context) (any, error)

// SubmitOptions 是提交选项。
type SubmitOptions struct {
	// Kind 用于日志标识（如 backtest、pick、track-refresh）。
	Kind string
	// Timeout 为任务超时；<= 0 时使用 Manager 默认值。
	Timeout time.Duration
}

// Config 是任务池配置。
type Config struct {
	Workers             int
	QueueSize           int
	TaskTimeout         time.Duration
	ShutdownGracePeriod time.Duration
	ResultTTL           time.Duration
	MaxRetainedTasks    int
}

// DefaultConfig 返回默认配置：4 个 Worker、队列 64、任务超时 2 小时、结果保留 2 小时。
func DefaultConfig() Config {
	return Config{
		Workers:             4,
		QueueSize:           64,
		TaskTimeout:         2 * time.Hour,
		ShutdownGracePeriod: 5 * time.Second,
		ResultTTL:           2 * time.Hour,
		MaxRetainedTasks:    1000,
	}
}

func (c Config) normalize() Config {
	d := DefaultConfig()
	if c.Workers <= 0 {
		c.Workers = d.Workers
	}
	if c.QueueSize < 0 {
		c.QueueSize = d.QueueSize
	}
	if c.TaskTimeout <= 0 {
		c.TaskTimeout = d.TaskTimeout
	}
	if c.ShutdownGracePeriod <= 0 {
		c.ShutdownGracePeriod = d.ShutdownGracePeriod
	}
	if c.ResultTTL <= 0 {
		c.ResultTTL = d.ResultTTL
	}
	if c.MaxRetainedTasks <= 0 {
		c.MaxRetainedTasks = d.MaxRetainedTasks
	}
	return c
}

// 提交失败的哨兵错误。
var (
	ErrClosed    = errors.New("task manager is closed")
	ErrQueueFull = errors.New("task queue is full")
)

// SubmitError 把 Submit 返回的错误映射为对外 HTTP 错误：
// 队列满 → 429，已关闭 → 503，其它 → 500。
func SubmitError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrQueueFull):
		return apperr.Wrap(err, http.StatusTooManyRequests, http.StatusTooManyRequests, "任务队列已满，请稍后重试")
	case errors.Is(err, ErrClosed):
		return apperr.Wrap(err, http.StatusServiceUnavailable, http.StatusServiceUnavailable, "服务正在关闭，无法提交任务")
	default:
		return apperr.Internal(err)
	}
}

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

type job struct {
	id      TaskID
	kind    string
	timeout time.Duration
	fn      TaskFunc
	submit  time.Time
}

// Manager 是并发安全的有界任务池。
type Manager struct {
	cfg Config
	log *slog.Logger

	rootCtx context.Context
	cancel  context.CancelFunc

	queue       chan *job
	stopWorkers chan struct{}
	accepting   bool

	mu      sync.Mutex
	tasks   map[TaskID]*entry
	pending int
	idleCh  chan struct{}

	wg  sync.WaitGroup
	now func() time.Time
}

// NewManager 创建并启动任务池；cfg 的零值字段使用默认值。
func NewManager(cfg Config) *Manager {
	cfg = cfg.normalize()
	root, cancel := context.WithCancel(context.Background())
	m := &Manager{
		cfg:         cfg,
		rootCtx:     root,
		cancel:      cancel,
		queue:       make(chan *job, cfg.QueueSize),
		stopWorkers: make(chan struct{}),
		accepting:   true,
		tasks:       make(map[TaskID]*entry),
		idleCh:      make(chan struct{}),
		now:         time.Now,
	}
	m.wg.Add(cfg.Workers)
	for i := 0; i < cfg.Workers; i++ {
		go m.worker(i)
	}
	return m
}

// WithLogger 设置结构化日志器。
func (m *Manager) WithLogger(log *slog.Logger) *Manager {
	m.log = log
	return m
}

// SetNow 注入时钟（测试用）。
func (m *Manager) SetNow(now func() time.Time) {
	if now != nil {
		m.now = now
	}
}

// Config 返回规范化后的配置。
func (m *Manager) Config() Config { return m.cfg }

// Submit 把任务放入队列并立即返回 task_id。
//
// ctx 只用于「提交/接纳」阶段（请求取消时不接纳）；任务被接纳后由 Manager 的
// root Context 派生执行 Context，不随 HTTP 请求取消。
// 队列满返回 ErrQueueFull，Manager 已关闭返回 ErrClosed。
func (m *Manager) Submit(ctx context.Context, opt SubmitOptions, fn TaskFunc) (TaskID, error) {
	if fn == nil {
		return "", errors.New("tasks: 任务函数为空")
	}
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	id := TaskID(newID())
	now := m.now()

	m.mu.Lock()
	if !m.accepting {
		m.mu.Unlock()
		return "", ErrClosed
	}
	m.pruneLocked(now)
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = m.cfg.TaskTimeout
	}
	j := &job{id: id, kind: opt.Kind, timeout: timeout, fn: fn, submit: now}
	select {
	case m.queue <- j:
	default:
		m.mu.Unlock()
		return "", ErrQueueFull
	}
	m.tasks[id] = &entry{task: Task{Status: StatusQueued, Started: float64(now.Unix())}}
	if m.pending == 0 {
		m.idleCh = make(chan struct{})
	}
	m.pending++
	m.mu.Unlock()
	return id, nil
}

// Get 返回任务快照（Result 为独立副本）；不存在或已过期返回 false。
func (m *Manager) Get(id TaskID) (Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.tasks[id]
	if !ok {
		return Task{}, false
	}
	out := e.task
	out.Result = cloneResult(e.task.Result)
	return out, true
}

// cloneResult 深拷贝常见的 map/slice 结果，避免调用方修改影响任务记录。
func cloneResult(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = cloneResult(val)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(x))
		for i, m := range x {
			out[i] = cloneResult(m).(map[string]any)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = cloneResult(val)
		}
		return out
	default:
		return v
	}
}

// Wait 等待当前所有已接纳任务（含排队中）结束，或 ctx 取消。
func (m *Manager) Wait(ctx context.Context) error {
	for {
		m.mu.Lock()
		if m.pending == 0 {
			m.mu.Unlock()
			return nil
		}
		ch := m.idleCh
		m.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Len 返回当前保留的任务数（含运行中）。
func (m *Manager) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.tasks)
}

// Pending 返回已接纳但尚未完成的任务数（排队中 + 运行中）。
func (m *Manager) Pending() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pending
}

// Shutdown 停止接纳新任务，等待已接纳任务完成；ctx 到期后取消 root Context，
// 并返回错误（包含仍在运行的任务）。
func (m *Manager) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	if m.accepting {
		m.accepting = false
		close(m.stopWorkers)
	}
	m.mu.Unlock()

	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		m.cancel()
		return nil
	case <-ctx.Done():
		m.cancel()
		grace := time.NewTimer(m.cfg.ShutdownGracePeriod)
		defer grace.Stop()
		select {
		case <-done:
			return fmt.Errorf("任务池关闭超时: %w", ctx.Err())
		case <-grace.C:
			return fmt.Errorf("任务池关闭超时: %w（仍有 %d 个任务未退出）", ctx.Err(), m.Pending())
		}
	}
}

func (m *Manager) worker(idx int) {
	defer m.wg.Done()
	for {
		select {
		case j := <-m.queue:
			m.run(j)
		case <-m.stopWorkers:
			// 排空队列中已接纳的任务后退出。
			for {
				select {
				case j := <-m.queue:
					m.run(j)
				default:
					return
				}
			}
		}
	}
}

func (m *Manager) run(j *job) {
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Sprintf("任务 panic: %v", r)
			if m.log != nil {
				m.log.Error("任务 panic", "task_id", string(j.id), "kind", j.kind, "panic", r,
					"stack", string(debug.Stack()))
			}
			m.finish(j, nil, errors.New(msg))
		}
	}()
	m.mu.Lock()
	if e := m.tasks[j.id]; e != nil {
		e.task.Status = StatusRunning
	}
	m.mu.Unlock()

	timeout := j.timeout
	if timeout <= 0 {
		timeout = m.cfg.TaskTimeout
	}
	ctx, cancel := context.WithTimeout(m.rootCtx, timeout)
	defer cancel()

	started := m.now()
	result, err := j.fn(ctx)
	if err == nil && ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("任务超时（%s）", timeout)
		} else {
			err = errors.New("任务已取消")
		}
	}
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("任务超时（%s）: %w", timeout, err)
	}
	if err != nil && errors.Is(ctx.Err(), context.Canceled) && !errors.Is(err, context.Canceled) {
		err = fmt.Errorf("任务已取消: %w", err)
	}
	m.finish(j, result, err)
	if m.log != nil {
		m.log.Info("任务完成", "task_id", string(j.id), "kind", j.kind,
			"queue_wait_ms", started.Sub(j.submit).Milliseconds(),
			"run_ms", m.now().Sub(started).Milliseconds(),
			"ok", err == nil)
	}
}

func (m *Manager) finish(j *job, result any, err error) {
	finished := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.tasks[j.id]; e != nil {
		if err != nil {
			if m.log != nil {
				m.log.Error("任务失败", "task_id", string(j.id), "kind", j.kind, "error", sanitizeErrorText(err))
			}
			msg := publicTaskError(err)
			e.task.Error = &msg
			e.task.Status = StatusError
		} else {
			e.task.Result = result
			e.task.Status = StatusDone
		}
		f := float64(finished.Unix())
		e.task.Finished = &f
		e.finished = finished
	}
	m.pending--
	if m.pending <= 0 {
		m.pending = 0
		close(m.idleCh)
	}
	m.pruneLocked(finished)
}

// pruneLocked 清理超过 TTL 的终态任务，并保证总数不超过 MaxRetainedTasks
// （只清理最旧的终态任务，不碰运行中/排队中的任务）。
func (m *Manager) pruneLocked(now time.Time) {
	for id, e := range m.tasks {
		if !e.finished.IsZero() && now.Sub(e.finished) > m.cfg.ResultTTL {
			delete(m.tasks, id)
		}
	}
	if len(m.tasks) <= m.cfg.MaxRetainedTasks {
		return
	}
	finished := make([]*entry, 0, len(m.tasks))
	ids := make([]TaskID, 0, len(m.tasks))
	for id, e := range m.tasks {
		if !e.finished.IsZero() {
			finished = append(finished, e)
			ids = append(ids, id)
		}
	}
	excess := len(m.tasks) - m.cfg.MaxRetainedTasks
	if excess > len(finished) {
		excess = len(finished)
	}
	if excess <= 0 {
		return
	}
	sort.SliceStable(ids, func(i, j int) bool {
		return m.tasks[ids[i]].finished.Before(m.tasks[ids[j]].finished)
	})
	for i := 0; i < excess; i++ {
		delete(m.tasks, ids[i])
	}
}

// 敏感字段名（password、token、api_key 等）及其值。
var (
	authHeader = regexp.MustCompile(`(?i)\b(authorization)\b\s*[:=]\s*(?:bearer\s+)?("[^"]*"|'[^']*'|[^\s,;]+)`)
	secretKV   = regexp.MustCompile(`(?i)["']?\b(password|passwd|pwd|secret|token|api[_-]?key|access[_-]?token|refresh[_-]?token|cookie|credential|dsn)\b["']?\s*[:=]\s*("[^"]*"|'[^']*'|[^\s,;]+)`)
	secretURL  = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s:@]+):([^/\s@]+)@`)
	bearerRe   = regexp.MustCompile(`(?i)\b(bearer)\s+[A-Za-z0-9._~+/=-]+`)
	userURL    = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s:@]+)@`)
)

// publicTaskError 生成任务状态接口可安全展示的错误文案。
// 仅 apperr.Error 的 Message 可信；其余错误只写服务端日志，客户端看到通用文案。
func publicTaskError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "任务超时，请稍后重试"
	}
	if errors.Is(err, context.Canceled) {
		return "任务已取消"
	}
	if ae, ok := apperr.As(err); ok && ae.Message != "" {
		return ae.Message
	}
	return "任务执行失败，请稍后重试"
}

// sanitizeErrorText 对任务错误文本做脱敏（密钥、密码、令牌、DSN 凭证等），
// 并截断到 500 字节。普通错误文本保持原样。
func sanitizeErrorText(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	s = authHeader.ReplaceAllString(s, "${1}=***")
	s = secretURL.ReplaceAllString(s, "${1}***:***@")
	s = userURL.ReplaceAllString(s, "${1}***@")
	s = secretKV.ReplaceAllString(s, "${1}=***")
	s = bearerRe.ReplaceAllString(s, "${1} ***")
	if len(s) > 500 {
		s = s[:500]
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
