package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Clock 便于测试注入时间。
type Clock func() time.Time

func clockOf(c Clock) time.Time {
	if c != nil {
		return c()
	}
	return time.Now()
}

// HotRankSlot 返回 25 分钟粒度的快照戳（与热榜模块一致）。
func HotRankSlot(now time.Time) string {
	t := now.In(timeutil.CN)
	return t.Format("2006010215") + fmt.Sprintf("%02d", t.Minute()-t.Minute()%25)
}

// HotRankJob 在 9:55~22:30 每 25 分钟抓一次热榜；当前档已有快照则跳过。
//
// 触发窗口覆盖整个档的前半程（minute%25 < 13），显著提高各档的落库命中率，
// 让 Live 更多走 from_db 的读库快路径。已有快照时 Run 会直接返回，不会重复抓取。
func HotRankJob(st *store.Store, capture JobFunc, now Clock) *Job {
	return &Job{
		Name:  "hot-rank",
		Every: time.Minute,
		ShouldRun: func(t time.Time) bool {
			hm := t.Hour()*100 + t.Minute()
			return hm >= 955 && hm <= 2230 && t.Minute()%25 < 13
		},
		Run: func(ctx context.Context) error {
			ts := HotRankSlot(clockOf(now))
			if rows, err := st.HotRankSnapshot(ctx, ts); err == nil && len(rows) > 0 {
				return nil
			}
			return capture(ctx)
		},
	}
}

// AuctionJob 在交易日 9:26~9:29 每 20 秒采集一次竞价快照。
func AuctionJob(st *store.Store, capture JobFunc, now Clock) *Job {
	return &Job{
		Name:  "auction",
		Every: 20 * time.Second,
		ShouldRun: func(t time.Time) bool {
			if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				return false
			}
			hm := t.Hour()*100 + t.Minute()
			return hm >= 926 && hm <= 929
		},
		Run: func(ctx context.Context) error {
			today := clockOf(now).In(timeutil.CN).Format(timeutil.DateLayout)
			if open, err := st.IsTradingDay(ctx, today); err == nil && open != nil && !*open {
				return nil
			}
			return capture(ctx)
		},
	}
}

// AuctionValidationJob 在交易日 17:35 后预计算集合竞价历史验证并持久化结果，
// 让页面请求只读缓存、不在请求线程里跑完整回测。成功后写当日完成标记；
// 失败最多重试 3 次（间隔 15 分钟），避免收盘后 CPU 被反复重算打满。
func AuctionValidationJob(st *store.Store, run JobFunc, now Clock) *Job {
	return &Job{
		Name:  "auction-validation",
		Every: 5 * time.Minute,
		ShouldRun: func(t time.Time) bool {
			if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				return false
			}
			return t.Hour()*100+t.Minute() >= 1735
		},
		Run: func(ctx context.Context) error {
			cur := clockOf(now).In(timeutil.CN)
			today := cur.Format(timeutil.DateLayout)
			if open, err := st.IsTradingDay(ctx, today); err == nil && open != nil && !*open {
				return nil
			}
			if v, ok := getMetaLog(ctx, st, "auction:validation:daily:"+today); ok && v != "" {
				return nil
			}
			if until, ok := getMetaLog(ctx, st, "auction:validation:retry:"+today); ok && until != "" {
				if t, err := time.Parse(time.RFC3339, until); err == nil && cur.Before(t) {
					return nil
				}
			}
			attemptsKey := "auction:validation:attempts:" + today
			retryKey := "auction:validation:retry:" + today
			if metaInt(ctx, st, attemptsKey) >= 3 {
				return nil
			}
			err := run(ctx)
			mctx, cancel := newJobMetaContext()
			defer cancel()
			if err == nil {
				_ = setMetaLog(mctx, st, retryKey, "")
				_ = setMetaLog(mctx, st, attemptsKey, "0")
				return st.SetMeta(mctx, "auction:validation:daily:"+today, cur.Format(time.RFC3339))
			}
			attempts := metaInt(mctx, st, attemptsKey) + 1
			_ = setMetaLog(mctx, st, attemptsKey, strconv.Itoa(attempts))
			if attempts >= 3 {
				// 当天不再重试，次日重新开始。
				tomorrow := cur.AddDate(0, 0, 1)
				_ = setMetaLog(mctx, st, retryKey,
					time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 0, 0, 0, 0, timeutil.CN).Format(time.RFC3339))
			} else {
				_ = setMetaLog(mctx, st, retryKey, cur.Add(15*time.Minute).Format(time.RFC3339))
			}
			return err
		},
	}
}

// NTSyncJob 在每日 02:00~02:05 做一次国家队增量同步（meta 幂等）。
func NTSyncJob(st *store.Store, syncFn JobFunc, now Clock) *Job {
	return &Job{
		Name:  "nt-sync",
		Every: 5 * time.Minute,
		ShouldRun: func(t time.Time) bool {
			hm := t.Hour()*100 + t.Minute()
			return hm >= 200 && hm <= 205
		},
		Run: func(ctx context.Context) error {
			cur := clockOf(now).In(timeutil.CN)
			today := cur.Format(timeutil.DateLayout)
			key := "nt_daily_sync:" + today
			if v, ok := getMetaLog(ctx, st, key); ok && v != "" {
				return nil
			}
			if err := syncFn(ctx); err != nil {
				return err
			}
			return st.SetMeta(ctx, key, cur.Format(time.RFC3339))
		},
	}
}

// DailyJob 交易日 15:25 后执行日更：成功写 fetch:daily:<date> 标记，
// 失败最多重试 3 次（每次间隔 15 分钟），之后当天不再重试。
func DailyJob(st *store.Store, run JobFunc, now Clock) *Job {
	return &Job{
		Name:  "daily",
		Every: time.Minute,
		ShouldRun: func(t time.Time) bool {
			if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				return false
			}
			return t.Hour()*100+t.Minute() >= 1525
		},
		Run: func(ctx context.Context) error {
			cur := clockOf(now).In(timeutil.CN)
			today := cur.Format(timeutil.DateLayout)
			if open, err := st.IsTradingDay(ctx, today); err == nil && open != nil && !*open {
				return nil
			}
			if v, ok := getMetaLog(ctx, st, store.FetchMetaKey("daily", today)); ok && v != "" {
				return nil
			}
			if until, ok := getMetaLog(ctx, st, "daily:retry:"+today); ok && until != "" {
				if t, err := time.Parse(time.RFC3339, until); err == nil && cur.Before(t) {
					return nil
				}
			}

			err := run(ctx)
			mctx, cancel := newJobMetaContext()
			defer cancel()
			if err == nil {
				_ = setMetaLog(mctx, st, "daily:retry:"+today, "")
				_ = setMetaLog(mctx, st, "daily:attempts:"+today, "0")
				return st.SetFetchMeta(mctx, today, "daily")
			}

			attempts := metaInt(mctx, st, "daily:attempts:"+today) + 1
			_ = setMetaLog(mctx, st, "daily:attempts:"+today, strconv.Itoa(attempts))
			if attempts >= 3 {
				// 当天不再重试（次日重新开始）。
				tomorrow := cur.AddDate(0, 0, 1)
				_ = setMetaLog(mctx, st, "daily:retry:"+today,
					time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 0, 0, 0, 0, timeutil.CN).Format(time.RFC3339))
			} else {
				_ = setMetaLog(mctx, st, "daily:retry:"+today,
					cur.Add(15*time.Minute).Format(time.RFC3339))
			}
			return err
		},
	}
}

// BackfillWorker 轮询 history_backfill 开关，未打完成标记的年份依次回补。
func BackfillWorker(st *store.Store, runYear func(ctx context.Context, year int) error, now Clock) *Job {
	return &Job{
		Name:  "backfill",
		Every: 5 * time.Second,
		Run: func(ctx context.Context) error {
			on, ok := getMetaLog(ctx, st, "history_backfill")
			if !ok || on != "1" {
				return nil
			}
			from := metaIntDefault(ctx, st, "history_backfill_from", 2008)
			to := metaIntDefault(ctx, st, "history_backfill_to", clockOf(now).In(timeutil.CN).Year())
			force, _ := getMetaLog(ctx, st, "history_backfill_force")

			for y := from; y <= to; y++ {
				if v, _ := getMetaLog(ctx, st, "history_backfill"); v != "1" {
					setMetaLog(ctx, st, "history_backfill_current", "")
					return nil
				}
				if v, ok := getFetchMetaLog(ctx, st, strconv.Itoa(y), "backfill"); ok && v != "" && force != "1" {
					continue
				}
				setMetaLog(ctx, st, "history_backfill_current", strconv.Itoa(y))
				err := runYearCancellable(ctx, st, runYear, y)
				if v, _ := getMetaLog(ctx, st, "history_backfill"); v != "1" {
					// 停止开关已关闭：取消生效，不再继续后续年份。
					setMetaLog(ctx, st, "history_backfill_current", "")
					return nil
				}
				if err != nil {
					return err
				}
				setFetchMetaLog(ctx, st, strconv.Itoa(y), "backfill")
			}
			setMetaLog(ctx, st, "history_backfill_current", "")
			return st.SetMeta(ctx, "history_backfill", "0")
		},
	}
}

// backfillStopPoll 是运行中检查停止开关的间隔。
const backfillStopPoll = time.Second

// runYearCancellable 在 runYear 运行期间轮询停止开关；开关关闭时取消其上下文，
// 使当前年份最多再处理完一个标的即退出。
func runYearCancellable(ctx context.Context, st *store.Store, runYear func(context.Context, int) error, year int) error {
	runCtx, cancel := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		ticker := time.NewTicker(backfillStopPoll)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				if v, _ := getMetaLog(ctx, st, "history_backfill"); v != "1" {
					cancel()
					return
				}
			}
		}
	}()
	err := runYear(runCtx, year)
	cancel()
	<-watchDone
	return err
}

// jobMetaTimeout 是任务结束后写入重试/完成元数据的独立超时。
// 任务超时失败时业务 ctx 已取消，不能再用它读写元数据，否则 attempts/retry 会静默丢失，
// 导致调度器每个 tick 都立即重新执行重任务。
const jobMetaTimeout = 3 * time.Second

func newJobMetaContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), jobMetaTimeout)
}

func metaInt(ctx context.Context, st *store.Store, key string) int {
	raw, ok, err := st.GetMeta(ctx, key)
	if err != nil || !ok {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return n
}

func metaIntDefault(ctx context.Context, st *store.Store, key string, def int) int {
	raw, ok, err := st.GetMeta(ctx, key)
	if err != nil || !ok || raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

// CBRescanJob 18:00 后对最近交易日重扫可转债放量（按交易日幂等）。
func CBRescanJob(st *store.Store, rescan JobFunc, now Clock) *Job {
	return &Job{
		Name:  "cb-rescan",
		Every: 5 * time.Minute,
		ShouldRun: func(t time.Time) bool {
			return t.Hour() >= 18
		},
		Run: func(ctx context.Context) error {
			dates, err := st.PoolDates(ctx)
			if err != nil {
				return err
			}
			if len(dates) == 0 {
				return nil
			}
			latest := dates[len(dates)-1]
			key := "cb_volume_rescan:" + latest
			if v, ok := getMetaLog(ctx, st, key); ok && v != "" {
				return nil
			}
			if err := rescan(ctx); err != nil {
				return err
			}
			return st.SetMeta(ctx, key, clockOf(now).In(timeutil.CN).Format(time.RFC3339))
		},
	}
}

// getMetaLog 读取元数据并在失败时记录告警：元数据读写失败不应阻断调度主流程，
// 但必须留痕，避免静默丢失重试/开关状态。
func getMetaLog(ctx context.Context, st *store.Store, key string) (string, bool) {
	v, ok, err := st.GetMeta(ctx, key)
	if err != nil && ctx.Err() == nil {
		slog.Default().Warn("jobs: 读取元数据失败", "key", key, "error", err)
	}
	return v, ok
}

// setMetaLog 写入元数据，失败时记录告警并返回错误（调用方按需决定是否中断）。
func setMetaLog(ctx context.Context, st *store.Store, key, val string) error {
	err := st.SetMeta(ctx, key, val)
	if err != nil && ctx.Err() == nil {
		slog.Default().Warn("jobs: 写入元数据失败", "key", key, "error", err)
	}
	return err
}

func getFetchMetaLog(ctx context.Context, st *store.Store, date, kind string) (string, bool) {
	v, ok, err := st.GetFetchMeta(ctx, date, kind)
	if err != nil && ctx.Err() == nil {
		slog.Default().Warn("jobs: 读取抓取标记失败", "date", date, "kind", kind, "error", err)
	}
	return v, ok
}

func setFetchMetaLog(ctx context.Context, st *store.Store, date, kind string) error {
	err := st.SetFetchMeta(ctx, date, kind)
	if err != nil && ctx.Err() == nil {
		slog.Default().Warn("jobs: 写入抓取标记失败", "date", date, "kind", kind, "error", err)
	}
	return err
}
