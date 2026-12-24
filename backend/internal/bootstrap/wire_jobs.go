package bootstrap

import (
	"context"
	"fmt"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/jobs"
)

// wireJobs 把全部后台调度任务注册到 Cron。
// 必须在 Scheduler.Start 之前调用；scheduler 为 nil（未启用）时不做任何事。
func wireJobs(in *infra, w *moduleWiring) {
	if in.scheduler == nil || in.store == nil {
		return
	}
	if w == nil {
		return
	}

	if w.ntSvc != nil {
		_ = in.scheduler.AddJob(jobs.NTSyncJob(in.store, func(ctx context.Context) error {
			_, err := w.ntSvc.SyncIncremental(ctx)
			return err
		}, nil))
	}
	if w.hotSvc != nil {
		_ = in.scheduler.AddJob(jobs.HotRankJob(in.store, func(ctx context.Context) error {
			_, err := w.hotSvc.Capture(ctx, 12)
			return err
		}, nil))
	}
	if w.cbSvc != nil {
		_ = in.scheduler.AddJob(jobs.CBRescanJob(in.store, func(ctx context.Context) error {
			_, err := w.cbSvc.Rescan(ctx, 45)
			return err
		}, nil))
	}
	if in.proxyPool != nil {
		_ = in.scheduler.AddJob(jobs.ProxyPoolJob(in.proxyPool))
	}
	if w.auctionSvc != nil {
		_ = in.scheduler.AddJob(jobs.AuctionJob(in.store, func(ctx context.Context) error {
			res, err := w.auctionSvc.Capture(ctx, "", false)
			if err != nil {
				return err
			}
			if in.log != nil && res["status"] != "cached" {
				in.log.Info("竞价自动采集",
					"date", res["date"], "status", res["status"], "count", res["count"],
					"kept", res["kept"], "total", res["total"], "coverage", res["coverage"],
					"dead_batches", res["dead_batches"], "attempt", res["attempt"])
			}
			return nil
		}, nil))
	}
	if w.dailySteps != nil {
		dailyRun := func(ctx context.Context) error {
			if failed := w.dailySteps(ctx, false); len(failed) > 0 {
				return fmt.Errorf("日更失败步骤: %s", strings.Join(failed, ", "))
			}
			return nil
		}
		_ = in.scheduler.AddJob(jobs.DailyJob(in.store, dailyRun, nil))
	}
	if w.runYear != nil {
		_ = in.scheduler.AddJob(jobs.BackfillWorker(in.store, w.runYear, nil))
	}
}
