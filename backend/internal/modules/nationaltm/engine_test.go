package nationaltm

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestRunAnalysisAndRepair(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	// 92 天日线：VWAP = 10。
	start := time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC)
	for d := start; !d.After(time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		if _, err := db.Exec(`INSERT INTO nt_market_data(ts_code, trade_date, open, close, high, low, volume, amount)
			VALUES('600000', ?, 12, 12, 12, 12, 10000, 10000000)`, d.Format("20060102")); err != nil {
			t.Fatal(err)
		}
	}
	stmts := []string{
		`INSERT INTO stock_list(code, name) VALUES('600000','浦发银行')`,
		`INSERT INTO nt_shareholders(ts_code, end_date, holder_name, hold_amount, report_type) VALUES
			('600000','20250930','中央汇金',100,'TOP10'),
			('600000','20251231','中央汇金',120,'TOP10'),
			('600000','20250930','社保基金',50,'TOP10'),
			('600000','20251231','社保基金',60,'TOP10')`,
		`INSERT INTO nt_history_cost(ts_code, holder_name, hist_cost) VALUES('600000','社保基金',8)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	svc.now = func() time.Time { return time.Date(2026, 1, 1, 10, 0, 0, 0, timeutil.CN) }

	summary, err := svc.RunAnalysis(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if summary["status"] != "ok" || summary["total_rows"] != 4 || summary["analysis_rows"] != 4 ||
		summary["latest_count"] != 2 {
		t.Fatalf("summary = %v", summary)
	}
	dist := summary["confidence_dist"].(map[string]int)
	// 社保两行走历史成本(B×2)；汇金最新行 C，早期行无行情窗口 D。
	if dist["C"] != 1 || dist["B"] != 2 || dist["D"] != 1 {
		t.Fatalf("confidence = %v", dist)
	}

	var (
		estCost, estOpt, estCon, curr, profit        float64
		status, costSource, confidence, change, name string
		isLatest                                     int
	)
	if err := db.QueryRow(`SELECT a.est_cost, a.est_cost_opt, a.est_cost_con, a.curr_price,
		a.profit_rate, a.status, a.cost_source, a.confidence, a.change_analysis, a.is_latest, b.name
		FROM nt_positions_analysis a LEFT JOIN nt_stock_basic b ON a.ts_code=b.ts_code
		WHERE a.holder_name='中央汇金' AND a.period_end='20251231'`).Scan(
		&estCost, &estOpt, &estCon, &curr, &profit, &status, &costSource, &confidence, &change, &isLatest, &name); err != nil {
		t.Fatal(err)
	}
	if estCost != 10 || estOpt != 9.5 || estCon != 10.5 || curr != 12 || profit != 0.2 {
		t.Fatalf("vwap 分支 = %v %v %v %v %v", estCost, estOpt, estCon, curr, profit)
	}
	if status != "盈利" || costSource != "⚡️ 近期估算" || confidence != "C" || isLatest != 1 {
		t.Fatalf("fields = %s %s %s %d", status, costSource, confidence, isLatest)
	}
	// 最新行应基于上一期（100 万股）识别为增持 20%（D-023 修正后）。
	if change != "(20251231) 🔺 披露增持20.0% | 60日VWAP≈10.00, 现价较其+20.0%" {
		t.Fatalf("change = %s", change)
	}
	if name != "浦发银行" {
		t.Fatalf("name = %s", name)
	}

	var histProfit float64
	var histStatus, histSource, histConf string
	if err := db.QueryRow(`SELECT profit_rate, status, cost_source, confidence
		FROM nt_positions_analysis WHERE holder_name='社保基金' AND period_end='20251231'`).Scan(
		&histProfit, &histStatus, &histSource, &histConf); err != nil {
		t.Fatal(err)
	}
	if histProfit != 0.5 || histStatus != "高利" || histSource != "⏳ 历史回溯" || histConf != "B" {
		t.Fatalf("历史分支 = %v %s %s %s", histProfit, histStatus, histSource, histConf)
	}

	// 旧行 is_latest = 0，且首期无前值，仍为首次观察。
	var oldLatest int
	var oldChange string
	_ = db.QueryRow(`SELECT is_latest, change_analysis FROM nt_positions_analysis
		WHERE holder_name='中央汇金' AND period_end='20250930'`).Scan(&oldLatest, &oldChange)
	if oldLatest != 0 {
		t.Fatalf("old is_latest = %d", oldLatest)
	}
	if oldChange != "🆕 首次观察持仓" {
		t.Fatalf("old change = %s", oldChange)
	}

	// 社保基金最新行：增持 20%，带历史回溯成本的 VWAP 对比。
	var socialChange string
	if err := db.QueryRow(`SELECT change_analysis FROM nt_positions_analysis
		WHERE holder_name='社保基金' AND period_end='20251231'`).Scan(&socialChange); err != nil {
		t.Fatal(err)
	}
	if socialChange != "(20251231) 🔺 披露增持20.0% | 60日VWAP≈10.00 (较回溯+25.0%), 现价较其+20.0%" {
		t.Fatalf("social change = %s", socialChange)
	}

	// 修复：清空区间字段后重算。
	if _, err := db.Exec(`UPDATE nt_positions_analysis SET est_cost_opt=NULL, est_cost_con=NULL,
		profit_rate_opt=NULL, profit_rate_con=NULL`); err != nil {
		t.Fatal(err)
	}
	repair, err := svc.RepairAnalysis(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if repair["updated"] != 4 || repair["recomputed"] != true {
		t.Fatalf("repair = %v", repair)
	}
	var opt, po *float64
	if err := db.QueryRow(`SELECT est_cost_opt, profit_rate_opt FROM nt_positions_analysis
		WHERE holder_name='中央汇金' AND period_end='20251231'`).Scan(&opt, &po); err != nil {
		t.Fatal(err)
	}
	if opt == nil || *opt != 9.5 || po == nil || *po != 0.2632 {
		t.Fatalf("repair = %v %v", opt, po)
	}
}
