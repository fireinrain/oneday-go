package xuanxue

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	AdjustEventsMany(ctx context.Context, codes []string) (map[string][]klineadjust.Event, error)
	DayKlines(ctx context.Context, dates []string) (map[string]map[string]store.KlineFull, error)
	DistinctKlineDatesBefore(ctx context.Context, date string, limit int) ([]string, error)
	GetPool(ctx context.Context, kind store.PoolKind, start string, end string) ([]map[string]any, error)
	HolidayLengthWithin(ctx context.Context, days int, fromDate string) (int, error)
	KlineDatesBefore(ctx context.Context, end string, n int, exclusive bool) ([]string, error)
	KlinePoints(ctx context.Context, codes []string, dates []string) ([]store.KlinePoint, error)
	KlinesBetween(ctx context.Context, codes []string, start string, end string) ([]store.KlineLite, error)
	KlinesOnDate(ctx context.Context, date string, codes []string) (map[string]store.OHLC, error)
	PoolDates(ctx context.Context) ([]string, error)
	StockNames(ctx context.Context) (map[string]string, error)
}
