package marketamount

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	MarketAmountRange(ctx context.Context, start string, end string) (map[string]store.MarketAmount, error)
	PoolDates(ctx context.Context) ([]string, error)
	SaveMarketAmount(ctx context.Context, date string, sh *float64, sz *float64) error
}
