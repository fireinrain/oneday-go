package store

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
)

func TestAdjustFactorReplaceAndQuery(t *testing.T) {
	s, _ := newTestStore(t)
	ctx := context.Background()
	events := []klineadjust.Event{
		{Code: "603596", Date: "20250617", Fenhong: 3.5},
		{Code: "603596", Date: "20261110", Songzhuangu: 4.2},
	}
	n, err := s.ReplaceAdjustEvents(ctx, "603596", events, "tdx_gbbq", "2026-12-28T00:00:00+08:00")
	if err != nil || n != 2 {
		t.Fatalf("ReplaceAdjustEvents = %d, %v", n, err)
	}
	got, err := s.AdjustEvents(ctx, "603596")
	if err != nil || len(got) != 2 {
		t.Fatalf("AdjustEvents = %+v, %v", got, err)
	}
	if got[0].Date != "20250617" || got[1].Date != "20261110" || got[1].Songzhuangu != 4.2 {
		t.Fatalf("events = %+v", got)
	}

	// 单只替换是幂等的，不会残留旧事件。
	if _, err := s.ReplaceAdjustEvents(ctx, "603596", events[1:], "tdx_gbbq", "2026-12-28T00:10:00+08:00"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.AdjustEvents(ctx, "603596")
	if len(got) != 1 || got[0].Date != "20261110" {
		t.Fatalf("after replace = %+v", got)
	}

	// 同步时间可取单只状态。
	at, ok, err := s.AdjustFactorSyncedAt(ctx, "603596")
	if err != nil || !ok || at.Format(time.RFC3339) != "2026-12-28T00:10:00+08:00" {
		t.Fatalf("synced at = %v, %v, %v", at, ok, err)
	}
}

func TestAdjustFactorReplaceAllAndMany(t *testing.T) {
	s, _ := newTestStore(t)
	ctx := context.Background()
	events := []klineadjust.Event{
		{Code: "000001", Date: "20260612", Fenhong: 3.6},
		{Code: "000002", Date: "20261110", Songzhuangu: 4.2},
	}
	if _, err := s.ReplaceAllAdjustEvents(ctx, events, "tdx_gbbq", "2026-12-28T17:20:00+08:00"); err != nil {
		t.Fatal(err)
	}
	got, err := s.AdjustEventsMany(ctx, []string{"000001", "000002", "000003"})
	if err != nil || len(got["000001"]) != 1 || len(got["000002"]) != 1 || len(got["000003"]) != 0 {
		t.Fatalf("AdjustEventsMany = %+v, %v", got, err)
	}
	// 全量同步状态也能让单只检查命中。
	at, ok, err := s.AdjustFactorSyncedAt(ctx, "000003")
	if err != nil || !ok || at.Format(time.RFC3339) != "2026-12-28T17:20:00+08:00" {
		t.Fatalf("global synced at = %v, %v, %v", at, ok, err)
	}

	// 再次全量替换：旧事件被清理。
	if _, err := s.ReplaceAllAdjustEvents(ctx, events[:1], "tdx_gbbq", "2026-12-29T17:20:00+08:00"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.AdjustEventsMany(ctx, []string{"000001", "000002"})
	if len(got["000001"]) != 1 || len(got["000002"]) != 0 {
		t.Fatalf("after replace all = %+v", got)
	}
}
