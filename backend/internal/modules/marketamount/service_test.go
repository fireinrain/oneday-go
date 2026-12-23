package marketamount

import (
	"context"
	"errors"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func f(v float64) *float64 { return &v }

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code) VALUES
		('20260105','000001'), ('20260106','000001')`); err != nil {
		t.Fatal(err)
	}
	return store.New(db)
}

func TestEnsureFillsAndCaches(t *testing.T) {
	st := newTestStore(t)
	txCalls, emCalls := 0, 0
	svc := NewService(st,
		func(context.Context, string) (marketdata.MarketAmount, error) {
			txCalls++
			return marketdata.MarketAmount{SH: f(100)}, nil
		},
		func(context.Context, string, string) (*float64, error) {
			emCalls++
			return f(50), nil
		}, nil)

	status, err := svc.Ensure(context.Background(), "20260105")
	if err != nil || status != "ok" {
		t.Fatalf("Ensure = %q, %v", status, err)
	}
	got, _ := st.MarketAmountRange(context.Background(), "20260105", "20260105")
	if a := got["20260105"]; a.TotalAmount == nil || *a.TotalAmount != 150 {
		t.Fatalf("saved = %+v", a)
	}

	// 第二次应命中缓存，不再抓取。
	status, err = svc.Ensure(context.Background(), "20260105")
	if err != nil || status != "cached" {
		t.Fatalf("Ensure again = %q, %v", status, err)
	}
	if txCalls != 1 || emCalls != 1 {
		t.Fatalf("fetchers called tx=%d em=%d, want 1/1", txCalls, emCalls)
	}
}

func TestEnsureFailedWhenNoData(t *testing.T) {
	st := newTestStore(t)
	svc := NewService(st,
		func(context.Context, string) (marketdata.MarketAmount, error) { return marketdata.MarketAmount{}, nil },
		func(context.Context, string, string) (*float64, error) { return nil, errors.New("down") }, nil)

	status, err := svc.Ensure(context.Background(), "20260106")
	if err != nil || status != "failed" {
		t.Fatalf("Ensure = %q, %v", status, err)
	}
	got, _ := st.MarketAmountRange(context.Background(), "20260106", "20260106")
	if len(got) != 0 {
		t.Fatalf("失败时不应落库: %+v", got)
	}
}

func TestBackfill(t *testing.T) {
	st := newTestStore(t)
	svc := NewService(st,
		func(context.Context, string) (marketdata.MarketAmount, error) {
			return marketdata.MarketAmount{SH: f(10), SZ: f(20)}, nil
		}, nil, nil)

	filled, failed, err := svc.Backfill(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(filled) != 2 || len(failed) != 0 {
		t.Fatalf("filled=%v failed=%v", filled, failed)
	}
	got, _ := st.MarketAmountRange(context.Background(), "20260105", "20260106")
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2", len(got))
	}
}

func TestEnsureFallsBackToIndexAmount(t *testing.T) {
	st := newTestStore(t)
	svc := NewService(st,
		func(context.Context, string) (marketdata.MarketAmount, error) { return marketdata.MarketAmount{}, nil },
		func(context.Context, string, string) (*float64, error) { return nil, errors.New("em down") },
		func(_ context.Context, _, symbol string) (*float64, error) {
			if symbol != "sh000001" && symbol != "sz399106" {
				t.Errorf("unexpected symbol %s", symbol)
			}
			return f(12.5), nil
		})

	status, err := svc.Ensure(context.Background(), "20260105")
	if err != nil || status != "ok" {
		t.Fatalf("Ensure = %q, %v", status, err)
	}
	got, _ := st.MarketAmountRange(context.Background(), "20260105", "20260105")
	if a := got["20260105"]; a.TotalAmount == nil || *a.TotalAmount != 25 {
		t.Fatalf("saved = %+v", a)
	}
}

func TestEnsureFallsBackToOfficial(t *testing.T) {
	st := newTestStore(t)
	svc := NewService(st,
		func(context.Context, string) (marketdata.MarketAmount, error) {
			return marketdata.MarketAmount{}, nil
		},
		func(context.Context, string, string) (*float64, error) {
			return nil, errors.New("em down")
		},
		nil,
	).WithOfficialFetcher(func(_ context.Context, _, market string) (*float64, error) {
		if market == "sh" {
			return f(7.5), nil
		}
		return f(2.5), nil
	})

	status, err := svc.Ensure(context.Background(), "20260105")
	if err != nil || status != "ok" {
		t.Fatalf("Ensure = %q, %v", status, err)
	}
	got, _ := st.MarketAmountRange(context.Background(), "20260105", "20260105")
	if a := got["20260105"]; a.TotalAmount == nil || *a.TotalAmount != 10 {
		t.Fatalf("saved = %+v", a)
	}
}
