package nationaltm

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func splitMarketRows() []map[string]any {
	rows := make([]map[string]any, 0, 100)
	start := time.Date(2025, 10, 1, 0, 0, 0, 0, timeutil.CN)
	for d := start; !d.After(time.Date(2026, 1, 5, 0, 0, 0, 0, timeutil.CN)); d = d.AddDate(0, 0, 1) {
		rows = append(rows, map[string]any{
			"trade_date": d.Format(timeutil.DateLayout),
			"amount":     1e7, "volume": 1e4,
		})
	}
	// 2026-01-06 10 转 10：原始价 10 -> 5，成交股本翻倍。
	rows = append(rows, map[string]any{
		"trade_date": "20260106", "amount": 1e7, "volume": 2e4,
	})
	return rows
}

func TestCalcSingleHolderAdjustedAcrossSplit(t *testing.T) {
	events := []klineadjust.Event{{Code: "600000", Date: "20260106", Songzhuangu: 10}}
	market := splitMarketRows()

	// 2026-01-06 披露持股数由 100 万变为 200 万股（含送转被动增加）。
	holders := []map[string]any{
		{"end_date": "20260105", "hold_amount": 100.0},
		{"end_date": "20260106", "hold_amount": 200.0},
	}
	cost, first, shares, invest := CalcSingleHolderAdjusted(holders, market, events)
	if first == nil || *first != "20260105" {
		t.Fatalf("first = %v", first)
	}
	if cost != 4.75 || shares != 200 || invest != 950 {
		t.Fatalf("cost=%v shares=%v invest=%v（应按实际披露股数与名义现金口径）", cost, shares, invest)
	}
	// 送转属于被动增股：100 万 -> 200 万股，不应被识别为主动增持。
	series := CalcSingleHolderSeries(holders, func(string) float64 { return 10 }, events, "中央汇金")
	if len(series.States) != 2 {
		t.Fatalf("states = %d", len(series.States))
	}
	st := series.States[1]
	if st.BonusShares != 100 || st.PassiveDelta != 100 || st.ActiveDelta != 0 {
		t.Fatalf("split attribution = bonus %v passive %v active %v", st.BonusShares, st.PassiveDelta, st.ActiveDelta)
	}

	// 除权后才首次买入：90 日 VWAP 窗口内历史价与成交量都应折算到 01-06 基准。
	lateBuyer := []map[string]any{{"end_date": "20260106", "hold_amount": 100.0}}
	cost, first, shares, invest = CalcSingleHolderAdjusted(lateBuyer, market, events)
	if first == nil || *first != "20260106" {
		t.Fatalf("first = %v", first)
	}
	if cost != 4.75 || shares != 100 || invest != 475 {
		t.Fatalf("cost=%v shares=%v invest=%v", cost, shares, invest)
	}
}

func TestRunAnalysisAdjustsCrossSplit(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	start := time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC)
	for d := start; !d.After(time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		if _, err := db.Exec(`INSERT INTO nt_market_data(ts_code, trade_date, open, close, high, low, volume, amount)
			VALUES('600000', ?, 10, 10, 10, 10, 10000, 10000000)`, d.Format("20060102")); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []struct {
		date   string
		close  float64
		volume float64
		amount float64
	}{
		{"20260106", 5.0, 20000, 10000000},
		{"20260107", 5.5, 20000, 11000000},
		{"20260108", 5.5, 20000, 11000000},
	} {
		if _, err := db.Exec(`INSERT INTO nt_market_data(ts_code, trade_date, open, close, high, low, volume, amount)
			VALUES('600000', ?, ?, ?, ?, ?, ?, ?)`, r.date, r.close, r.close, r.close, r.close, r.volume, r.amount); err != nil {
			t.Fatal(err)
		}
	}
	stmts := []string{
		`INSERT INTO stock_list(code, name) VALUES('600000','浦发银行')`,
		`INSERT INTO adjust_factor(code, date, songzhuangu) VALUES('600000','20260106',10)`,
		`INSERT INTO nt_shareholders(ts_code, end_date, holder_name, hold_amount, report_type) VALUES
			('600000','20251231','中央汇金',100,'TOP10'),
			('600000','20251231','中央汇金',100,'TOP10_FLOAT'),
			('600000','20251231','社保基金',50,'TOP10')`,
		`INSERT INTO nt_history_cost(ts_code, holder_name, hist_cost, first_buy_date) VALUES('600000','社保基金',10,'20251231')`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	svc.now = func() time.Time { return time.Date(2026, 1, 9, 10, 0, 0, 0, timeutil.CN) }
	if _, err := svc.RunAnalysis(context.Background()); err != nil {
		t.Fatal(err)
	}

	var (
		estCost, curr, profit float64
		status, source        string
	)
	if err := db.QueryRow(`SELECT est_cost, curr_price, profit_rate, status, cost_source
		FROM nt_positions_analysis WHERE holder_name='中央汇金'`).Scan(&estCost, &curr, &profit, &status, &source); err != nil {
		t.Fatal(err)
	}
	if estCost != 9.5 || curr != 5.5 || profit != 0.1579 || status != "盈利" || source != "⏳ 历史回溯" {
		t.Fatalf("汇金复权口径 = cost %v curr_raw %v profit %v status %s source %s", estCost, curr, profit, status, source)
	}

	var histProfit float64
	if err := db.QueryRow(`SELECT profit_rate FROM nt_positions_analysis
		WHERE holder_name='社保基金'`).Scan(&histProfit); err != nil {
		t.Fatal(err)
	}
	if histProfit != 0.1579 {
		t.Fatalf("社保历史成本跨除权日 profit = %v, want 0.1579", histProfit)
	}
	// 旧版 nt_history_cost 应在 RunAnalysis 中自动回填为新口径（实际股数/名义现金）。
	var (
		hc, hInvest, hShares float64
		hBasis               string
		hVersion             int
	)
	if err := db.QueryRow(`SELECT hist_cost, total_invest, total_shares, basis_date, calc_version
		FROM nt_history_cost WHERE ts_code='600000' AND holder_name='社保基金'`).Scan(
		&hc, &hInvest, &hShares, &hBasis, &hVersion); err != nil {
		t.Fatal(err)
	}
	if hc != 9.5 || hInvest != 475 || hShares != 50 || hBasis != "20251231" || hVersion != historyCostVersion {
		t.Fatalf("auto backfill = cost %v invest %v shares %v basis %s version %d", hc, hInvest, hShares, hBasis, hVersion)
	}
	// 同一报告期存在 TOP10/TOP10_FLOAT 时应只生成一条分析结果。
	var posCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM nt_positions_analysis WHERE ts_code='600000' AND holder_name='中央汇金'`).Scan(&posCount); err != nil {
		t.Fatal(err)
	}
	if posCount != 1 {
		t.Fatalf("TOP10/TOP10_FLOAT 应去重为一条分析结果, got %d", posCount)
	}

	if _, err := svc.RepairAnalysis(context.Background()); err != nil {
		t.Fatal(err)
	}
	var profitOpt *float64
	if err := db.QueryRow(`SELECT profit_rate_opt FROM nt_positions_analysis
		WHERE holder_name='中央汇金'`).Scan(&profitOpt); err != nil {
		t.Fatal(err)
	}
	if profitOpt == nil || *profitOpt != 0.2188 {
		t.Fatalf("repair profit_opt = %v, want 0.2188", profitOpt)
	}
}

func TestRunHistoryTraceWithSplit(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO nt_shareholders(ts_code, end_date, holder_name, hold_amount, report_type)
		VALUES('600000','20260105','中央汇金',100,'TOP10'),('600000','20260106','中央汇金',200,'TOP10')`); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		date   string
		close  float64
		volume float64
		amount float64
	}{
		{"20251001", 10, 10000, 10000000},
		{"20260105", 10, 10000, 10000000},
		{"20260106", 5, 20000, 10000000},
	} {
		if _, err := db.Exec(`INSERT INTO nt_market_data(ts_code, trade_date, close, volume, amount)
			VALUES('600000', ?, ?, ?, ?)`, r.date, r.close, r.volume, r.amount); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, songzhuangu) VALUES('600000','20260106',10)`); err != nil {
		t.Fatal(err)
	}

	fetch := func(_ context.Context, _ string) ([]map[string]any, error) {
		return []map[string]any{
			{"HOLDER_NAME": "中央汇金资产管理有限责任公司", "END_DATE": "2026-01-05 00:00:00", "HOLD_NUM": 1000000},
			{"HOLDER_NAME": "中央汇金资产管理有限责任公司", "END_DATE": "2026-01-06 00:00:00", "HOLD_NUM": 2000000},
		}, nil
	}
	svc := NewService(store.New(db)).WithHolderFetcher(fetch)
	svc.now = func() time.Time { return time.Date(2026, 2, 1, 10, 0, 0, 0, timeutil.CN) }
	if _, err := svc.RunHistoryTrace(context.Background(), "incremental"); err != nil {
		t.Fatal(err)
	}
	var (
		cost, invest, shares float64
		firstBuy             string
	)
	if err := db.QueryRow(`SELECT hist_cost, total_invest, total_shares, first_buy_date
		FROM nt_history_cost WHERE ts_code='600000' AND holder_name='中央汇金'`).Scan(&cost, &invest, &shares, &firstBuy); err != nil {
		t.Fatal(err)
	}
	if cost != 4.75 || invest != 950 || shares != 200 || firstBuy != "20260105" {
		t.Fatalf("history_cost = cost %v invest %v shares %v first %v", cost, invest, shares, firstBuy)
	}
	var basisDate string
	var version int
	if err := db.QueryRow(`SELECT basis_date, calc_version FROM nt_history_cost
		WHERE ts_code='600000' AND holder_name='中央汇金'`).Scan(&basisDate, &version); err != nil {
		t.Fatal(err)
	}
	if basisDate != "20260106" || version != historyCostVersion {
		t.Fatalf("history meta = basis %s version %d", basisDate, version)
	}
}
