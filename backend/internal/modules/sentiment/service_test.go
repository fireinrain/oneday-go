package sentiment

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
)

func TestParseSentIdx(t *testing.T) {
	html := `<html><body>
<script id="mo-data" type="application/json">
{"sent_idx":[{"date":"2026-01-05","j":"12.34"},{"date":"2026-01-06","j":5.67},{"j":1},{"date":"x","j":"bad"}]}
</script></body></html>`
	pts, err := ParseSentIdx(html)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 2 {
		t.Fatalf("points = %d, want 2（缺失/非法行应跳过）", len(pts))
	}
	if pts[0].Date != "2026-01-05" || pts[0].J != 12.3 {
		t.Fatalf("point[0] = %+v", pts[0])
	}
	if pts[1].J != 5.7 {
		t.Fatalf("point[1] = %+v", pts[1])
	}
}

func TestParseSentIdxErrors(t *testing.T) {
	if _, err := ParseSentIdx(`<html></html>`); err == nil {
		t.Fatal("缺少 mo-data 应报错")
	}
	if _, err := ParseSentIdx(`<script id="mo-data" type="application/json">{"sent_idx":[]}</script>`); err == nil {
		t.Fatal("空 sent_idx 应报错")
	}
}

func newTestCache(t *testing.T) *cache.Cache {
	t.Helper()
	mr := miniredis.RunT(t)
	cfg := cache.DefaultConfig()
	cfg.Addr = mr.Addr()
	c := cache.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestIndexCachesResult(t *testing.T) {
	c := newTestCache(t)
	calls := 0
	svc := NewService(func(context.Context) ([]Point, error) {
		calls++
		return []Point{{Date: "2026-01-05", J: 1}, {Date: "2026-01-06", J: 2}}, nil
	}, c)
	ctx := context.Background()

	first, err := svc.Index(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first.Cached || first.AsOf != "2026-01-06" || first.Source != SourceURL {
		t.Fatalf("first = %+v", first)
	}
	second, err := svc.Index(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Cached || calls != 1 {
		t.Fatalf("second = %+v, calls = %d", second, calls)
	}
}

func TestIndexStaleOnFetchError(t *testing.T) {
	c := newTestCache(t)
	key := cache.Key("api", "sentiment/index", map[string]any{})
	svc := NewService(func(ctx context.Context) ([]Point, error) {
		// 首次读缓存未命中后，模拟另一实例在此期间写入缓存；随后上游失败。
		c.SetJSON(ctx, key, Payload{Points: []Point{{Date: "2026-01-05", J: 1}}, AsOf: "2026-01-05"}, time.Minute)
		return nil, errors.New("upstream down")
	}, c)

	got, err := svc.Index(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.Stale || got.Error == "" || len(got.Points) != 1 {
		t.Fatalf("stale payload = %+v", got)
	}
}

func TestIndexErrorWithoutCache(t *testing.T) {
	svc := NewService(func(context.Context) ([]Point, error) {
		return nil, errors.New("upstream down")
	}, nil)
	_, err := svc.Index(context.Background())
	ae, ok := apperr.As(err)
	if !ok || ae.Status != 502 {
		t.Fatalf("err = %v, want 502", err)
	}
}
