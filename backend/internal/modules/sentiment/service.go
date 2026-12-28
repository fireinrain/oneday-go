package sentiment

import (
	"context"
	"log/slog"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
)

const cacheTTL = 10 * time.Minute

// Payload 是 /api/sentiment/index 的 data。
type Payload struct {
	Points []Point `json:"points"`
	AsOf   string  `json:"as_of"`
	Source string  `json:"source"`
	Cached bool    `json:"cached"`
	Stale  bool    `json:"stale,omitempty"`
	Error  string  `json:"error,omitempty"`
}

// Service 实现情绪指数读取：缓存优先，失败回退旧缓存。
type Service struct {
	fetch Fetcher
	cache *cache.Cache
}

// NewService 创建服务；cache 可为 nil。
func NewService(fetch Fetcher, c *cache.Cache) *Service {
	return &Service{fetch: fetch, cache: c}
}

// Index 返回情绪指数序列。
func (s *Service) Index(ctx context.Context) (Payload, error) {
	key := cache.Key("api", "sentiment/index", map[string]any{})

	var cached Payload
	if s.cache != nil && s.cache.GetJSON(ctx, key, &cached) && len(cached.Points) > 0 {
		cached.Cached = true
		cached.Stale = false
		cached.Error = ""
		return cached, nil
	}

	points, err := s.fetch(ctx)
	if err != nil {
		if s.cache != nil && s.cache.GetJSON(ctx, key, &cached) && len(cached.Points) > 0 {
			slog.Default().Warn("情绪指数数据源不可用，已回退缓存", "error", err)
			cached.Stale = true
			cached.Error = "数据源暂不可用，已回退缓存"
			return cached, nil
		}
		return Payload{}, apperr.Upstream("市场情绪指数数据暂不可用", err)
	}

	p := Payload{
		Points: points,
		AsOf:   points[len(points)-1].Date,
		Source: SourceURL,
	}
	if s.cache != nil {
		s.cache.SetJSON(ctx, key, p, cacheTTL)
	}
	return p, nil
}
