package cbvolume

import "context"

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	CBVolumeDates(ctx context.Context, limit int) ([]string, error)
	CBVolumeExists(ctx context.Context) (bool, error)
	CBVolumeRows(ctx context.Context, start string, end string) ([]map[string]any, error)
	GetFetchMeta(ctx context.Context, date string, kind string) (string, bool, error)
	PruneCBVolume(ctx context.Context, cutoff string) (int, error)
	RecentTradingDays(ctx context.Context, end string, n int) ([]string, error)
	SaveCBVolumePool(ctx context.Context, rows []map[string]any) (int, error)
	SetFetchMeta(ctx context.Context, date string, kind string) error
}
