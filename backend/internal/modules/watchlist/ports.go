package watchlist

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	AddToWatchlistGroup(ctx context.Context, groupID int64, watchlistID int64) (bool, error)
	AddWatchlist(ctx context.Context, code string, name string, kind string, addPrice *float64) (int64, error)
	CreateWatchlistGroup(ctx context.Context, name string) (int64, error)
	DeleteWatchlistGroup(ctx context.Context, id int64) (bool, error)
	ImportWatchlist(ctx context.Context, groups []store.ImportGroup, rows []store.ImportStock, targetGroupID *int64, prices map[string]*float64) (store.ImportResult, error)
	ListWatchlist(ctx context.Context) ([]map[string]any, error)
	ListWatchlistGroups(ctx context.Context) ([]map[string]any, error)
	RemoveFromWatchlistGroup(ctx context.Context, groupID int64, watchlistID int64) (bool, error)
	RemoveWatchlist(ctx context.Context, id int64) (bool, error)
	RemoveWatchlistMany(ctx context.Context, ids []int64) (int, error)
	SetWatchlistAlerts(ctx context.Context, id int64, a store.WatchlistAlerts) error
	UpdateWatchlistGroup(ctx context.Context, id int64, name *string, sortOrder *int) (bool, error)
}
