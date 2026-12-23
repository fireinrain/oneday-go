package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/robfig/cron/v3"
)

// CronScheduler 是基于 robfig/cron/v3 的调度器（应用实际使用它）。
//
// 每个 Job 按 Every 转为 cron 的 @every 表达式，执行前仍走 Job.ShouldRun
// 做时间窗/业务判断；cron 的 SkipIfStillRunning 保证同一任务单飞。
type CronScheduler struct {
	c   *cron.Cron
	log *slog.Logger
	loc *time.Location
}

// NewCron 创建 cron 调度器。
func NewCron(log *slog.Logger, loc *time.Location) *CronScheduler {
	if log == nil {
		log = slog.Default()
	}
	if loc == nil {
		loc = time.Local
	}
	c := cron.New(
		cron.WithLocation(loc),
		cron.WithChain(cron.SkipIfStillRunning(&cronLogger{log: log})),
	)
	return &CronScheduler{c: c, log: log, loc: loc}
}

// AddJob 注册任务（@every + ShouldRun 守卫）。
func (s *CronScheduler) AddJob(j *Job) error {
	if j == nil {
		return nil
	}
	every := j.Every
	if every <= 0 {
		every = time.Minute
	}
	_, err := s.c.AddFunc("@every "+every.String(), func() {
		now := time.Now().In(s.loc)
		if j.ShouldRun != nil && !j.ShouldRun(now) {
			return
		}
		if err := j.Run(context.Background()); err != nil {
			s.log.Warn("调度任务失败", "job", j.Name, "error", err)
		}
	})
	return err
}

// Len 返回已注册的 cron 条目数。
func (s *CronScheduler) Len() int { return len(s.c.Entries()) }

// Start 启动调度（非阻塞）。
func (s *CronScheduler) Start() { s.c.Start() }

// Stop 停止调度并等待运行中的任务结束。
func (s *CronScheduler) Stop(ctx context.Context) error {
	done := s.c.Stop()
	select {
	case <-done.Done():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// cronLogger 把 cron 内部日志接到 slog。
type cronLogger struct{ log *slog.Logger }

func (l *cronLogger) Info(msg string, keys ...any) {
	l.log.Info("cron: "+msg, keys...)
}

func (l *cronLogger) Error(err error, msg string, keys ...any) {
	l.log.Warn("cron: "+msg, append([]any{"error", err}, keys...)...)
}
