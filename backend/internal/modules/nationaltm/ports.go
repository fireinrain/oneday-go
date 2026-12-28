package nationaltm

import (
	"context"
	"database/sql"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	NTConfidenceCounts(ctx context.Context) (map[string]int, error)
	NTCountByHolderPatterns(ctx context.Context, patterns []string) (int, error)
	NTHistoryCostRows(ctx context.Context) ([]map[string]any, error)
	NTHistoryCosts(ctx context.Context, tsCode string) ([]map[string]any, error)
	NTHistoryTraceTargets(ctx context.Context, mode string) ([]map[string]any, error)
	NTHolderPortfolioRows(ctx context.Context, holder string, status []string, confidence []string) ([]map[string]any, error)
	NTHolderRank(ctx context.Context, limit int, sortBy string) ([]map[string]any, error)
	NTLatestPositionCount(ctx context.Context) (int, error)
	NTLatestPositions(ctx context.Context) ([]map[string]any, error)
	NTLatestPrices(ctx context.Context) (map[string]float64, error)
	NTLatestDates(ctx context.Context) (map[string]string, error)
	NTLatestUpdate(ctx context.Context) (string, error)
	NTMarketRows(ctx context.Context, code string) ([]map[string]any, error)
	NTMarketRowsRange(ctx context.Context, tsCode string, start string, end string) ([]map[string]any, error)
	NTOverviewAggregate(ctx context.Context, holder string, groupPatterns []string, status []string, confidence []string) (store.NTOverviewAgg, error)
	NTPositionHistory(ctx context.Context, tsCode string, holder string) ([]map[string]any, error)
	NTPositions(ctx context.Context, f store.NTPositionFilter) ([]map[string]any, int, error)
	NTRepairStatus(ctx context.Context) (total int, withHistory int, needFix int, err error)
	NTShareholderReportDates(ctx context.Context) (latestEnd string, latestAnn string, err error)
	NTShareholderStocks(ctx context.Context, column string, date string, limit int) ([]map[string]any, error)
	NTShareholdersWithName(ctx context.Context) ([]map[string]any, error)
	NTStatuses(ctx context.Context) ([]string, error)
	NTStockDetail(ctx context.Context, tsCode string, klineStart string) (map[string]any, error)
	NTTargetCodesFromShareholders(ctx context.Context) ([]string, error)
	NTVWAP(ctx context.Context, tsCode string, start string, end string) (amount sql.NullFloat64, volume sql.NullFloat64, err error)
	ReplaceNTPositions(ctx context.Context, rows []map[string]any) error
	StockCodes(ctx context.Context) ([]string, error)
	StockNames(ctx context.Context) (map[string]string, error)
	UpdateNTPositionCostsBatch(ctx context.Context, items []store.NTPositionCostUpdate) error
	AdjustEvents(ctx context.Context, code string) ([]klineadjust.Event, error)
	AdjustEventsMany(ctx context.Context, codes []string) (map[string][]klineadjust.Event, error)
	UpsertNTFundamentals(ctx context.Context, rows []map[string]any) (int, error)
	UpsertNTHistoryCost(ctx context.Context, code string, holder string, rec store.NTHistoryCostRecord) error
	UpsertNTMarketData(ctx context.Context, rows []map[string]any) (int, error)
	UpsertNTShareholders(ctx context.Context, rows []map[string]any) (int, error)
	UpsertNTStockBasics(ctx context.Context, rows []map[string]any) error
}
