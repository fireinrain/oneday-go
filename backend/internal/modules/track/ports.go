package track

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	AdjustEvents(ctx context.Context, code string) ([]klineadjust.Event, error)
	AdjustEventsMany(ctx context.Context, codes []string) (map[string][]klineadjust.Event, error)
	AddTrackPool(ctx context.Context, row map[string]any) (int64, error)
	AddTrackPools(ctx context.Context, rows []map[string]any) (int, error)
	DistinctTrackZTDates(ctx context.Context) ([]string, error)
	GetPool(ctx context.Context, kind store.PoolKind, start string, end string) ([]map[string]any, error)
	KlineRange(ctx context.Context, code string, start string, end string) ([]map[string]any, error)
	KlineSeriesMany(ctx context.Context, codes []string, start string, end string) (map[string][]map[string]any, error)
	MarketAmountRange(ctx context.Context, start string, end string) (map[string]store.MarketAmount, error)
	PoolDates(ctx context.Context) ([]string, error)
	PurgeTrackDead(ctx context.Context, days int, dryRun bool) (map[string]any, error)
	RemoveTrackPool(ctx context.Context, id int64) error
	SaveTrackDaily(ctx context.Context, rows []map[string]any) error
	SectorFlow(ctx context.Context, date string, biz string, src store.FlowSource) ([]map[string]any, error)
	TrackByCodeZT(ctx context.Context, code string, ztDate string) (map[string]any, error)
	TrackExistingCodes(ctx context.Context, ztDate string) (map[string]bool, error)
	TrackByID(ctx context.Context, id int64) (map[string]any, error)
	TrackDaily(ctx context.Context, id int64) ([]map[string]any, error)
	TrackPool(ctx context.Context, f store.TrackFilter) ([]map[string]any, error)
	TrackSummary(ctx context.Context, days int) (map[string]any, error)
	UpdateTrackPool(ctx context.Context, id int64, fields map[string]any) error
}
