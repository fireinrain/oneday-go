package auction

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	AdjustEvents(ctx context.Context, code string) ([]klineadjust.Event, error)
	AdjustEventsMany(ctx context.Context, codes []string) (map[string][]klineadjust.Event, error)
	CallAuctionDailyStatDates(ctx context.Context) ([]string, error)
	CallAuctionDailyStats(ctx context.Context, limit int) ([]map[string]any, error)
	CallAuctionDates(ctx context.Context) ([]string, error)
	CallAuctionRows(ctx context.Context, date string) ([]map[string]any, error)
	CallAuctionRowsForDates(ctx context.Context, dates []string) ([]map[string]any, error)
	GetFetchMeta(ctx context.Context, date string, kind string) (string, bool, error)
	GetMeta(ctx context.Context, key string) (string, bool, error)
	GetPool(ctx context.Context, kind store.PoolKind, start string, end string) ([]map[string]any, error)
	IndustryMapFor(ctx context.Context, codes []string) (map[string]string, error)
	KlineDatesBefore(ctx context.Context, end string, n int, exclusive bool) ([]string, error)
	KlineDatesRecent(ctx context.Context, limit int) ([]string, error)
	KlineSeriesMany(ctx context.Context, codes []string, start string, end string) (map[string][]map[string]any, error)
	LimitUpCodes(ctx context.Context, start string, end string) ([]string, error)
	KlinesBetween(ctx context.Context, codes []string, start string, end string) ([]store.KlineLite, error)
	NextOpenDays(ctx context.Context, date string, n int) ([]string, error)
	NextOpenDaysMap(ctx context.Context, dates []string) (map[string]string, error)
	MarketAmountRange(ctx context.Context, start string, end string) (map[string]store.MarketAmount, error)
	PoolDates(ctx context.Context) ([]string, error)
	PrevTradingDay(ctx context.Context, date string) (string, error)
	RebuildCallAuctionDailyStats(ctx context.Context, dates []string) (int, error)
	SetFetchMeta(ctx context.Context, date string, kind string) error
	SetMeta(ctx context.Context, key string, value string) error
	UpsertCallAuctionSnapshot(ctx context.Context, rows []map[string]any) (int, error)
}
