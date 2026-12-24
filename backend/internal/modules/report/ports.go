package report

import "context"

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	IsTradingDay(ctx context.Context, date string) (*bool, error)
	RecentTradingDays(ctx context.Context, end string, n int) ([]string, error)
}
