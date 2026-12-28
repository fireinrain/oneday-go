package strategy

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	CountPickPerf(ctx context.Context, f store.PickPerfFilter) (int, error)
	GetPool(ctx context.Context, kind store.PoolKind, start string, end string) ([]map[string]any, error)
	KlineCloseAndNext(ctx context.Context, codes []string, date string) (map[string]store.KlineCloseNext, error)
	AdjustEvents(ctx context.Context, code string) ([]klineadjust.Event, error)
	AdjustEventsMany(ctx context.Context, codes []string) (map[string][]klineadjust.Event, error)
	KlineCodesByAmount(ctx context.Context, date string, minAmount float64) ([]string, error)
	KlineMaxDate(ctx context.Context, code string) (string, error)
	KlineRange(ctx context.Context, code string, start string, end string) ([]map[string]any, error)
	KlineSeriesMany(ctx context.Context, codes []string, start string, end string) (map[string][]map[string]any, error)
	ListPickPerf(ctx context.Context, f store.PickPerfFilter, limit int, offset int) ([]map[string]any, error)
	MarketAmountRange(ctx context.Context, start string, end string) (map[string]store.MarketAmount, error)
	MarketSnapshot(ctx context.Context, date string) ([]map[string]any, error)
	NextOpenDays(ctx context.Context, date string, n int) ([]string, error)
	PendingPickPerfDatesBefore(ctx context.Context, cutoff string) ([]string, error)
	PendingPickPerfReasonCounts(ctx context.Context) (map[string]int, error)
	PickPerfCounts(ctx context.Context, start string, end string, onlyTradeable bool) (map[string]int, error)
	PickPerfDates(ctx context.Context) ([]string, error)
	PickPerfOverlap(ctx context.Context, start string, end string) ([]map[string]any, error)
	PickPerfSnapshots(ctx context.Context, date string) (map[string]map[string]any, error)
	PickPerfSummary(ctx context.Context, start string, end string, onlyTradeable bool) ([]map[string]any, error)
	PoolDates(ctx context.Context) ([]string, error)
	StockNames(ctx context.Context) (map[string]string, error)
	UpsertPickPerf(ctx context.Context, rows []map[string]any) (int, error)
	UpsertPickPerfSnapshots(ctx context.Context, rows []map[string]any) (int, error)
}
