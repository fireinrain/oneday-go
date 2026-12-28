package auction

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
)

func TestSortKeysSubsetOfSnapshotFields(t *testing.T) {
	for k := range sortKeys {
		if !snapshotItemFieldSet[k] {
			t.Errorf("sort key %q 不在 snapshotItemFields 白名单中，排序会静默失效", k)
		}
	}
}

func TestSnapshotCachesSlimItems(t *testing.T) {
	svc, _ := newTestService(t)
	mr := miniredis.RunT(t)
	cfg := cache.DefaultConfig()
	cfg.Addr = mr.Addr()
	svc.WithCache(cache.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil))))
	ctx := context.Background()

	data, err := svc.Snapshot(ctx, "20260106", "gap_pct", 300, "desc")
	if err != nil {
		t.Fatal(err)
	}
	verify := func(name string, raw string) map[string]any {
		t.Helper()
		var payload map[string]any
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("%s 缓存 JSON 无效: %v", name, err)
		}
		if payload["cache_version"] != nil {
			t.Fatalf("%s 不应有意外版本字段", name)
		}
		items, ok := payload["items"].([]any)
		if !ok || len(items) == 0 {
			t.Fatalf("%s 缓存 items 为空", name)
		}
		item, ok := items[0].(map[string]any)
		if !ok {
			t.Fatalf("%s 缓存 item 类型异常", name)
		}
		for _, removed := range []string{"amount_ffmv_pct", "free_float_mv", "float_mv", "pre_close", "open", "captured_at"} {
			if _, exists := item[removed]; exists {
				t.Fatalf("%s 缓存仍保存未精简字段 %q", name, removed)
			}
		}
		for _, kept := range []string{"code", "gap_pct", "aqs_score", "aqs_pct", "industry", "vol_vs5_shrunk"} {
			if _, exists := item[kept]; !exists {
				t.Fatalf("%s 缓存缺少精简字段 %q", name, kept)
			}
		}
		for k := range item {
			if !snapshotItemFieldSet[k] {
				t.Fatalf("%s 缓存包含白名单外字段 %q", name, k)
			}
		}
		return item
	}

	dayRaw, err := mr.Get(auctionDayKey("20260106"))
	if err != nil {
		t.Fatalf("day cache 未写入: %v", err)
	}
	verify("auction:day", dayRaw)

	respKey := auctionSnapshotKey("20260106", "gap_pct", true, 300)
	respRaw, err := mr.Get(respKey)
	if err != nil {
		t.Fatalf("response cache 未写入: %v", err)
	}
	verify("auction:snap", respRaw)

	// 返回给前端的条目同样只能是白名单字段。
	items := data["items"].([]map[string]any)
	for _, it := range items {
		for k := range it {
			if !snapshotItemFieldSet[k] {
				t.Fatalf("响应包含白名单外字段 %q", k)
			}
		}
	}
}

func TestCaptureInvalidatesSnapshotResponseCache(t *testing.T) {
	svc, _ := newTestService(t)
	mr := miniredis.RunT(t)
	cfg := cache.DefaultConfig()
	cfg.Addr = mr.Addr()
	svc.WithCache(cache.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil))))
	ctx := context.Background()

	if _, err := svc.Snapshot(ctx, "20260105", "gap_pct", 300, "desc"); err != nil {
		t.Fatal(err)
	}
	respKey := auctionSnapshotKey("20260105", "gap_pct", true, 300)
	if !mr.Exists(respKey) {
		t.Fatal("测试前置：响应缓存应已写入")
	}

	svc.now = func() time.Time { return time.Date(2026, 1, 5, 9, 27, 0, 0, time.FixedZone("CST", 8*3600)) }
	svc.WithSpotSource(func(context.Context) ([]map[string]any, []string, int, error) {
		return []map[string]any{capRow("600000", "20260105092600")}, nil, 1, nil
	})
	if _, err := svc.Capture(ctx, "20260105", true); err != nil {
		t.Fatal(err)
	}
	if mr.Exists(respKey) {
		t.Fatal("采集成功后旧排序响应缓存应被失效，避免窗口内读到旧结果")
	}
	if !mr.Exists(auctionDayKey("20260105")) {
		t.Fatal("采集结束应重建并写入精简后的 day 缓存")
	}
}
