package diary

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	ClearDiaries(ctx context.Context) (int, error)
	CountDiaries(ctx context.Context, f store.DiaryFilter) (int, error)
	DeleteDiary(ctx context.Context, date string) (bool, error)
	ExportAllDiaries(ctx context.Context) ([]map[string]any, error)
	GetDiary(ctx context.Context, date string) (map[string]any, error)
	ImportDiaries(ctx context.Context, rows []map[string]any) (int, error)
	ListDiaries(ctx context.Context, f store.DiaryFilter, limit int, offset int) ([]map[string]any, error)
	ProfitSeries(ctx context.Context) ([]map[string]any, error)
	SaveDiary(ctx context.Context, row map[string]any) (int64, error)
}
