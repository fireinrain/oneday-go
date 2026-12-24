package zengzt

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	GetPool(ctx context.Context, kind store.PoolKind, start string, end string) ([]map[string]any, error)
	RecentTradingDays(ctx context.Context, end string, n int) ([]string, error)
}
