package review

import (
	"context"
	"database/sql"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	seed(t, db)
	return NewService(store.New(db), nil)
}

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	stmts := []string{
		`INSERT INTO limit_up_pool(date, code, name, consecutive, industry, amount, first_seal, break_count, turnover) VALUES
			('20260105','000001','平安银行',1,'银行',100,'09:31',0,5),
			('20260105','000002','万科A',2,'房地产',200,'09:40',1,8),
			('20260105','900001','*ST测试',3,'其他',50,'09:45',0,1),
			('20260106','000002','万科A',3,'房地产',300,'09:35',0,9),
			('20260106','000003','国农科技',1,'银行',80,'10:00',2,12),
			('20260106','900002','ST测试',5,'其他',10,'09:30',0,1)`,
		`INSERT INTO break_pool(date, code, name) VALUES
			('20260106','000004','炸板股'),
			('20260106','900003','ST炸板')`,
		`INSERT INTO limit_down_pool(date, code, name) VALUES
			('20260106','000005','跌停股'),
			('20260106','900004','ST跌停')`,
		`INSERT INTO market_amount(date, sh_amount, sz_amount, total_amount) VALUES
			('20260105', 50.5, 50.0, 100.5),
			('20260106', 60.5, 60.0, 120.5)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
}

func TestDailyOverview(t *testing.T) {
	svc := newTestService(t)
	ov, err := svc.DailyOverview(context.Background(), "20260106")
	if err != nil {
		t.Fatal(err)
	}
	if ov.ZTCount != 2 || ov.ZBCount != 1 || ov.DTCount != 1 {
		t.Fatalf("counts = zt:%d zb:%d dt:%d", ov.ZTCount, ov.ZBCount, ov.DTCount)
	}
	if ov.MaxHeight != 3 {
		t.Fatalf("max_height = %d", ov.MaxHeight)
	}
	if ov.SealRate != 66.7 || ov.BreakRate != 33.3 {
		t.Fatalf("rates = %v / %v", ov.SealRate, ov.BreakRate)
	}
	if ov.PromotionRate == nil || *ov.PromotionRate != 100 {
		t.Fatalf("promotion = %v", ov.PromotionRate)
	}
	if ov.Amount == nil || *ov.Amount != 120.5 || ov.AmountChg == nil || *ov.AmountChg != 20 {
		t.Fatalf("amount = %v chg = %v", ov.Amount, ov.AmountChg)
	}
	if len(ov.Tiers) != 2 || ov.Tiers[0].Height != "3板" || ov.Tiers[0].Count != 1 ||
		ov.Tiers[1].Height != "1板" {
		t.Fatalf("tiers = %+v", ov.Tiers)
	}
	if len(ov.Industries) != 2 || ov.Industries[0].Name != "房地产" || ov.Industries[1].Name != "银行" {
		t.Fatalf("industries = %+v", ov.Industries)
	}
	for _, x := range ov.LimitUp {
		if x["name"] == "ST测试" {
			t.Fatal("ST 不应出现在涨停明细")
		}
	}
}

func TestLadder(t *testing.T) {
	svc := newTestService(t)
	got, err := svc.Ladder(context.Background(), "20260106")
	if err != nil {
		t.Fatal(err)
	}
	levels := got["levels"].([]LadderLevel)
	if len(levels) != 2 || levels[0].Height != 3 || levels[1].Height != 1 {
		t.Fatalf("levels = %+v", levels)
	}
	if levels[0].Stocks[0]["code"] != "000002" {
		t.Fatalf("stock = %+v", levels[0].Stocks[0])
	}
}

func TestSectorBoard(t *testing.T) {
	svc := newTestService(t)
	got, err := svc.SectorBoard(context.Background(), "", "20260105", "20260106")
	if err != nil {
		t.Fatal(err)
	}
	ranking := got["ranking"].([]SectorRank)
	if len(ranking) != 2 {
		t.Fatalf("ranking = %+v", ranking)
	}
	// 两个行业各 2 家，平局保持首次出现顺序（银行在前）。
	if ranking[0].Name != "银行" || ranking[0].Total != 2 || ranking[0].Days != 2 {
		t.Fatalf("ranking[0] = %+v", ranking[0])
	}
	if ranking[1].Name != "房地产" || ranking[1].Total != 2 {
		t.Fatalf("ranking[1] = %+v", ranking[1])
	}
	trend := got["top_trend"].(map[string][]TrendPoint)
	if len(trend["银行"]) != 2 {
		t.Fatalf("trend = %+v", trend)
	}
}

func TestSectorBoardSingleDay(t *testing.T) {
	svc := newTestService(t)
	got, err := svc.SectorBoard(context.Background(), "20260105", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got["start"] != "20260105" || got["end"] != "20260105" {
		t.Fatalf("range = %v~%v", got["start"], got["end"])
	}
}

func TestEmotionSeries(t *testing.T) {
	svc := newTestService(t)
	series, err := svc.EmotionSeries(context.Background(), "20260105", "20260106")
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 2 {
		t.Fatalf("series = %d", len(series))
	}
	if series[0].Amount == nil || *series[0].Amount != 100.5 || series[0].AmountChg != nil {
		t.Fatalf("first = %+v", series[0])
	}
	if series[1].AmountChg == nil || *series[1].AmountChg != 20 {
		t.Fatalf("second = %+v", series[1])
	}
}

func TestRecentWindow(t *testing.T) {
	svc := newTestService(t)
	latest, early, err := svc.RecentWindow(context.Background(), 45)
	if err != nil {
		t.Fatal(err)
	}
	if latest != "20260106" || early != "20260105" {
		t.Fatalf("window = %s ~ %s", early, latest)
	}
}
