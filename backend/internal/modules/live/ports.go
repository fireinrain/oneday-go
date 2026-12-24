package live

import "context"

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	GetYesterdayZTPerf(ctx context.Context, date string) ([]map[string]any, error)
	SaveYesterdayZTPerf(ctx context.Context, rows []map[string]any) (int, error)
	YesterdayZTPerfExists(ctx context.Context, date string) (bool, error)
	YesterdayZTPerfStats(ctx context.Context, days int) ([]map[string]any, error)
}
