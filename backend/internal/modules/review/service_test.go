package review

import (
	"context"
	"database/sql"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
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
	return NewService(testStoreRepo{st: store.New(db)}, nil)
}

// testStoreRepo 是测试用的 Repository 实现（仅用 review 需要的三个方法）。
type testStoreRepo struct{ st *store.Store }

func (r testStoreRepo) PoolDates(ctx context.Context) ([]string, error) {
	return r.st.PoolDates(ctx)
}

func (r testStoreRepo) PoolRows(ctx context.Context, kind PoolKind, start, end string) ([]PoolStock, error) {
	var k store.PoolKind
	switch kind {
	case PoolLimitUp:
		k = store.PoolLimitUp
	case PoolBreak:
		k = store.PoolBreak
	case PoolLimitDown:
		k = store.PoolLimitDown
	}
	rows, err := r.st.GetPool(ctx, k, start, end)
	if err != nil {
		return nil, err
	}
	out := make([]PoolStock, 0, len(rows))
	for _, row := range rows {
		out = append(out, PoolStock(row))
	}
	return out, nil
}

func (r testStoreRepo) MarketAmounts(ctx context.Context, start, end string) (map[string]MarketAmount, error) {
	m, err := r.st.MarketAmountRange(ctx, start, end)
	if err != nil {
		return nil, err
	}
	out := make(map[string]MarketAmount, len(m))
	for d, a := range m {
		out[d] = MarketAmount{TotalAmount: a.TotalAmount}
	}
	return out, nil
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
	if levels[0].Stocks[0].Code != "000002" {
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

// fakeRepo 证明 Service 单测无需 SQLite：只用实现 Repository 的内存数据。
type fakeRepo struct {
	dates   []string
	rows    map[PoolKind][]map[string]any
	amounts map[string]MarketAmount
}

func (f *fakeRepo) PoolDates(context.Context) ([]string, error) { return f.dates, nil }
func (f *fakeRepo) PoolRows(_ context.Context, kind PoolKind, start, end string) ([]PoolStock, error) {
	out := make([]PoolStock, 0)
	for _, r := range f.rows[kind] {
		d, _ := r["date"].(string)
		if d >= start && d <= end {
			out = append(out, PoolStock(r))
		}
	}
	return out, nil
}
func (f *fakeRepo) MarketAmounts(context.Context, string, string) (map[string]MarketAmount, error) {
	return f.amounts, nil
}

func TestDailyOverviewWithFakeRepository(t *testing.T) {
	amt := 120.5
	repo := &fakeRepo{
		dates: []string{"20260105", "20260106"},
		rows: map[PoolKind][]map[string]any{
			PoolLimitUp: {
				{"date": "20260105", "code": "000002", "name": "万科A", "consecutive": 2, "industry": "房地产"},
				{"date": "20260106", "code": "000002", "name": "万科A", "consecutive": 3, "industry": "房地产"},
				{"date": "20260106", "code": "900002", "name": "*ST测试", "consecutive": 5, "industry": "其他"},
			},
			PoolBreak: {
				{"date": "20260106", "code": "000004", "name": "炸板股"},
			},
			PoolLimitDown: {
				{"date": "20260106", "code": "000005", "name": "跌停股"},
				{"date": "20260106", "code": "900004", "name": "ST跌停"},
			},
		},
		amounts: map[string]MarketAmount{"20260106": {TotalAmount: &amt}},
	}
	svc := NewService(repo, nil)
	ov, err := svc.DailyOverview(context.Background(), "20260106")
	if err != nil {
		t.Fatal(err)
	}
	if ov.ZTCount != 1 || ov.ZBCount != 1 || ov.DTCount != 1 || ov.MaxHeight != 3 {
		t.Fatalf("ov = %+v", ov)
	}
	if ov.SealRate != 50.0 || ov.PromotionRate == nil || *ov.PromotionRate != 100.0 {
		t.Fatalf("rates = %v / %v", ov.SealRate, ov.PromotionRate)
	}
	if ov.Amount == nil || *ov.Amount != amt {
		t.Fatalf("amount = %v", ov.Amount)
	}
}
