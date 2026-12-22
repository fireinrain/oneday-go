package fundflow

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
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
	seed(t, db)
	return NewService(store.New(db)), db
}

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	stmts := []string{
		`INSERT INTO sector_fund_flow(date, biz, code, name, pct, main_net, net_5d) VALUES
			('20260105','industry','A','银行',1.0,10,50),
			('20260105','industry','B','证券',2.0,20,NULL),
			('20260106','industry','A','银行',1.5,5,55),
			('20260106','industry','C','保险',-1.0,30,70)`,
		`INSERT INTO sector_fund_flow_cls(date, biz, code, name, pct, main_net) VALUES
			('20260107','industry','cls001','财联社板块',0.5,8)`,
		`INSERT INTO ff_amount_top(date, code, name, rank, price, pct, amount, total_mv, industry) VALUES
			('20260105','X','甲',1,10,1.0,100,1000,'银行'),
			('20260106','X','甲',2,11,2.0,200,1100,'银行'),
			('20260106','Y','乙',1,20,3.0,300,2000,'证券')`,
		`INSERT INTO ff_cyb_weight(weight_date, code, name, industry, weight, rank) VALUES
			('20260105','W','宁德时代','电池',5.0,1)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
}

func TestSectorDates(t *testing.T) {
	svc, _ := newTestService(t)
	dates, err := svc.SectorDates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"20260105", "20260106", "20260107"}
	if len(dates) != 3 || dates[0] != want[0] || dates[2] != want[2] {
		t.Fatalf("dates = %v, want %v", dates, want)
	}
}

func TestBoardRankWin1(t *testing.T) {
	svc, _ := newTestService(t)
	rows, err := svc.BoardRank(context.Background(), "20260106", "industry", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0]["code"] != "C" || rows[1]["code"] != "A" {
		t.Fatalf("排序错误: %v", rows)
	}
	if rows[0]["name"] != "保险" || dbval.OrZero(dbval.AsFloat(rows[0]["net_sum"])) != 30 {
		t.Fatalf("row[0] = %+v", rows[0])
	}
}

func TestBoardRankRolling(t *testing.T) {
	svc, _ := newTestService(t)
	rows, err := svc.BoardRank(context.Background(), "20260106", "industry", 2)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, r := range rows {
		got[r["code"].(string)] = dbval.OrZero(dbval.AsFloat(r["net_sum"]))
	}
	// A 两天都有数据 → 15；B 只有一天 → 20；C 只有一天 → 30。
	want := map[string]float64{"A": 15, "B": 20, "C": 30}
	for code, v := range want {
		if got[code] != v {
			t.Errorf("%s net_sum = %v, want %v", code, got[code], v)
		}
	}
}

func TestBoardRankCLSFallback(t *testing.T) {
	svc, _ := newTestService(t)
	rows, err := svc.BoardRank(context.Background(), "20260107", "industry", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["src"] != "cls" || rows[0]["days"] != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	if dbval.OrZero(dbval.AsFloat(rows[0]["net_sum"])) != 8 {
		t.Fatalf("net_sum = %v", rows[0]["net_sum"])
	}
}

func TestBoardRankNoData(t *testing.T) {
	svc, _ := newTestService(t)
	rows, err := svc.BoardRank(context.Background(), "20260104", "industry", 1)
	if err != nil || len(rows) != 0 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
}

func TestBoardHistory(t *testing.T) {
	svc, _ := newTestService(t)
	data, err := svc.BoardHistory(context.Background(), "A", "industry", 120)
	if err != nil {
		t.Fatal(err)
	}
	if data["name"] != "银行" {
		t.Fatalf("name = %v", data["name"])
	}
	if rows := data["rows"].([]map[string]any); len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
}

func TestRankDaysAndHistory(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	days, err := svc.RankDays(ctx, "amount")
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 2 || days[0] != "20260105" {
		t.Fatalf("days = %v", days)
	}

	// 按 code：最近记录升序返回。
	data, err := svc.RankHistory(ctx, "amount", "X", "", 60)
	if err != nil {
		t.Fatal(err)
	}
	rows := data["rows"].([]map[string]any)
	if len(rows) != 2 || rows[0]["date"] != "20260105" || rows[1]["date"] != "20260106" {
		t.Fatalf("series = %v", rows)
	}

	// 按 date：整榜按名次升序。
	data, err = svc.RankHistory(ctx, "amount", "", "20260106", 60)
	if err != nil {
		t.Fatal(err)
	}
	rows = data["rows"].([]map[string]any)
	if len(rows) != 2 || rows[0]["code"] != "Y" || rows[1]["code"] != "X" {
		t.Fatalf("by date = %v", rows)
	}

	// 缺 code 与 date 时返回 error 字段而不是 HTTP 错误。
	data, _ = svc.RankHistory(ctx, "amount", "", "", 60)
	if data["error"] != "需要 code 或 date" {
		t.Fatalf("data = %v", data)
	}

	// 非法 board → 400。
	if _, err := svc.RankDays(ctx, "bad"); err == nil {
		t.Fatal("非法 board 应报错")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 400 {
		t.Fatalf("err = %v", err)
	}
}

func TestImportHistory(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	rows := []map[string]any{
		{"date": "2026-01-05", "biz": "industry", "code": "A", "main_net": 20.0},
		{"date": "20260106", "biz": "industry", "code": "B", "name": "证券", "main_net": 30.0},
		{"date": "bad", "biz": "industry", "code": "C"},
		{"date": "20260107", "biz": "industry"},
		{"date": "20260107", "code": "D"},
	}
	got, err := svc.ImportHistory(ctx, rows)
	if err != nil {
		t.Fatal(err)
	}
	if got["imported"] != 2 || got["dropped"] != 3 {
		t.Fatalf("import = %v", got)
	}

	// 更新行：main_net 被覆盖，未提供的列保持原值。
	list, _ := svc.store.SectorFlow(ctx, "20260105", "industry", store.FlowEM)
	var a map[string]any
	for _, r := range list {
		if r["code"] == "A" {
			a = r
		}
	}
	if a == nil || a["main_net"] != 20.0 || a["name"] != "银行" || a["net_5d"] != 50.0 {
		t.Fatalf("A = %v", a)
	}

	// 新行。
	list, _ = svc.store.SectorFlow(ctx, "20260106", "industry", store.FlowEM)
	found := false
	for _, r := range list {
		if r["code"] == "B" && r["name"] == "证券" && r["main_net"] == 30.0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("B 未导入: %v", list)
	}

	if _, err := svc.ImportHistory(ctx, nil); err == nil {
		t.Fatal("空 rows 应 400")
	}
}

func TestLatestTradingDate(t *testing.T) {
	at := func(y, mo, d, h, mi int) time.Time { return time.Date(y, time.Month(mo), d, h, mi, 0, 0, timeutil.CN) }
	cases := []struct {
		now  time.Time
		want string
	}{
		{at(2026, 1, 9, 10, 0), "20260108"},  // 周五盘中 → 周四
		{at(2026, 1, 9, 16, 0), "20260109"},  // 周五收盘后 → 周五
		{at(2026, 1, 10, 12, 0), "20260109"}, // 周六 → 周五
		{at(2026, 1, 12, 10, 0), "20260109"}, // 周一盘中 → 周五
	}
	for _, tc := range cases {
		if got := LatestTradingDate(tc.now); got != tc.want {
			t.Errorf("LatestTradingDate(%v) = %s, want %s", tc.now, got, tc.want)
		}
	}
}

func TestEnsureSectorFlow(t *testing.T) {
	ctx := context.Background()

	svc, _ := newTestService(t)
	svc.now = func() time.Time { return time.Date(2026, 1, 10, 12, 0, 0, 0, timeutil.CN) }
	emCalls := 0
	svc.WithSectorSources(
		func(context.Context) ([]map[string]any, error) {
			emCalls++
			return []map[string]any{
				{"biz": "industry", "code": "BK1", "name": "银行", "main_net": 1e8},
				{"biz": "concept", "code": "BK2", "name": "概念", "main_net": 2e8},
			}, nil
		},
		func(context.Context) ([]map[string]any, error) { return nil, nil })

	res, err := svc.EnsureSectorFlow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res["source"] != "em" || res["status"] != "ok" || res["count"] != 2 ||
		res["industry"] != 1 || res["concept"] != 1 {
		t.Fatalf("res = %v", res)
	}
	if exists, _ := svc.store.SectorFlowExists(ctx, "20260109", store.FlowEM); !exists {
		t.Fatal("东财快照未落库")
	}

	// 第二次直接命中缓存。
	res, _ = svc.EnsureSectorFlow(ctx)
	if res["status"] != "cached" || emCalls != 1 {
		t.Fatalf("cached = %v, emCalls=%d", res, emCalls)
	}

	// 东财失败 → 财联社降级，写入独立表。
	svc2, _ := newTestService(t)
	svc2.now = svc.now
	svc2.WithSectorSources(
		func(context.Context) ([]map[string]any, error) { return nil, errors.New("down") },
		func(context.Context) ([]map[string]any, error) {
			return []map[string]any{{"biz": "industry", "code": "cls1", "name": "行业", "main_net": 5e7}}, nil
		})
	res, _ = svc2.EnsureSectorFlow(ctx)
	if res["source"] != "cls" || res["count"] != 1 {
		t.Fatalf("cls = %v", res)
	}
	if exists, _ := svc2.store.SectorFlowExists(ctx, "20260109", store.FlowCLS); !exists {
		t.Fatal("财联社快照未落库")
	}

	// 两边都不可用 → empty。
	svc3, _ := newTestService(t)
	svc3.now = svc.now
	svc3.WithSectorSources(
		func(context.Context) ([]map[string]any, error) { return nil, nil },
		func(context.Context) ([]map[string]any, error) { return nil, nil })
	res, _ = svc3.EnsureSectorFlow(ctx)
	if res["status"] != "empty" {
		t.Fatalf("empty = %v", res)
	}
}

func TestMarketAmountTop(t *testing.T) {
	ctx := context.Background()

	svc, db := newTestService(t)
	svc.now = func() time.Time { return time.Date(2026, 1, 9, 16, 0, 0, 0, timeutil.CN) }
	if _, err := db.Exec(`INSERT INTO stock_industry(code, industry, updated_at) VALUES('600000','银行','2026-01-01')`); err != nil {
		t.Fatal(err)
	}

	emRows := []map[string]any{
		{"code": "600002", "name": "丙", "amount": 3e9, "price": 30.0, "pct": 5.0, "industry": ""},
		{"code": "600000", "name": "甲", "amount": 1e9, "price": 10.0, "pct": 2.0, "industry": ""},
		{"code": "X", "name": "旧榜", "amount": 5e8, "price": 5.0, "pct": 1.0, "industry": "其他"},
	}
	svc.WithAmountTopSources(
		func(context.Context, int) ([]map[string]any, error) { return emRows, nil },
		func(context.Context, int) ([]map[string]any, error) { return nil, nil },
		func(context.Context) (float64, error) { return 2e10, nil },
	)

	res, err := svc.MarketAmountTop(ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	if res["source"] != "eastmoney" || res["date"] != "20260109" || res["prev_date"] != "20260106" {
		t.Fatalf("res = %v", res)
	}
	if res["top_ratio"] != 22.5 || res["total_amount_yi"] != 200.0 {
		t.Fatalf("ratio = %v / %v", res["top_ratio"], res["total_amount_yi"])
	}
	rows := res["rows"].([]map[string]any)
	if rows[0]["rank"] != 1 || rows[1]["rank"] != 2 {
		t.Fatalf("ranks = %v", rows)
	}
	if rows[1]["industry"] != "银行" {
		t.Fatalf("行业未补全: %v", rows[1])
	}
	if rows[2]["rank_delta"] != -1 || rows[2]["is_new"] != false {
		t.Fatalf("X = %v", rows[2])
	}
	if rows[0]["is_new"] != true {
		t.Fatalf("C 应为新进: %v", rows[0])
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ff_amount_top WHERE date='20260109'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("落库 = %d, %v", n, err)
	}

	// 东财为空 → 新浪降级。
	svc2, _ := newTestService(t)
	svc2.now = svc.now
	svc2.WithAmountTopSources(
		func(context.Context, int) ([]map[string]any, error) { return nil, nil },
		func(context.Context, int) ([]map[string]any, error) {
			return []map[string]any{{"code": "600003", "name": "丁", "amount": 1e8}}, nil
		},
		func(context.Context) (float64, error) { return 0, errors.New("no quotes") },
	)
	res, _ = svc2.MarketAmountTop(ctx, 20)
	if res["source"] != "sina" || len(res["rows"].([]map[string]any)) != 1 {
		t.Fatalf("sina = %v", res)
	}
	if res["top_ratio"] != nil {
		t.Fatalf("分母不可用时 top_ratio 应为 nil: %v", res["top_ratio"])
	}

	// 两源都空 → 本地快照兜底。
	svc3, db3 := newTestService(t)
	svc3.now = svc.now
	if _, err := db3.Exec(`INSERT INTO market_snapshot(date, code, name, amount) VALUES
		('20251204','600000','甲',100000000), ('20251204','600001','乙',300000000)`); err != nil {
		t.Fatal(err)
	}
	svc3.WithAmountTopSources(nil, nil, nil)
	res, _ = svc3.MarketAmountTop(ctx, 20)
	if res["source"] != "snapshot" || res["date"] != "20251204" {
		t.Fatalf("snapshot = %v", res)
	}
	snapRows := res["rows"].([]map[string]any)
	if snapRows[0]["code"] != "600001" || snapRows[0]["amount_yi"] != 3.0 {
		t.Fatalf("snapshot rows = %v", snapRows)
	}

	// 无任何数据。
	svc4, _ := newTestService(t)
	svc4.now = svc.now
	svc4.WithAmountTopSources(nil, nil, nil)
	res, _ = svc4.MarketAmountTop(ctx, 20)
	if res["source"] != "none" || len(res["rows"].([]map[string]any)) != 0 {
		t.Fatalf("none = %v", res)
	}
}

func TestCybWeightTop(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO stock_industry(code, industry, updated_at) VALUES('600000','银行','2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	fp := func(v float64) *float64 { return &v }
	svc.WithCybSources(
		func(context.Context) ([]map[string]any, error) {
			return []map[string]any{
				{"code": "600001", "name": "乙", "industry": "工业", "weight": fp(10), "weight_str": "10.00%", "date": "2026-01-05"},
				{"code": "600000", "name": "甲", "industry": "工业", "weight": fp(5), "weight_str": "5.00%", "date": "2026-01-05"},
			}, nil
		},
		func(context.Context, []string) (map[string]CybQuote, error) {
			return map[string]CybQuote{
				"600000": {Name: "甲行情", Price: fp(12), Amount: fp(1e9), TotalMV: fp(1e10)},
			}, nil
		})

	res, err := svc.CybWeightTop(ctx, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if res["asof"] != "2026-01-05" || res["source"] != "中证指数网" {
		t.Fatalf("res = %v", res)
	}
	rows := res["rows"].([]map[string]any)
	if len(rows) != 2 || rows[0]["code"] != "600001" || rows[1]["code"] != "600000" {
		t.Fatalf("rows = %v", rows)
	}
	a := rows[1]
	// 中证一级行业被持久表的细分行业覆盖。
	if a["industry"] != "银行" {
		t.Fatalf("industry = %v", a["industry"])
	}
	if price := dbval.AsFloat(a["price"]); price == nil || *price != 12.0 || a["amount_yi"] != 10.0 {
		t.Fatalf("a = %v", a)
	}
	// 无行情时保留 nil 而不是 0。
	b := rows[0]
	if dbval.AsFloat(b["price"]) != nil || b["amount_yi"] != nil {
		t.Fatalf("b = %v", b)
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ff_cyb_weight WHERE weight_date='20260105'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("落库 = %d, %v", n, err)
	}
}

func TestRealtimeFlowAndBreaker(t *testing.T) {
	svc, _ := newTestService(t)
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, timeutil.CN)
	svc.now = func() time.Time { return now }

	calls := 0
	fail := true
	svc.WithRealtimeSource(func(context.Context) ([]string, error) {
		calls++
		if fail {
			return nil, errors.New("down")
		}
		return []string{"2026-01-05 09:31,100,10,20,30,40", "bad"}, nil
	})

	for i := 0; i < 3; i++ {
		if _, err := svc.RealtimeFlow(context.Background()); err == nil {
			t.Fatalf("第 %d 次应失败", i)
		}
	}
	// 熔断打开：不再调用数据源。
	if _, err := svc.RealtimeFlow(context.Background()); err == nil || !strings.Contains(err.Error(), "熔断") {
		t.Fatalf("err = %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}

	// 冷却期满后半开探测成功。
	now = now.Add(301 * time.Second)
	fail = false
	data, err := svc.RealtimeFlow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("calls = %d, want 4", calls)
	}
	rows := data["rows"].([]map[string]any)
	if len(rows) != 1 || data["date"] != "20260105" {
		t.Fatalf("data = %v", data)
	}
	if rows[0]["main"] != 100.0 || rows[0]["super"] != 40.0 {
		t.Fatalf("row = %v", rows[0])
	}

	// 成功后再失败一次不应立刻熔断（计数已清零）。
	fail = true
	_, _ = svc.RealtimeFlow(context.Background())
	if _, err := svc.RealtimeFlow(context.Background()); err == nil || strings.Contains(err.Error(), "熔断") {
		t.Fatalf("err = %v（尚未达到 3 次失败）", err)
	}
}
