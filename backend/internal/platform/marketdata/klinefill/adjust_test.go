package klinefill

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

type fakeAdjustSource struct {
	all       []marketdata.AdjustEvent
	byCode    map[string][]marketdata.AdjustEvent
	allCalls  int
	codeCalls int
}

func (f *fakeAdjustSource) AllAdjustEvents(context.Context) ([]marketdata.AdjustEvent, error) {
	f.allCalls++
	return f.all, nil
}

func (f *fakeAdjustSource) AdjustEvents(_ context.Context, code string) ([]marketdata.AdjustEvent, error) {
	f.codeCalls++
	return f.byCode[code], nil
}

func newAdjustStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return store.New(db)
}

func TestFactorSyncerSyncAllAndEnsure(t *testing.T) {
	st := newAdjustStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 28, 17, 30, 0, 0, timeutil.CN)
	src := &fakeAdjustSource{
		all: []marketdata.AdjustEvent{
			{Code: "000001", Date: "20260612", Fenhong: 3.6},
			{Code: "000002", Date: "20261110", Songzhuangu: 4.2},
			// 同 code+date 重复记录合并，不能触发主键冲突。
			{Code: "000002", Date: "20261110", Songzhuangu: 1},
		},
		byCode: map[string][]marketdata.AdjustEvent{
			"600000": {{Code: "600000", Date: "20260101", Fenhong: 5}},
		},
	}
	syncer := NewFactorSyncer(st, src)
	syncer.now = func() time.Time { return now }

	n, err := syncer.SyncAll(ctx)
	if err != nil || n != 2 {
		t.Fatalf("SyncAll = %d, %v", n, err)
	}
	got, _ := st.AdjustEvents(ctx, "000002")
	if len(got) != 1 || got[0].Songzhuangu != 5.2 {
		t.Fatalf("merged = %+v", got)
	}

	// 全量同步后单只检查命中同一状态，不再请求 GBBQ。
	if err := syncer.EnsureCode(ctx, "600000"); err != nil {
		t.Fatal(err)
	}
	if src.codeCalls != 0 {
		t.Fatalf("fresh global sync should skip per-code fetch, calls = %d", src.codeCalls)
	}

	// 超过 TTL 后按需补齐。
	now = now.Add(25 * time.Hour)
	if err := syncer.EnsureCode(ctx, "600000"); err != nil {
		t.Fatal(err)
	}
	if src.codeCalls != 1 {
		t.Fatalf("stale code should fetch, calls = %d", src.codeCalls)
	}
	got, _ = st.AdjustEvents(ctx, "600000")
	if len(got) != 1 || got[0].Fenhong != 5 {
		t.Fatalf("per-code events = %+v", got)
	}
}

func TestFactorSyncerRejectsEmptyGlobalSet(t *testing.T) {
	st := newAdjustStore(t)
	syncer := NewFactorSyncer(st, &fakeAdjustSource{})
	if _, err := syncer.SyncAll(context.Background()); err == nil {
		t.Fatal("empty global event set should error, not wipe table")
	}
}

type fakeFactorEnsurer struct{ calls int }

func (f *fakeFactorEnsurer) EnsureCode(context.Context, string) error {
	f.calls++
	return nil
}

func TestEnsureTriggersFactorSyncOnCoveredAndFetched(t *testing.T) {
	st := newAdjustStore(t)
	ctx := context.Background()
	src := &fakeRange{bars: []marketdata.DailyBar{{
		Code: "600000", Time: time.Date(2026, 1, 6, 0, 0, 0, 0, timeutil.CN),
		Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 100, Amount: 1000,
	}}}
	factors := &fakeFactorEnsurer{}
	ens := New(st, src).WithFactors(factors)
	if err := ens.Ensure(ctx, "600000", "20260101", "20260106"); err != nil {
		t.Fatal(err)
	}
	if factors.calls != 1 {
		t.Fatalf("after fetch calls = %d", factors.calls)
	}
	// 已覆盖 end 的早返回路径也要确保因子已同步。
	if err := ens.Ensure(ctx, "600000", "20260101", "20260106"); err != nil {
		t.Fatal(err)
	}
	if factors.calls != 2 {
		t.Fatalf("after covered calls = %d", factors.calls)
	}
}
