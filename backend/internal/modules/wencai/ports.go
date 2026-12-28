package wencai

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是问财收藏/策略订阅所需的持久化能力（由 *store.Store 实现）。
type Store interface {
	ListWencaiFavorites(ctx context.Context, userID int64) ([]store.WencaiFavorite, error)
	GetWencaiFavoriteByHash(ctx context.Context, userID int64, hash string) (*store.WencaiFavorite, error)
	AddWencaiFavorite(ctx context.Context, userID int64, question, queryType, hash, note string) (store.WencaiFavorite, error)
	DeleteWencaiFavorite(ctx context.Context, userID, id int64) (bool, error)

	ListWencaiSubscriptions(ctx context.Context, userID int64) ([]store.WencaiSubscription, error)
	ListEnabledWencaiSubscriptions(ctx context.Context) ([]store.WencaiSubscription, error)
	GetWencaiSubscription(ctx context.Context, id int64) (*store.WencaiSubscription, error)
	GetWencaiSubscriptionByHash(ctx context.Context, userID int64, hash string) (*store.WencaiSubscription, error)
	CreateWencaiSubscription(ctx context.Context, sub store.WencaiSubscription) (store.WencaiSubscription, error)
	UpdateWencaiSubscription(ctx context.Context, id int64, name, question, queryType, hash string, enabled bool, resetLast bool, updatedAt string) (bool, error)
	DeleteWencaiSubscription(ctx context.Context, id int64) (bool, error)

	GetWencaiSubscriptionRunByDate(ctx context.Context, subscriptionID int64, tradeDate string) (*store.WencaiSubscriptionRun, error)
	GetWencaiSubscriptionRun(ctx context.Context, subscriptionID, runID int64) (*store.WencaiSubscriptionRun, error)
	ListWencaiSubscriptionRuns(ctx context.Context, subscriptionID int64, limit int) ([]store.WencaiSubscriptionRun, error)
	SaveWencaiSubscriptionRun(ctx context.Context, run store.WencaiSubscriptionRun, picks []store.WencaiSubscriptionPick) (int64, error)
	ListWencaiSubscriptionPicks(ctx context.Context, runID int64) ([]store.WencaiSubscriptionPick, error)
	ListWencaiSubscriptionPicksForRuns(ctx context.Context, runIDs []int64) ([]store.WencaiSubscriptionPick, error)

	AdjustEventsMany(ctx context.Context, codes []string) (map[string][]klineadjust.Event, error)
	LatestKlineMany(ctx context.Context, codes []string) (map[string]map[string]any, error)
	IsTradingDay(ctx context.Context, date string) (*bool, error)
	LatestOpenDayOnOrBefore(ctx context.Context, date string) (string, error)
}
