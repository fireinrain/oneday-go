package jobs

import (
	"context"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// WencaiSubscriptionJob 在交易日收盘后（15:40 ~ 23:55，每 5 分钟）运行问财策略订阅。
//
// 幂等由 run 内部保证：同一订阅同一交易日成功/空结果/结果过大后不再重复运行；
// 失败最多重试 3 次，每次间隔 15 分钟。非交易日由 run 内读取交易日历跳过。
func WencaiSubscriptionJob(run func(ctx context.Context, now time.Time) error, now Clock) *Job {
	return &Job{
		Name:  "wencai-subscriptions",
		Every: 5 * time.Minute,
		ShouldRun: func(t time.Time) bool {
			if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				return false
			}
			hm := t.Hour()*100 + t.Minute()
			return hm >= 1540 && hm <= 2355
		},
		Run: func(ctx context.Context) error {
			return run(ctx, clockOf(now).In(timeutil.CN))
		},
	}
}
