package jobs

import (
	"context"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/proxypool"
)

// ProxyPoolJob 每 30 分钟检查一次 socks5 节点是否过期（距上次刷新超过 6 小时），
// 过期则重新拉取（同时刷新 Redis 缓存）。与 Python scheduler._proxy_loop 一致。
func ProxyPoolJob(pool *proxypool.Pool) *Job {
	return &Job{
		Name:  "proxy",
		Every: 30 * time.Minute,
		Run: func(ctx context.Context) error {
			if pool == nil || !pool.Stale() {
				return nil
			}
			pool.RefreshProxies(ctx)
			return nil
		},
	}
}
