package backfill

import "context"

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	CalendarYear(ctx context.Context, year int) ([]string, error)
	DeleteKlineYear(ctx context.Context, year int) (int, error)
	GetFetchMeta(ctx context.Context, date string, kind string) (string, bool, error)
	GetMeta(ctx context.Context, key string) (string, bool, error)
	KlineYearCodeCounts(ctx context.Context) ([]map[string]any, error)
	KlineYearStatRows(ctx context.Context) ([]map[string]any, error)
	RefreshKlineYearStat(ctx context.Context) (int, int, error)
	SetMarketAmount(ctx context.Context, date string, sh *float64, sz *float64, total *float64) error
	SetMeta(ctx context.Context, key string, value string) error
	StockCodeCount(ctx context.Context) (int, error)
}
