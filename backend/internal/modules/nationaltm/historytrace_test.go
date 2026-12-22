package nationaltm

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func marketRows(start time.Time, days int) []map[string]any {
	out := make([]map[string]any, 0, days)
	for i := 0; i < days; i++ {
		out = append(out, map[string]any{
			"trade_date": start.AddDate(0, 0, i).Format(timeutil.DateLayout),
			"amount":     1e7, "volume": 1e4,
		})
	}
	return out
}

func TestCalcSingleHolder(t *testing.T) {
	market := marketRows(time.Date(2025, 10, 24, 0, 0, 0, 0, timeutil.CN), 100)
	holders := []map[string]any{
		{"end_date": "20260105", "hold_amount": 100.0},
		{"end_date": "20260106", "hold_amount": 150.0},
		{"end_date": "20260107", "hold_amount": 120.0},
	}
	cost, first, shares, invest := CalcSingleHolder(holders, market)
	if first == nil || *first != "20260105" {
		t.Fatalf("first = %v", first)
	}
	if cost != 9.5 || shares != 120 || invest != 1140 {
		t.Fatalf("cost=%v shares=%v invest=%v", cost, shares, invest)
	}
}

func TestCalcSingleHolderResetsAfterGap(t *testing.T) {
	market := marketRows(time.Date(2025, 1, 1, 0, 0, 0, 0, timeutil.CN), 700)
	holders := []map[string]any{
		{"end_date": "20260105", "hold_amount": 100.0},
		{"end_date": "20260901", "hold_amount": 50.0},
	}
	cost, first, shares, invest := CalcSingleHolder(holders, market)
	if first == nil || *first != "20260901" {
		t.Fatalf("first = %v（间隔>180 天应重置）", first)
	}
	if cost != 9.5 || shares != 50 || invest != 475 {
		t.Fatalf("cost=%v shares=%v invest=%v", cost, shares, invest)
	}
}

func TestHolderMatch(t *testing.T) {
	if !IsHolderMatch("中央汇金资产管理有限责任公司", "中央汇金") {
		t.Error("包含关系应匹配")
	}
	if !IsHolderMatch("全国社保基金（一一一）组合", "全国社保基金(一一一)组合") {
		t.Error("全角括号应归一")
	}
	if IsHolderMatch("国新投资有限公司", "中央汇金") {
		t.Error("不相关名称不应匹配")
	}
}

func TestRunHistoryTrace(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO nt_shareholders(ts_code, end_date, holder_name, hold_amount, report_type)
		VALUES('600000','20260105','中央汇金',100,'TOP10')`); err != nil {
		t.Fatal(err)
	}
	for _, r := range marketRows(time.Date(2025, 10, 24, 0, 0, 0, 0, timeutil.CN), 100) {
		if _, err := db.Exec(`INSERT INTO nt_market_data(ts_code, trade_date, close, volume, amount)
			VALUES('600000', ?, 10, 10000, 10000000)`, r["trade_date"]); err != nil {
			t.Fatal(err)
		}
	}

	fetched := 0
	fetch := func(_ context.Context, secucode string) ([]map[string]any, error) {
		fetched++
		if secucode != "600000.SH" {
			t.Errorf("secucode = %s", secucode)
		}
		return []map[string]any{
			{"HOLDER_NAME": "中央汇金资产管理有限责任公司", "END_DATE": "20260105", "HOLD_NUM": 100},
			{"HOLDER_NAME": "中央汇金资产管理有限责任公司", "END_DATE": "20260106", "HOLD_NUM": 150},
		}, nil
	}

	svc := NewService(store.New(db)).WithHolderFetcher(fetch)
	svc.now = func() time.Time { return time.Date(2026, 2, 1, 10, 0, 0, 0, timeutil.CN) }

	res, err := svc.RunHistoryTrace(context.Background(), "incremental")
	if err != nil {
		t.Fatal(err)
	}
	if res["processed"] != 1 || res["total_records"] != 1 || res["mode"] != "incremental" {
		t.Fatalf("res = %v", res)
	}

	var (
		cost, invest, shares float64
		firstBuy             string
	)
	if err := db.QueryRow(`SELECT hist_cost, total_invest, total_shares, first_buy_date
		FROM nt_history_cost WHERE ts_code='600000' AND holder_name='中央汇金'`).Scan(
		&cost, &invest, &shares, &firstBuy); err != nil {
		t.Fatal(err)
	}
	if cost != 9.5 || invest != 1425 || shares != 150 || firstBuy != "20260105" {
		t.Fatalf("saved cost=%v invest=%v shares=%v first=%s", cost, invest, shares, firstBuy)
	}

	// 增量模式：已有成本记录 → 无任务。
	res, _ = svc.RunHistoryTrace(context.Background(), "incremental")
	if res["processed"] != 0 {
		t.Fatalf("second incremental = %v", res)
	}
	// 全量模式：重算。
	res, _ = svc.RunHistoryTrace(context.Background(), "full")
	if res["processed"] != 1 {
		t.Fatalf("full = %v", res)
	}

	// 抓取失败：逐票跳过，不返回错误。
	failing := func(context.Context, string) ([]map[string]any, error) {
		return nil, errors.New("network down")
	}
	svc.WithHolderFetcher(failing)
	res, err = svc.RunHistoryTrace(context.Background(), "full")
	if err != nil || res["processed"] != 0 {
		t.Fatalf("failing = %v, %v", res, err)
	}

	// 未配置抓取器：明确报错。
	svc2 := NewService(store.New(db))
	if _, err := svc2.RunHistoryTrace(context.Background(), "full"); err == nil {
		t.Fatal("未配置抓取器应报错")
	}
}
