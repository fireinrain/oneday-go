package hotrank

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	HotRankPrevTS(ctx context.Context, ts string) (string, error)
	HotRankRange(ctx context.Context, start string, end string, source string) ([]map[string]any, error)
	HotRankSnapshot(ctx context.Context, ts string) ([]map[string]any, error)
	HotRankSnapshotTimes(ctx context.Context) ([]string, error)
	HotRankTrend(ctx context.Context, code string, source string, start string, end string) ([]map[string]any, error)
	SaveHotRankSnapshot(ctx context.Context, rows []store.HotRankRow) (int, error)
	StockNameMap(ctx context.Context) (map[string]string, error)
}
