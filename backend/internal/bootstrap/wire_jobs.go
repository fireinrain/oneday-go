package bootstrap

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/jobs"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auction"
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
	addJob := func(j *jobs.Job) {
		if j == nil {
			return
		}
		if err := in.scheduler.AddJob(j); err != nil && in.log != nil {
			in.log.Warn("注册后台任务失败", "job", j.Name, "error", err)
		}
	}

	if w.ntSvc != nil {
		addJob(jobs.NTSyncJob(in.store, func(ctx context.Context) error {
			_, err := w.ntSvc.SyncIncremental(ctx)
			return err
		}, nil))
	}
	if w.hotSvc != nil {
		addJob(jobs.HotRankJob(in.store, func(ctx context.Context) error {
			_, err := w.hotSvc.Capture(ctx, 12)
			return err
		}, nil))
	}
	if w.cbSvc != nil {
		addJob(jobs.CBRescanJob(in.store, func(ctx context.Context) error {
			_, err := w.cbSvc.Rescan(ctx, 45)
			return err
		}, nil))
	}
	if in.proxyPool != nil {
		addJob(jobs.ProxyPoolJob(in.proxyPool))
	}
	if w.auctionSvc != nil {
		addJob(jobs.AuctionJob(in.store, func(ctx context.Context) error {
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
	if w.auctionSvc != nil {
		auctionSvc := w.auctionSvc
		addJob(jobs.AuctionValidationJob(in.store, func(ctx context.Context) error {
			res, err := auctionSvc.ComputeAndSaveValidation(ctx, auction.DefaultValidationMaxDates)
			if err != nil {
				return err
			}
			if in.log != nil {
				in.log.Info("集合竞价历史验证预计算完成",
					"days", res.Days, "samples", res.Samples, "generated_at", res.GeneratedAt)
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
		addJob(jobs.DailyJob(in.store, dailyRun, nil))
	}
	if w.runYear != nil {
		addJob(jobs.BackfillWorker(in.store, w.runYear, nil))
	}
	if w.wencaiSvc != nil {
		svc := w.wencaiSvc
		addJob(jobs.WencaiSubscriptionJob(func(ctx context.Context, now time.Time) error {
			return svc.RunDueSubscriptions(ctx, now)
		}, nil))
	}
}
