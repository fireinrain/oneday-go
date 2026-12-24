package calendar

import "context"

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	CalendarYear(ctx context.Context, year int) ([]string, error)
	CalendarYearExists(ctx context.Context, year int) (bool, error)
	IsTradingDay(ctx context.Context, date string) (*bool, error)
	SaveTradeCalendar(ctx context.Context, dates []string) (int, error)
}
