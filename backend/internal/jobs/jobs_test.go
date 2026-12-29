package jobs

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newTestStore(t *testing.T) (*store.Store, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return store.New(db), db
}

func discardLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestSchedulerRunsAndStops(t *testing.T) {
	s := New(discardLog(), timeutil.CN)
	var runs int32
	first := make(chan struct{}, 1)
	s.Add(&Job{
		Name: "t", Every: 5 * time.Millisecond,
		Run: func(context.Context) error {
			atomic.AddInt32(&runs, 1)
			select {
			case first <- struct{}{}:
			default:
			}
			return nil
		},
	})
	s.Start()
	select {
	case <-first:
	case <-time.After(2 * time.Second):
		t.Fatal("任务未运行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	got := atomic.LoadInt32(&runs)
	if got == 0 {
		t.Fatal("runs = 0")
	}
}

func TestSchedulerSingleFlight(t *testing.T) {
	s := New(discardLog(), timeutil.CN)
	block := make(chan struct{})
	started := make(chan struct{}, 1)
	var runs int32
	s.Add(&Job{
		Name: "block", Every: 5 * time.Millisecond,
		Run: func(context.Context) error {
			atomic.AddInt32(&runs, 1)
			select {
			case started <- struct{}{}:
			default:
			}
			<-block
			return nil
		},
	})
	s.Start()
	<-started
	time.Sleep(40 * time.Millisecond) // 允许更多 tick
	if got := atomic.LoadInt32(&runs); got != 1 {
		t.Fatalf("并发执行 %d 次，应单飞", got)
	}
	close(block)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestHotRankJob(t *testing.T) {
	st, _ := newTestStore(t)
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, timeutil.CN)
	job := HotRankJob(st, func(context.Context) error { return nil }, func() time.Time { return now })

	// 25 分钟档：窗口覆盖档的前半程（minute%25<13），所以 09:55/10:26 都会补跑当前档。
	cases := map[string]bool{
		"09:50": false, "09:55": true, "10:00": true, "10:12": true,
		"10:13": false, "10:26": true,
		"22:25": true, "22:30": true, "22:38": false,
	}
	for hm, want := range cases {
		h, _ := time.Parse("15:04", hm)
		tt := time.Date(2026, 12, 4, h.Hour(), h.Minute(), 0, 0, timeutil.CN)
		if got := job.ShouldRun(tt); got != want {
			t.Errorf("%s = %v, want %v", hm, got, want)
		}
	}

	// 当前档已有快照 → 不再抓取。
	called := 0
	job = HotRankJob(st, func(context.Context) error { called++; return nil }, func() time.Time { return now })
	if _, err := st.SaveHotRankSnapshot(context.Background(), []store.HotRankRow{{
		SnapTS: HotRankSlot(now), Source: "ths", Code: "600000",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := job.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Fatalf("已有快照仍抓取: %d", called)
	}

	// 下一档 → 抓取。
	now = now.Add(25 * time.Minute)
	if err := job.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("新档未抓取: %d", called)
	}
}

func TestAuctionJob(t *testing.T) {
	st, db := newTestStore(t)
	now := time.Date(2026, 1, 5, 9, 27, 0, 0, timeutil.CN) // 周一
	called := 0
	job := AuctionJob(st, func(context.Context) error { called++; return nil }, func() time.Time { return now })

	if job.ShouldRun(time.Date(2026, 1, 10, 9, 27, 0, 0, timeutil.CN)) {
		t.Error("周六不应运行")
	}
	if !job.ShouldRun(now) {
		t.Error("9:27 应运行")
	}
	if job.ShouldRun(time.Date(2026, 1, 5, 9, 30, 0, 0, timeutil.CN)) {
		t.Error("9:30 后不应运行")
	}

	// 非交易日 → 跳过。
	if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES('20260105', 0)`); err != nil {
		t.Fatal(err)
	}
	if err := job.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Fatalf("非交易日仍采集: %d", called)
	}
	// 交易日 → 采集。
	if _, err := db.Exec(`UPDATE trade_calendar SET is_open=1 WHERE cal_date='20260105'`); err != nil {
		t.Fatal(err)
	}
	if err := job.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("交易日未采集: %d", called)
	}
}

func TestNTSyncJob(t *testing.T) {
	st, _ := newTestStore(t)
	now := time.Date(2026, 1, 5, 2, 0, 0, 0, timeutil.CN)
	calls := 0
	fail := true
	job := NTSyncJob(st, func(context.Context) error {
		calls++
		if fail {
			return errors.New("down")
		}
		return nil
	}, func() time.Time { return now })

	if !job.ShouldRun(now) || job.ShouldRun(time.Date(2026, 1, 5, 2, 6, 0, 0, timeutil.CN)) {
		t.Fatal("ShouldRun 窗口错误")
	}

	// 失败不写标记，可重试。
	if err := job.Run(context.Background()); err == nil {
		t.Fatal("应返回错误")
	}
	fail = false
	if err := job.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d", calls)
	}
	// 当日已同步 → 不再执行。
	if err := job.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("重复同步: calls = %d", calls)
	}
}

func TestCronScheduler(t *testing.T) {
	s := NewCron(discardLog(), timeutil.CN)
	ran := make(chan struct{}, 1)
	if err := s.AddJob(&Job{
		Name: "c", Every: 20 * time.Millisecond,
		Run: func(context.Context) error {
			select {
			case ran <- struct{}{}:
			default:
			}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if s.Len() != 1 {
		t.Fatalf("entries = %d", s.Len())
	}
	s.Start()
	select {
	case <-ran:
	case <-time.After(3 * time.Second):
		t.Fatal("cron 任务未运行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Fatal(err)
	}

	// ShouldRun=false 时不执行。
	s2 := NewCron(discardLog(), timeutil.CN)
	var n int32
	if err := s2.AddJob(&Job{
		Name: "guard", Every: 20 * time.Millisecond,
		ShouldRun: func(time.Time) bool { return false },
		Run:       func(context.Context) error { atomic.AddInt32(&n, 1); return nil },
	}); err != nil {
		t.Fatal(err)
	}
	s2.Start()
	time.Sleep(150 * time.Millisecond)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	if err := s2.Stop(ctx2); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&n) != 0 {
		t.Fatalf("ShouldRun=false 仍执行了 %d 次", n)
	}
}

func TestDailyJob(t *testing.T) {
	st, db := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 15, 26, 0, 0, timeutil.CN) // 周一
	clock := func() time.Time { return now }

	calls := 0
	fail := false
	job := DailyJob(st, func(context.Context) error {
		calls++
		if fail {
			return errors.New("boom")
		}
		return nil
	}, clock)

	if job.ShouldRun(time.Date(2026, 1, 5, 15, 24, 0, 0, timeutil.CN)) {
		t.Error("15:24 不应运行")
	}
	if !job.ShouldRun(now) {
		t.Error("15:26 应运行")
	}

	// 非交易日跳过。
	if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES('20260105', 0)`); err != nil {
		t.Fatal(err)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("非交易日执行了 %d 次", calls)
	}
	if _, err := db.Exec(`UPDATE trade_calendar SET is_open=1 WHERE cal_date='20260105'`); err != nil {
		t.Fatal(err)
	}

	// 成功执行一次并写标记。
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("幂等失败: calls = %d", calls)
	}

	// 次日失败 → 进入冷却。
	now = time.Date(2026, 1, 6, 15, 26, 0, 0, timeutil.CN)
	fail = true
	if err := job.Run(ctx); err == nil {
		t.Fatal("应返回错误")
	}
	if calls != 2 {
		t.Fatalf("calls = %d", calls)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("冷却期内仍执行: calls = %d", calls)
	}

	// 冷却结束后重试成功。
	now = now.Add(16 * time.Minute)
	fail = false
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestAuctionValidationJob(t *testing.T) {
	st, db := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 17, 35, 0, 0, timeutil.CN) // 周一
	clock := func() time.Time { return now }

	calls := 0
	fail := false
	job := AuctionValidationJob(st, func(context.Context) error {
		calls++
		if fail {
			return errors.New("boom")
		}
		return nil
	}, clock)

	if job.ShouldRun(time.Date(2026, 1, 5, 17, 34, 0, 0, timeutil.CN)) {
		t.Error("17:34 不应运行")
	}
	if !job.ShouldRun(now) {
		t.Error("17:35 应运行")
	}

	// 非交易日跳过。
	if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES('20260105', 0)`); err != nil {
		t.Fatal(err)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("非交易日执行了 %d 次", calls)
	}
	if _, err := db.Exec(`UPDATE trade_calendar SET is_open=1 WHERE cal_date='20260105'`); err != nil {
		t.Fatal(err)
	}

	// 成功后当天幂等。
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("幂等失败: calls = %d", calls)
	}

	// 次日失败进入 15 分钟冷却，冷却结束后重试成功。
	now = time.Date(2026, 1, 6, 17, 35, 0, 0, timeutil.CN)
	fail = true
	if err := job.Run(ctx); err == nil {
		t.Fatal("应返回错误")
	}
	if calls != 2 {
		t.Fatalf("calls = %d", calls)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("冷却期内仍执行: calls = %d", calls)
	}
	now = now.Add(16 * time.Minute)
	fail = false
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestBackfillWorker(t *testing.T) {
	st, db := newTestStore(t)
	ctx := context.Background()

	if err := st.SetMeta(ctx, "history_backfill", "1"); err != nil {
		t.Fatal(err)
	}
	_ = st.SetMeta(ctx, "history_backfill_from", "2025")
	_ = st.SetMeta(ctx, "history_backfill_to", "2026")

	var years []int
	job := BackfillWorker(st, func(_ context.Context, y int) error {
		years = append(years, y)
		return nil
	}, nil)

	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(years) != 2 || years[0] != 2025 || years[1] != 2026 {
		t.Fatalf("years = %v", years)
	}
	if v, _, _ := st.GetMeta(ctx, "history_backfill"); v != "0" {
		t.Fatalf("开关未关闭: %q", v)
	}

	// 开关关闭 → 不再执行。
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(years) != 2 {
		t.Fatalf("开关关闭后仍执行: %v", years)
	}

	// 已有完成标记的年份跳过（先清掉上一轮留下的 2026 标记）。
	if _, err := db.Exec(`DELETE FROM meta WHERE key='fetch:backfill:2026'`); err != nil {
		t.Fatal(err)
	}
	_ = st.SetMeta(ctx, "history_backfill", "1")
	_ = st.SetFetchMeta(ctx, "2025", "backfill")
	years = nil
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(years) != 1 || years[0] != 2026 {
		t.Fatalf("years = %v", years)
	}
}

func TestCBRescanJob(t *testing.T) {
	st, db := newTestStore(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code) VALUES('20260105','600000')`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 6, 18, 30, 0, 0, timeutil.CN)
	calls := 0
	fail := false
	job := CBRescanJob(st, func(context.Context) error {
		calls++
		if fail {
			return errors.New("down")
		}
		return nil
	}, func() time.Time { return now })

	if job.ShouldRun(time.Date(2026, 1, 6, 17, 59, 0, 0, timeutil.CN)) {
		t.Error("18:00 前不应运行")
	}
	if !job.ShouldRun(now) {
		t.Error("18:30 应运行")
	}

	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
	// 同一交易日不重复。
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("重复重扫: calls = %d", calls)
	}

	// 新交易日失败 → 不写标记，下次重试。
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code) VALUES('20260106','600000')`); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2026, 1, 7, 18, 30, 0, 0, timeutil.CN)
	fail = true
	if err := job.Run(ctx); err == nil {
		t.Fatal("应返回错误")
	}
	fail = false
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestBackfillWorkerCancel(t *testing.T) {
	st, _ := newTestStore(t)
	ctx := context.Background()
	_ = st.SetMeta(ctx, "history_backfill", "1")
	_ = st.SetMeta(ctx, "history_backfill_from", "2025")
	_ = st.SetMeta(ctx, "history_backfill_to", "2025")

	started := make(chan struct{})
	job := BackfillWorker(st, func(runCtx context.Context, _ int) error {
		close(started)
		<-runCtx.Done()
		return runCtx.Err()
	}, nil)

	done := make(chan error, 1)
	go func() { done <- job.Run(ctx) }()
	<-started
	if err := st.SetMeta(ctx, "history_backfill", "0"); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("停止后应正常退出: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("停止开关未及时取消运行中的年份")
	}
	if v, _, _ := st.GetMeta(ctx, "history_backfill_current"); v != "" {
		t.Fatalf("current = %q", v)
	}
	// 被取消的年份不应写完成标记。
	if v, ok, _ := st.GetFetchMeta(ctx, "2025", "backfill"); ok && v != "" {
		t.Fatalf("被取消年份写了完成标记: %q", v)
	}
}

func TestCronJobUsesRootContextAndTimeout(t *testing.T) {
	s := NewCron(discardLog(), timeutil.CN)
	root, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()
	s.SetRootContext(root)
	s.SetJobTimeout(50 * time.Millisecond)

	done := make(chan error, 1)
	if err := s.AddJob(&Job{
		Name: "ctx-timeout", Every: 5 * time.Millisecond,
		Run: func(ctx context.Context) error {
			<-ctx.Done()
			done <- ctx.Err()
			return ctx.Err()
		},
	}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.Stop(ctx)
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Job ctx = %v, want deadline exceeded", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Job 未在超时后收到取消")
	}
}

func TestCronJobCancelledByRoot(t *testing.T) {
	s := NewCron(discardLog(), timeutil.CN)
	root, cancelRoot := context.WithCancel(context.Background())
	s.SetRootContext(root)
	s.SetJobTimeout(time.Hour)

	started := make(chan struct{}, 1)
	done := make(chan error, 1)
	if err := s.AddJob(&Job{
		Name: "ctx-root", Every: 5 * time.Millisecond,
		Run: func(ctx context.Context) error {
			select {
			case started <- struct{}{}:
			default:
			}
			<-ctx.Done()
			done <- ctx.Err()
			return ctx.Err()
		},
	}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.Stop(ctx)
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("Job 未启动")
	}
	cancelRoot()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Job ctx = %v, want canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("root 取消后 Job 未收到取消")
	}
}

// TestDailyJobPersistsRetryWhenContextDeadline 复现日更超时后 ctx 已取消的场景：
// attempts/retry 必须仍能落库，避免每分钟立即重跑重任务。
func TestDailyJobPersistsRetryWhenContextDeadline(t *testing.T) {
	st, _ := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 15, 26, 0, 0, timeutil.CN) // 周一
	clock := func() time.Time { return now }

	calls := 0
	fail := true
	var cancelCurrent context.CancelFunc
	job := DailyJob(st, func(runCtx context.Context) error {
		calls++
		if fail {
			cancelCurrent()
			return runCtx.Err()
		}
		return nil
	}, clock)
	run := func() error {
		runCtx, cancel := context.WithCancel(context.Background())
		cancelCurrent = cancel
		defer cancel()
		return job.Run(runCtx)
	}

	if err := run(); !errors.Is(err, context.Canceled) {
		t.Fatalf("first run err = %v, want context.Canceled", err)
	}
	if v, ok, _ := st.GetMeta(ctx, "daily:attempts:20260105"); !ok || v != "1" {
		t.Fatalf("attempts = %q ok=%v, want 1", v, ok)
	}
	if v, ok, _ := st.GetMeta(ctx, "daily:retry:20260105"); !ok || v != now.Add(15*time.Minute).Format(time.RFC3339) {
		t.Fatalf("retry = %q ok=%v", v, ok)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("冷却期内重跑: calls=%d", calls)
	}

	// 第 2 次失败：attempts=2，继续冷却。
	now = now.Add(16 * time.Minute)
	if err := run(); !errors.Is(err, context.Canceled) {
		t.Fatalf("second run err = %v", err)
	}
	if v, _, _ := st.GetMeta(ctx, "daily:attempts:20260105"); v != "2" {
		t.Fatalf("attempts = %q, want 2", v)
	}
	// 第 3 次失败：当天停止重试。
	now = now.Add(16 * time.Minute)
	if err := run(); !errors.Is(err, context.Canceled) {
		t.Fatalf("third run err = %v", err)
	}
	if v, _, _ := st.GetMeta(ctx, "daily:attempts:20260105"); v != "3" {
		t.Fatalf("attempts = %q, want 3", v)
	}
	now = now.Add(time.Minute)
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("达到 3 次后仍重跑: calls=%d", calls)
	}

	// 次日恢复执行并成功落完成标记。
	now = time.Date(2026, 1, 6, 15, 26, 0, 0, timeutil.CN)
	fail = false
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("次日 calls=%d, want 4", calls)
	}
	if _, ok, _ := st.GetFetchMeta(ctx, "20260106", "daily"); !ok {
		t.Fatal("成功执行后未写入 daily 完成标记")
	}
}

// TestAuctionValidationJobPersistsRetryWhenContextDeadline 验证历史验证超时后
// 同样按 15 分钟冷却、最多 3 次，而不是每 5 分钟无限重算。
func TestAuctionValidationJobPersistsRetryWhenContextDeadline(t *testing.T) {
	st, _ := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 17, 35, 0, 0, timeutil.CN) // 周一
	clock := func() time.Time { return now }

	calls := 0
	var cancelCurrent context.CancelFunc
	job := AuctionValidationJob(st, func(runCtx context.Context) error {
		calls++
		cancelCurrent()
		return runCtx.Err()
	}, clock)
	run := func() error {
		runCtx, cancel := context.WithCancel(context.Background())
		cancelCurrent = cancel
		defer cancel()
		return job.Run(runCtx)
	}

	if err := run(); !errors.Is(err, context.Canceled) {
		t.Fatalf("first run err = %v", err)
	}
	if v, ok, _ := st.GetMeta(ctx, "auction:validation:attempts:20260105"); !ok || v != "1" {
		t.Fatalf("attempts = %q ok=%v, want 1", v, ok)
	}
	if v, ok, _ := st.GetMeta(ctx, "auction:validation:retry:20260105"); !ok || v != now.Add(15*time.Minute).Format(time.RFC3339) {
		t.Fatalf("retry = %q ok=%v", v, ok)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("冷却期内重跑: calls=%d", calls)
	}

	now = now.Add(16 * time.Minute)
	if err := run(); !errors.Is(err, context.Canceled) {
		t.Fatalf("second run err = %v", err)
	}
	now = now.Add(16 * time.Minute)
	if err := run(); !errors.Is(err, context.Canceled) {
		t.Fatalf("third run err = %v", err)
	}
	now = now.Add(5 * time.Minute)
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("达到 3 次后仍重跑: calls=%d", calls)
	}
}
