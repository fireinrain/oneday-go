package fundflow

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	FFAmountTop(ctx context.Context, date string) ([]map[string]any, error)
	FFRankByDate(ctx context.Context, b store.RankBoard, date string) ([]map[string]any, error)
	FFRankDays(ctx context.Context, b store.RankBoard) ([]string, error)
	FFRankSeries(ctx context.Context, b store.RankBoard, code string, days int) ([]map[string]any, error)
	IndustryMap(ctx context.Context) (map[string]string, error)
	IsTradingDay(ctx context.Context, date string) (*bool, error)
	MarketSnapshot(ctx context.Context, date string) ([]map[string]any, error)
	PrevFFAmountTopDate(ctx context.Context, before string) (string, error)
	PrevTradingDay(ctx context.Context, date string) (string, error)
	SaveFFAmountTop(ctx context.Context, date string, rows []map[string]any) (int, error)
	SaveFFCybWeight(ctx context.Context, weightDate string, rows []map[string]any) (int, error)
	SaveFlowRows(ctx context.Context, src store.FlowSource, rows []map[string]any) (int, error)
	SaveSectorFlow(ctx context.Context, rows []map[string]any) (int, error)
	SectorCodes(ctx context.Context, biz string, date string, src store.FlowSource) (map[string]string, error)
	SectorFlow(ctx context.Context, date string, biz string, src store.FlowSource) ([]map[string]any, error)
	SectorFlowDates(ctx context.Context, src store.FlowSource) ([]string, error)
	SectorFlowExists(ctx context.Context, date string, src store.FlowSource) (bool, error)
	SectorFlowWindow(ctx context.Context, biz string, start string, end string, src store.FlowSource) ([]map[string]any, error)
	SectorHistory(ctx context.Context, biz string, code string, days int, src store.FlowSource) ([]map[string]any, error)
	SetFetchMeta(ctx context.Context, date string, kind string) error
	SnapshotDates(ctx context.Context) ([]string, error)
}
