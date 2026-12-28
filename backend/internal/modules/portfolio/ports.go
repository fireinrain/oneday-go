package portfolio

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	AddPortfolioTrade(ctx context.Context, pid int64, tr store.PortfolioTrade) error
	AdjustEventsMany(ctx context.Context, codes []string) (map[string][]klineadjust.Event, error)
	ApplyPortfolioCorporateAction(ctx context.Context, act store.PortfolioCorporateAction) (bool, error)
	CountPortfolios(ctx context.Context) (int, error)
	CreatePortfolio(ctx context.Context, name string, capital float64) (int64, error)
	DeletePortfolio(ctx context.Context, id int64) (int, error)
	ExecutePortfolioTrade(ctx context.Context, req store.PortfolioTradeRequest) error
	GetPortfolio(ctx context.Context, id int64) (map[string]any, error)
	KlineOn(ctx context.Context, code string, date string) (map[string]any, error)
	LatestKline(ctx context.Context, code string) (map[string]any, error)
	LatestKlineMany(ctx context.Context, codes []string) (map[string]map[string]any, error)
	ListPortfolios(ctx context.Context, limit int, offset int) ([]map[string]any, error)
	PortfolioNAV(ctx context.Context, pid int64) ([]map[string]any, error)
	PortfolioCorporateActions(ctx context.Context, pid int64) ([]map[string]any, error)
	PortfolioDividendIncome(ctx context.Context, pid int64) (float64, error)
	PortfolioPositions(ctx context.Context, pid int64) ([]map[string]any, error)
	PortfolioTrades(ctx context.Context, pid int64) ([]map[string]any, error)
	RemovePortfolioPosition(ctx context.Context, pid int64, code string) error
	SavePortfolioNAV(ctx context.Context, pid int64, date string, nav float64, cash float64, positionValue float64) error
	SearchStockList(ctx context.Context, q string, limit int) ([]map[string]any, error)
	SetPortfolioPositionPrice(ctx context.Context, pid int64, code string, price *float64, date *string) error
	SetPortfolioPositionPrices(ctx context.Context, items []store.PortfolioPositionPrice) error
	StockName(ctx context.Context, code string) (string, error)
	UpdatePortfolio(ctx context.Context, id int64, fields map[string]any) error
	UpsertPortfolioPosition(ctx context.Context, pid int64, code string, name string, kind string, shares int, avgCost float64, openedAt string) error
}
