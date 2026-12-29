package dataadmin

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	SetDatabasePath(path string)
	DatabaseSize() map[string]any
	GetPool(ctx context.Context, kind store.PoolKind, start string, end string) ([]map[string]any, error)
	IsTradingDay(ctx context.Context, date string) (*bool, error)
	KlineDatesRecent(ctx context.Context, limit int) ([]string, error)
	KlineMaxDates(ctx context.Context) (map[string]string, error)
	KlineStatsFast(ctx context.Context) (dates int, codes int, maxDate string, err error)
	KlineYearStatRows(ctx context.Context) ([]map[string]any, error)
	MaxDateForTable(ctx context.Context, table string) (*string, error)
	NextTradingDay(ctx context.Context, date string) (string, error)
	PendingPickPerfReasonCounts(ctx context.Context) (map[string]int, error)
	PickPerfCostGap(ctx context.Context) (map[string]int, error)
	PoolDates(ctx context.Context) ([]string, error)
	PoolExists(ctx context.Context, kind store.PoolKind, date string) (bool, error)
	PrevTradingDay(ctx context.Context, date string) (string, error)
	SaveDailyKline(ctx context.Context, rows []map[string]any) (int, error)
	SaveMarketSnapshot(ctx context.Context, date string, rows []map[string]any) (int, error)
	SetFetchMeta(ctx context.Context, date string, kind string) error
	SnapshotExists(ctx context.Context, date string) (bool, error)
	StockCodes(ctx context.Context) ([]string, error)
	StockListBasic(ctx context.Context) ([]map[string]any, error)
	TradingDaysBetween(ctx context.Context, start string, end string) ([]string, error)
	UpdateLimitUpReasons(ctx context.Context, date string, reasons map[string]string) (int, error)
	PurgeBeijingData(ctx context.Context) (*store.PurgeBeijingResult, error)
	PurgeBeijingDataWithProgress(ctx context.Context, progress store.PurgeProgressFunc) (*store.PurgeBeijingResult, error)
}
