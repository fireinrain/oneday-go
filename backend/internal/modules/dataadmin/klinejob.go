package dataadmin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// ErrJobNotFound 表示任务不存在或已过期。
var ErrJobNotFound = errors.New("job not found")

// refreshFailureMin 是批量日线更新触发整体失败的最少失败股票数。
const refreshFailureMin = 20

// KlineFetcher 按日期区间拉取某票日线。
type KlineFetcher func(ctx context.Context, code, start, end string) ([]marketdata.DailyBar, error)

// KlineJob 是一次全市场日线补全任务。
type KlineJob struct {
	JobID       string
	Kind        string
	Start       string
	End         string
	Requested   int
	Total       int
	Detail      []map[string]any
	Done        int
	Fetched     int
	Cached      int
	FailedCount int
	Failed      []map[string]any
	Current     string
	Finished    bool
	Cancelled   bool
	Error       string
	Created     time.Time
}

// KlineJobManager 管理进程内的日线补全任务（最多保留 20 个 / 完成 60 分钟）。
type KlineJobManager struct {
	mu         sync.Mutex
	jobs       map[string]*KlineJob
	seq        int
	store      Store
	fetch      KlineFetcher
	poolFetch  PoolFetcher
	delay      time.Duration
	fetchDelay time.Duration
	now        func() time.Time
	keep       time.Duration

	// refreshWorkers 是 RefreshIncremental 并发拉取的 worker 数；DB 写入仍串行。
	refreshWorkers int

	// rootCtx 由 SetRootContext 注入，Shutdown/应用退出时取消并等待后台任务退出。
	rootCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewKlineJobManager 创建管理器；fetch 为 nil 时任务不可用。
func NewKlineJobManager(st Store, fetch KlineFetcher, delay time.Duration) *KlineJobManager {
	return &KlineJobManager{
		jobs: make(map[string]*KlineJob), store: st, fetch: fetch,
		delay: delay, fetchDelay: 300 * time.Millisecond, now: time.Now, keep: 60 * time.Minute,
		refreshWorkers: 8,
		rootCtx:        context.Background(),
	}
}

// SetRootContext 注入应用 root Context；取消它会中断所有进行中的任务。
func (m *KlineJobManager) SetRootContext(ctx context.Context) *KlineJobManager {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	m.rootCtx, m.cancel = context.WithCancel(ctx)
	m.mu.Unlock()
	return m
}

func (m *KlineJobManager) jobContext() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rootCtx == nil {
		return context.Background()
	}
	return m.rootCtx
}

// Shutdown 取消所有进行中的任务并等待后台 goroutine 退出（或 ctx 到期）。
func (m *KlineJobManager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	for _, job := range m.jobs {
		if !job.Finished {
			job.Cancelled = true
		}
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

// Start 提交任务。
func (m *KlineJobManager) Start(ctx context.Context, start, end string) (map[string]any, error) {
	if m.fetch == nil {
		return nil, errors.New("日线数据源未配置")
	}
	codes, err := m.store.StockCodes(ctx)
	if err != nil {
		return nil, err
	}
	if len(codes) == 0 {
		return map[string]any{"job_id": nil, "total": 0, "message": "股票仓库为空，请先抓取股票列表"}, nil
	}

	m.mu.Lock()
	m.pruneLocked()
	m.seq++
	job := &KlineJob{
		JobID: fmt.Sprintf("f%d", m.seq), Kind: "kline", Start: start, End: end,
		Total: len(codes), Created: m.now(),
	}
	m.jobs[job.JobID] = job
	m.mu.Unlock()

	m.wg.Add(1)
	go m.worker(job)
	return map[string]any{"job_id": job.JobID, "total": len(codes), "started": true}, nil
}

// RefreshIncremental 同步增量补齐给定代码在 [start, end] 的日线。
// 每只票按已有 max(date) 决定增量起点；已最新的跳过。返回成功与失败数量。
// 供日更任务调用（不经过 HTTP 任务表）。
func (m *KlineJobManager) RefreshIncremental(ctx context.Context, codes []string, start, end string) (int, int, error) {
	if m.fetch == nil {
		return 0, 0, errors.New("日线数据源未配置")
	}
	if len(codes) == 0 {
		return 0, 0, nil
	}
	maxDates, err := m.store.KlineMaxDates(ctx)
	if err != nil {
		return 0, 0, err
	}

	type refreshTask struct {
		code  string
		start string
	}
	tasks := make([]refreshTask, 0, len(codes))
	for _, code := range codes {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		maxD := maxDates[code]
		if maxD != "" && maxD >= end {
			continue
		}
		s := start
		if maxD != "" {
			nd, err := m.store.NextTradingDay(ctx, maxD)
			if err != nil || nd == "" || nd <= maxD {
				continue
			}
			s = nd
		}
		if s > end {
			continue
		}
		tasks = append(tasks, refreshTask{code: code, start: s})
	}
	if len(tasks) == 0 {
		return 0, 0, nil
	}

	workers := m.refreshWorkers
	if workers <= 0 {
		workers = 1
	}
	if workers > len(tasks) {
		workers = len(tasks)
	}
	type fetchResult struct {
		code string
		bars []marketdata.DailyBar
		err  error
	}
	jobs := make(chan refreshTask)
	results := make(chan fetchResult)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for task := range jobs {
				bars, err := m.fetch(ctx, task.code, task.start, end)
				select {
				case results <- fetchResult{code: task.code, bars: bars, err: err}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, task := range tasks {
			select {
			case jobs <- task:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	done, failed := 0, 0
	// 数据库写入留在调用方协程串行执行，避免 SQLite 并发写锁冲突。
	for res := range results {
		if res.err != nil {
			failed++
			continue
		}
		if len(res.bars) == 0 {
			continue
		}
		rows := make([]map[string]any, 0, len(res.bars))
		for _, b := range res.bars {
			rows = append(rows, map[string]any{
				"code": res.code, "date": b.Time.In(timeutil.CN).Format(timeutil.DateLayout),
				"open": b.Open, "high": b.High, "low": b.Low, "close": b.Close,
				"volume": b.Volume, "amount": b.Amount,
			})
		}
		if _, err := m.store.SaveDailyKline(ctx, rows); err != nil {
			failed++
			continue
		}
		done++
	}
	if err := ctx.Err(); err != nil {
		return done, failed, err
	}
	// 少量停牌/退市代码失败可容忍；若失败达到 20 只且占比 >= 10%，说明数据源异常，
	// 必须返回错误让调用方重试，不能把全市场失败伪装成成功。
	if failed >= refreshFailureMin && failed*10 >= len(tasks) {
		return done, failed, fmt.Errorf("日线增量更新失败过多: %d/%d", failed, len(tasks))
	}
	return done, failed, nil
}

// Get 返回任务进度。
func (m *KlineJobManager) Get(jobID string) (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job := m.jobs[jobID]
	if job == nil {
		return nil, ErrJobNotFound
	}
	if job.Finished && m.now().Sub(job.Created) > m.keep {
		delete(m.jobs, jobID)
		return nil, ErrJobNotFound
	}
	return klineJobView(job), nil
}

// Cancel 取消任务。
func (m *KlineJobManager) Cancel(jobID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	job := m.jobs[jobID]
	if job == nil {
		return ErrJobNotFound
	}
	job.Cancelled = true
	return nil
}

func (m *KlineJobManager) worker(job *KlineJob) {
	defer m.wg.Done()
	ctx := m.jobContext()
	codes, err := m.store.StockCodes(ctx)
	if err != nil {
		slog.Default().Warn("K线任务: 读取股票代码失败", "job_id", job.JobID, "error", err)
		m.mu.Lock()
		job.Error = "读取股票列表失败，请稍后重试"
		m.mu.Unlock()
		m.finish(job)
		return
	}
	m.mu.Lock()
	job.Total = len(codes)
	m.mu.Unlock()

	maxDates, err := m.store.KlineMaxDates(ctx)
	if err != nil {
		slog.Default().Warn("K线任务: 读取各股最新日期失败，将逐只按需抓取", "error", err)
	}
	for idx, code := range codes {
		if m.cancelled(job) || ctx.Err() != nil {
			break
		}
		m.mu.Lock()
		job.Current = code
		m.mu.Unlock()

		maxD := maxDates[code]
		if maxD != "" && maxD >= job.End {
			m.update(job, idx, 0, 1, nil)
			continue
		}
		start := job.Start
		if maxD != "" {
			if nd, err := m.store.NextTradingDay(ctx, maxD); err == nil {
				start = nd
			}
		}
		if start >= job.End || (maxD != "" && start <= maxD) {
			m.update(job, idx, 0, 1, nil)
			continue
		}

		bars, err := m.fetch(ctx, code, start, job.End)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			m.update(job, idx, 0, 0, err)
			continue
		}
		rows := make([]map[string]any, 0, len(bars))
		for _, b := range bars {
			rows = append(rows, map[string]any{
				"code": code, "date": b.Time.In(timeutil.CN).Format(timeutil.DateLayout),
				"open": b.Open, "high": b.High, "low": b.Low, "close": b.Close,
				"volume": b.Volume, "amount": b.Amount,
			})
		}
		if _, err := m.store.SaveDailyKline(ctx, rows); err != nil {
			if ctx.Err() != nil {
				break
			}
			m.update(job, idx, 0, 0, err)
			continue
		}
		m.update(job, idx, 1, 0, nil)
		sleepCtx(ctx, m.delay)
	}
	m.finish(job)
}

// update 记录单个代码的结果（成功/缓存/失败）。
func (m *KlineJobManager) update(job *KlineJob, idx, fetched, cached int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job.Done = idx + 1
	job.Fetched += fetched
	job.Cached += cached
	if err != nil {
		slog.Default().Error("全市场日线补全写入失败", "job_id", job.JobID, "code", job.Current, "error", err)
		job.Failed = append(job.Failed, map[string]any{"code": job.Current, "error": "日线写入失败，请稍后重试"})
		job.FailedCount++
	}
}

func (m *KlineJobManager) finish(job *KlineJob) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job.Current = ""
	job.Finished = true
}

func (m *KlineJobManager) cancelled(job *KlineJob) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return job.Cancelled
}

func (m *KlineJobManager) pruneLocked() {
	now := m.now()
	for id, job := range m.jobs {
		if job.Finished && now.Sub(job.Created) > m.keep {
			delete(m.jobs, id)
		}
	}
	if len(m.jobs) > 20 {
		ids := make([]string, 0, len(m.jobs))
		for id, job := range m.jobs {
			if job.Finished {
				ids = append(ids, id)
			}
		}
		for _, id := range ids {
			if len(m.jobs) <= 20 {
				break
			}
			delete(m.jobs, id)
		}
	}
}

func klineJobView(job *KlineJob) map[string]any {
	requested := job.Requested
	if requested == 0 {
		requested = job.Total
	}
	failed := job.Failed
	if len(failed) > 20 {
		failed = failed[len(failed)-20:]
	}
	if failed == nil {
		failed = []map[string]any{}
	}
	view := map[string]any{
		"job_id": job.JobID, "start": job.Start, "end": job.End,
		"requested": requested, "done": job.Done, "fetched": job.Fetched,
		"cached": job.Cached, "failed_count": job.FailedCount, "failed": failed,
		"current": job.Current, "finished": job.Finished, "cancelled": job.Cancelled,
	}
	if job.Error != "" {
		view["error"] = job.Error
	}
	return view
}

// PoolFetcher 抓取并落库某日的三池数据，返回明细。
type PoolFetcher func(ctx context.Context, date string) (map[string]any, error)

// WithPoolFetcher 注入三池抓取器。
func (m *KlineJobManager) WithPoolFetcher(f PoolFetcher) *KlineJobManager {
	m.poolFetch = f
	return m
}

// StartPoolFetch 为给定交易日列表启动抓取任务。
func (m *KlineJobManager) StartPoolFetch(days []string) *KlineJob {
	m.mu.Lock()
	m.pruneLocked()
	m.seq++
	job := &KlineJob{
		JobID: fmt.Sprintf("f%d", m.seq), Kind: "fetch",
		Start: days[0], End: days[len(days)-1],
		Requested: len(days), Total: len(days), Created: m.now(),
	}
	m.jobs[job.JobID] = job
	m.mu.Unlock()

	m.wg.Add(1)
	go m.poolWorker(job, days)
	return job
}

func (m *KlineJobManager) poolWorker(job *KlineJob, days []string) {
	defer m.wg.Done()
	ctx := m.jobContext()
	for idx, d := range days {
		if m.cancelled(job) || ctx.Err() != nil {
			break
		}
		m.mu.Lock()
		job.Current = d
		m.mu.Unlock()

		exists, err := m.store.PoolExists(ctx, store.PoolLimitUp, d)
		if err == nil && exists {
			m.update(job, idx, 0, 1, nil)
			continue
		}
		if m.poolFetch == nil {
			m.update(job, idx, 0, 0, errors.New("三池抓取器未配置"))
			continue
		}
		detail, err := m.poolFetch(ctx, d)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			m.update(job, idx, 0, 0, err)
			continue
		}
		m.mu.Lock()
		job.Detail = append(job.Detail, map[string]any{"date": d, "result": detail})
		m.mu.Unlock()
		m.update(job, idx, 1, 0, nil)

		sleepCtx(ctx, m.fetchDelay)
	}
	m.finish(job)
}

// sleepCtx 休眠 d；ctx 取消时立即返回。
func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
