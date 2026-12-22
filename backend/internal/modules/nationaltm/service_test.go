package nationaltm

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestNationalTMRead(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO nt_positions_analysis
		(ts_code, holder_name, period_end, is_latest, status, confidence, update_time) VALUES
		('600000','中央汇金资产管理有限责任公司','20260101',1,'盈利','A','2026-01-05 10:00:00'),
		('600000','全国社保基金一一组合','20260101',1,'被套','B','2026-01-06 10:00:00'),
		('600001','其他机构','20260101',1,'盈利','C','2026-01-04 10:00:00'),
		('600002','中央汇金资产管理有限责任公司','20251201',0,'盈利','D','2025-12-01 10:00:00')`); err != nil {
		t.Fatal(err)
	}

	svc := NewService(store.New(db))
	ctx := context.Background()

	groups, err := svc.Groups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 5 || groups[0].Name != "(全部)" || groups[0].Count != 3 {
		t.Fatalf("groups = %+v", groups)
	}
	byName := map[string]int{}
	for _, g := range groups {
		byName[g.Name] = g.Count
	}
	if byName["👑 国家队核心"] != 1 || byName["🛡️ 社保大军"] != 1 ||
		byName["👴 养老金战队"] != 0 || byName["📈 产业孵化与战略投资"] != 0 {
		t.Fatalf("groups = %v", byName)
	}

	statuses, err := svc.Statuses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 2 {
		t.Fatalf("statuses = %v", statuses)
	}

	levels, err := svc.ConfidenceLevels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	lm := map[string]int{}
	for _, l := range levels {
		lm[l.Level] = l.Count
	}
	if len(levels) != 4 || lm["A"] != 1 || lm["B"] != 1 || lm["C"] != 1 || lm["D"] != 0 {
		t.Fatalf("levels = %+v", levels)
	}

	date, err := svc.LatestDate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if date != "2026-01-06 10:00:00" {
		t.Fatalf("date = %s", date)
	}
}

func TestNationalTMRankDetailHistory(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`INSERT INTO nt_stock_basic(ts_code, name) VALUES('600000','浦发银行')`,
		`INSERT INTO nt_positions_analysis
			(ts_code, holder_name, period_end, hold_amount, est_cost, curr_price, profit_rate, is_latest, status, confidence, update_time)
		 VALUES
			('600000','中央汇金','20260101',100,10,12,0.2,1,'盈利','A','2026-01-05 10:00:00'),
			('600000','社保基金','20260101',50,20,18,-0.1,1,'被套','B','2026-01-05 10:00:00'),
			('600000','中央汇金','20251201',80,9,11,0.1,0,'盈利','A','2025-12-01 10:00:00')`,
		`INSERT INTO nt_stock_fundamentals(ts_code, curr_price, pe_ttm) VALUES('600000', 12.0, 8.5)`,
		`INSERT INTO nt_market_data(ts_code, trade_date, open, high, low, close, volume, amount) VALUES
			('600000','20260101',11,12,10,11.5,1000,11500),
			('600000','20220101',8,9,7,8.5,800,6800)`,
		`INSERT INTO nt_history_cost(ts_code, holder_name, hist_cost, total_invest, total_shares, first_buy_date, calc_date) VALUES
			('600000','中央汇金',9.5,9500,1000,'20230101','2026-01-05')`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	svc.now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, timeutil.CN) }
	ctx := context.Background()

	ranks, err := svc.Rank(ctx, 10, "total_profit")
	if err != nil {
		t.Fatal(err)
	}
	if len(ranks) != 2 || ranks[0]["holder_name"] != "中央汇金" {
		t.Fatalf("ranks = %v", ranks)
	}
	if ranks[0]["total_profit"] != 2000000.0 || ranks[1]["total_profit"] != -1000000.0 {
		t.Fatalf("profit = %v / %v", ranks[0]["total_profit"], ranks[1]["total_profit"])
	}
	// 非法 sort_by 在 handler 校验，service 下退回默认列。
	if _, err := svc.Rank(ctx, 10, "bad"); err != nil {
		t.Fatal(err)
	}

	detail := svc.StockDetail(ctx, "600000")
	positions := detail["positions"].([]map[string]any)
	if len(positions) != 2 || positions[0]["name"] != "浦发银行" {
		t.Fatalf("positions = %v", positions)
	}
	if len(detail["fundamentals"].(map[string]any)) == 0 {
		t.Fatalf("fundamentals = %v", detail["fundamentals"])
	}
	// 三年窗口外的那根 K 线被排除。
	if klines := detail["klines"].([]map[string]any); len(klines) != 1 || klines[0]["trade_date"] != "20260101" {
		t.Fatalf("klines = %v", klines)
	}
	if len(detail["history_costs"].([]map[string]any)) != 1 {
		t.Fatalf("history_costs = %v", detail["history_costs"])
	}

	hist := svc.PositionHistory(ctx, "600000", "中央汇金")
	if len(hist) != 2 || hist[0]["period_end"] != "20251201" || hist[1]["period_end"] != "20260101" {
		t.Fatalf("history = %v", hist)
	}

	costs := svc.HistoryCosts(ctx, "600000")
	if len(costs) != 1 || costs[0]["hist_cost"] != 9.5 {
		t.Fatalf("costs = %v", costs)
	}
}

func TestNTOverviewPositions(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`INSERT INTO nt_stock_basic(ts_code, name) VALUES('600000','浦发银行')`,
		`INSERT INTO nt_positions_analysis
			(ts_code, holder_name, period_end, hold_amount, est_cost, curr_price, profit_rate, is_latest, status, confidence)
		 VALUES
			('600000','中央汇金','20260101',100,10,12,0.2,1,'盈利','A'),
			('600000','社保基金','20260101',50,20,18,-0.1,1,'被套','B')`,
		`INSERT INTO nt_shareholders(ts_code, holder_name, end_date, ann_date)
			VALUES('600000','中央汇金','20260101','20260110')`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	svc.now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, timeutil.CN) }
	ctx := context.Background()

	ov := svc.Overview(ctx, "", "", "", "")
	if ov["total_holdings"] != int64(2) || ov["profit_count"] != int64(1) || ov["loss_count"] != int64(1) {
		t.Fatalf("overview = %v", ov)
	}
	if ov["avg_profit_rate"] != 5.0 || ov["position_yield"] != 5.0 {
		t.Fatalf("rates = %v / %v", ov["avg_profit_rate"], ov["position_yield"])
	}
	if ov["total_profit_yi"] != 0.01 || ov["total_position_yi"] != 0.21 || ov["total_cost_yi"] != 0.2 {
		t.Fatalf("amounts = %v / %v / %v", ov["total_profit_yi"], ov["total_position_yi"], ov["total_cost_yi"])
	}
	if ov["update_time"] != "06月01日 12:00" {
		t.Fatalf("update_time = %v", ov["update_time"])
	}

	// 分组只命中中央汇金。
	if grouped := svc.Overview(ctx, "👑 国家队核心", "", "", ""); grouped["total_holdings"] != int64(1) {
		t.Fatalf("grouped = %v", grouped)
	}
	// 状态筛选。
	if one := svc.Overview(ctx, "", "盈利", "", ""); one["total_holdings"] != int64(1) {
		t.Fatalf("status = %v", one)
	}

	pos := svc.Positions(ctx, "", "", "", 1, 50, "profit_rate", "desc", "", "")
	items := pos["items"].([]map[string]any)
	if len(items) != 2 || items[0]["holder_name"] != "中央汇金" {
		t.Fatalf("positions = %v", items)
	}
	if items[0]["name"] != "浦发银行" || items[0]["hold_weight"] != 1.0 {
		t.Fatalf("item[0] = %v", items[0])
	}
	if items[0]["ann_date"] != "20260110" {
		t.Fatalf("ann_date = %v", items[0]["ann_date"])
	}
	pagination := pos["pagination"].(map[string]any)
	if pagination["total"] != 2 || pagination["pages"] != 1 {
		t.Fatalf("pagination = %v", pagination)
	}

	// 搜索与分页。
	searched := svc.Positions(ctx, "", "", "600000", 1, 50, "profit_rate", "desc", "", "")
	if searched["pagination"].(map[string]any)["total"] != 2 {
		t.Fatalf("search = %v", searched["pagination"])
	}
	paged := svc.Positions(ctx, "", "", "", 2, 1, "profit_rate", "desc", "", "")
	if len(paged["items"].([]map[string]any)) != 1 || paged["pagination"].(map[string]any)["pages"] != 2 {
		t.Fatalf("paged = %v", paged["pagination"])
	}
	// 非法排序退回默认。
	if bad := svc.Positions(ctx, "", "", "", 1, 50, "evil; drop", "desc", "", ""); len(bad["items"].([]map[string]any)) != 2 {
		t.Fatalf("bad sort = %v", bad)
	}
}

func TestHolderPortfolioRepairReport(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`INSERT INTO nt_stock_basic(ts_code, name) VALUES('600000','浦发银行'), ('600001','甲股')`,
		`INSERT INTO nt_positions_analysis
			(ts_code, holder_name, period_end, hold_amount, est_cost, curr_price, profit_rate, is_latest, status, confidence, cost_source)
		 VALUES
			('600000','中央汇金','20260101',100,10,12,0.2,1,'盈利','A','历史回溯'),
			('600001','中央汇金','20260101',50,20,18,-0.1,1,'被套','B','近期估算'),
			('600000','社保基金','20260101',10,5,6,0.2,1,'盈利','A','历史回溯')`,
		`INSERT INTO nt_history_cost(ts_code, holder_name, hist_cost) VALUES('600000','中央汇金',9.5)`,
		`INSERT INTO nt_shareholders(ts_code, holder_name, end_date, ann_date, report_type)
		 VALUES('600000','中央汇金','20260601','20260602','TOP10')`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	svc.now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, timeutil.CN) }
	ctx := context.Background()

	hp := svc.HolderPortfolio(ctx, "中央汇金", "", "")
	if hp["total_holdings"] != 2 || hp["total_position_yi"] != 0.21 ||
		hp["total_cost_yi"] != 0.2 || hp["total_profit_yi"] != 0.01 || hp["position_yield"] != 5.0 {
		t.Fatalf("holder portfolio = %v", hp)
	}
	first := hp["items"].([]map[string]any)[0]
	if first["ts_code"] != "600000" || first["position_value_yi"] != 0.12 ||
		first["profit_yi"] != 0.02 || first["proportion_pct"] != 57.14 {
		t.Fatalf("item[0] = %v", first)
	}
	if filtered := svc.HolderPortfolio(ctx, "中央汇金", "盈利", ""); filtered["total_holdings"] != 1 {
		t.Fatalf("filtered = %v", filtered)
	}

	rs := svc.RepairStatus(ctx)
	if rs["total_holdings"] != 2 || rs["with_history_cost"] != 1 ||
		rs["need_repair"] != 1 || rs["repair_rate"] != 50.0 {
		t.Fatalf("repair status = %v", rs)
	}

	rm := svc.ReportMonitor(ctx)
	if rm["today"] != "20260601" || rm["latest_end_date"] != "20260601" ||
		rm["latest_ann_date"] != "20260602" || rm["is_report_day"] != true {
		t.Fatalf("report monitor = %v", rm)
	}
	if rm["stock_count_today"] != 1 || len(rm["stocks_today"].([]map[string]any)) != 1 {
		t.Fatalf("stocks = %v", rm["stocks_today"])
	}
	if rm["stocks_today"].([]map[string]any)[0]["type"] != "end_date" {
		t.Fatalf("type = %v", rm["stocks_today"])
	}

	// 非财报日。
	svc.now = func() time.Time { return time.Date(2026, 6, 3, 12, 0, 0, 0, timeutil.CN) }
	rm = svc.ReportMonitor(ctx)
	if rm["is_report_day"] != false || rm["stock_count_today"] != 0 {
		t.Fatalf("non-report day = %v", rm)
	}
}
