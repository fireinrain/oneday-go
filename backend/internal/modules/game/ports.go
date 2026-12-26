package game

import "context"

// Store 是本模块实际使用的数据访问能力（由消费方定义，*store.Store 天然满足）。
type Store interface {
	AddGameStep(ctx context.Context, sid int64, day int, fields map[string]any) error
	AddGameTrade(ctx context.Context, sid int64, fields map[string]any) error
	CountGameSessions(ctx context.Context) (int, error)
	CreateGameSession(ctx context.Context, capital float64, days int) (int64, error)
	DeleteGameSession(ctx context.Context, sid int64) (int, error)
	GameBars(ctx context.Context, sid int64) ([]map[string]any, error)
	GameSteps(ctx context.Context, sid int64) ([]map[string]any, error)
	GameTrades(ctx context.Context, sid int64) ([]map[string]any, error)
	GetGameSession(ctx context.Context, id int64) (map[string]any, error)
	KlineRange(ctx context.Context, code string, start string, end string) ([]map[string]any, error)
	KlineRecent(ctx context.Context, code string, limit int) ([]map[string]any, error)
	ListGameSessions(ctx context.Context, limit int, offset int) ([]map[string]any, error)
	SaveGameBars(ctx context.Context, sid int64, bars []map[string]any) error
	StockName(ctx context.Context, code string) (string, error)
	StockNames(ctx context.Context) (map[string]string, error)
	UpdateGameSession(ctx context.Context, id int64, fields map[string]any) error
}
