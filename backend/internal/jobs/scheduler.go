// Package jobs 包含后台任务定义与两种调度实现。
//
// 应用实际使用的是 CronScheduler（robfig/cron/v3，见 cron.go）。
// 本文件里的 Scheduler 是自研的轻量实现（ticker + ShouldRun + 单飞 + 优雅停止），
// **已保留但不再使用**，仅作为参考实现与对照；不要在新代码里注入它。
package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// JobFunc 是任务体。
type JobFunc func(ctx context.Context) error

// Job 是一个调度任务。
type Job struct {
	Name      string
	Every     time.Duration
	ShouldRun func(now time.Time) bool
	Run       JobFunc
}

// Scheduler 管理一组任务。
//
// Deprecated: 应用已改用 CronScheduler；保留仅为参考实现。
type Scheduler struct {
	log  *slog.Logger
	loc  *time.Location
	jobs []*Job

	mu       sync.Mutex
	inflight map[string]bool

	cancel context.CancelFunc
	loops  sync.WaitGroup
	runs   sync.WaitGroup
}

// New 创建调度器；loc 为业务时区，log 可为 nil。
func New(log *slog.Logger, loc *time.Location) *Scheduler {
	if log == nil {
		log = slog.Default()
	}
	if loc == nil {
		loc = time.Local
	}
	return &Scheduler{log: log, loc: loc, inflight: make(map[string]bool)}
}

// Add 注册任务。
func (s *Scheduler) Add(j *Job) {
	if j != nil {
		s.jobs = append(s.jobs, j)
	}
}

// Len 返回任务数。
func (s *Scheduler) Len() int { return len(s.jobs) }

// Start 启动所有任务循环（非阻塞）。
func (s *Scheduler) Start() {
	if len(s.jobs) == 0 || s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	for _, j := range s.jobs {
		s.loops.Add(1)
		go s.loop(ctx, j)
	}
}

// Stop 取消所有任务并等待运行中的任务结束。
func (s *Scheduler) Stop(ctx context.Context) error {
	if s.cancel == nil {
		return nil
	}
	s.cancel()

	loopsDone := make(chan struct{})
	go func() {
		s.loops.Wait()
		close(loopsDone)
	}()
	select {
	case <-loopsDone:
	case <-ctx.Done():
		return ctx.Err()
	}

	runsDone := make(chan struct{})
	go func() {
		s.runs.Wait()
		close(runsDone)
	}()
	select {
	case <-runsDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Scheduler) loop(ctx context.Context, j *Job) {
	defer s.loops.Done()
	every := j.Every
	if every <= 0 {
		every = time.Minute
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	s.log.Info("调度任务注册", "job", j.Name, "every", every.String())

	for {
		select {
		case <-ctx.Done():
			return
		case t := <-ticker.C:
			if j.ShouldRun != nil && !j.ShouldRun(t.In(s.loc)) {
				continue
			}
			s.dispatch(ctx, j)
		}
	}
}

// dispatch 以单飞方式执行任务。
func (s *Scheduler) dispatch(ctx context.Context, j *Job) {
	s.mu.Lock()
	if s.inflight[j.Name] {
		s.mu.Unlock()
		return
	}
	s.inflight[j.Name] = true
	s.mu.Unlock()

	s.runs.Add(1)
	go func() {
		defer s.runs.Done()
		defer func() {
			s.mu.Lock()
			delete(s.inflight, j.Name)
			s.mu.Unlock()
		}()
		if err := j.Run(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("调度任务失败", "job", j.Name, "error", err)
		}
	}()
}
