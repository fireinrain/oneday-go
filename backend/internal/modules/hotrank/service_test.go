package hotrank

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func newTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO hot_rank_snapshot(snap_ts, source, code, rank, name, rate, price, pct, rank_chg) VALUES
			('202601051000','ths','A',1,NULL,'100',10,1.0,0),
			('202601051000','ths','B',2,NULL,'90',20,2.0,0),
			('202601051000','dfcf','C',1,NULL,'80',30,3.0,0),
			('202601051025','ths','B',1,NULL,'95',21,2.5,1),
			('202601051025','ths','A',2,NULL,'85',11,1.5,-1),
			('202601051025','dfcf','C',2,NULL,'70',31,3.5,-1)`,
		`INSERT INTO stock_list(code, name) VALUES ('A','甲'), ('B','乙'), ('C','丙')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	svc := NewService(store.New(db), nil)
	svc.now = func() time.Time { return time.Date(2026, 1, 6, 10, 0, 0, 0, timeutil.CN) }
	return svc, db
}

func TestSnapshots(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.Snapshots(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	times := data["times"].([]string)
	if len(times) != 2 || times[0] != "202601051025" || times[1] != "202601051000" {
		t.Fatalf("times = %v", times)
	}
}

func TestHistory(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.History(context.Background(), "202601051025")
	if err != nil {
		t.Fatal(err)
	}
	if data["ts"] != "202601051025" || data["prev_ts"] != "202601051000" || data["time"] != "2026-01-05 10:25" {
		t.Fatalf("meta = %v", data)
	}
	sources := data["sources"].([]map[string]any)
	if len(sources) != 3 {
		t.Fatalf("sources = %d", len(sources))
	}
	ths := sources[0]["rows"].([]map[string]any)
	if len(ths) != 2 || ths[0]["code"] != "B" {
		t.Fatalf("ths rows = %v", ths)
	}
	if ths[0]["name"] != "乙" || ths[0]["prev_rank"] != 2 || ths[0]["rank_delta"] != -1 {
		t.Fatalf("ths[0] = %v", ths[0])
	}
	if ths[1]["rank_delta"] != 1 {
		t.Fatalf("ths[1] = %v", ths[1])
	}
}

func TestHistoryErrors(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()

	if _, err := svc.History(ctx, "bogus"); err == nil {
		t.Fatal("未知快照应 404")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 404 {
		t.Fatalf("err = %v", err)
	}

	if _, err := db.Exec(`DELETE FROM hot_rank_snapshot`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.History(ctx, ""); err == nil {
		t.Fatal("空表应 404")
	}
	if _, err := svc.Evolution(ctx, SourceTHS, 24); err == nil {
		t.Fatal("空表应 404")
	}
}

func TestTrend(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.Trend(context.Background(), "A", "ths", 7)
	if err != nil {
		t.Fatal(err)
	}
	points := data["points"].([]map[string]any)
	if len(points) != 2 || points[0]["ts"] != "202601051000" {
		t.Fatalf("points = %v", points)
	}
	if points[0]["time"] != "01-05 10:00" {
		t.Fatalf("time = %v", points[0]["time"])
	}

	// source 为空时与原实现一样查不到数据。
	empty, err := svc.Trend(context.Background(), "A", "", 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty["points"].([]map[string]any)) != 0 {
		t.Fatalf("空 source 应无数据: %v", empty)
	}
}

func TestTrendValidation(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.Trend(context.Background(), "", "ths", 7); err == nil {
		t.Fatal("缺 code 应 400")
	}
	if _, err := svc.Trend(context.Background(), "A", "bad", 7); err == nil {
		t.Fatal("非法 source 应 400")
	}
}

func TestEvolution(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.Evolution(context.Background(), SourceTHS, 24)
	if err != nil {
		t.Fatal(err)
	}
	if data["label"] != "同花顺" {
		t.Fatalf("label = %v", data["label"])
	}
	times := data["times"].([]string)
	if len(times) != 2 || times[0] != "202601051025" {
		t.Fatalf("times = %v", times)
	}
	stocks := data["stocks"].([]map[string]any)
	if len(stocks) != 2 || stocks[0]["code"] != "B" || stocks[0]["name"] != "乙" {
		t.Fatalf("stocks = %v", stocks)
	}
	series := stocks[0]["series"].([]map[string]any)
	if len(series) != 2 || series[0]["rank"] != int64(1) || series[1]["rank"] != int64(2) {
		t.Fatalf("series = %v", series)
	}
	if stocks[1]["code"] != "A" {
		t.Fatalf("stocks[1] = %v", stocks[1])
	}
}

func TestEvolutionValidation(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.Evolution(context.Background(), "bad", 24); err == nil {
		t.Fatal("非法 source 应 400")
	}
}

func TestSnapshotTS(t *testing.T) {
	now := time.Date(2026, 1, 5, 10, 37, 42, 0, timeutil.CN)
	if got := SnapshotTS(now); got != "202601051025" {
		t.Fatalf("SnapshotTS = %s, want 202601051025", got)
	}
}
