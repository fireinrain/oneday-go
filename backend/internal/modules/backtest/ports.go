package backtest

import (
	"context"

	strategymod "github.com/fireinrain/oneday-go/backend/internal/modules/strategy"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
// 回测复用策略选股，因此包含 strategy.Store 的全部能力。
type Store interface {
	strategymod.Store
	KlineRange(ctx context.Context, code string, start string, end string) ([]map[string]any, error)
	KlineSeriesMany(ctx context.Context, codes []string, start string, end string) (map[string][]map[string]any, error)
	RecentBacktestRuns(ctx context.Context, limit int) ([]map[string]any, error)
	SaveBacktestRun(ctx context.Context, strategy string, from string, to string, params map[string]any, metrics map[string]any) (int64, error)
	TradingDaysBetween(ctx context.Context, start string, end string) ([]string, error)
}
