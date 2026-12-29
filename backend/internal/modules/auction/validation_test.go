package auction

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestValidationHelpersMatchPython(t *testing.T) {
	// 期望值由 Python auction_logic 生成：
	//   spearman_ic([1,2,2,4],[10,20,30,40]) = 0.9487
	ic := spearmanIC([]float64{1, 2, 2, 4}, []float64{10, 20, 30, 40})
	if ic == nil || *ic != 0.9487 {
		t.Fatalf("spearmanIC = %v, want 0.9487", ic)
	}
	if spearmanIC([]float64{1, 1, 1}, []float64{1, 2, 3}) != nil {
		t.Fatal("全同值应返回 nil")
	}

	barUp := map[string]any{"open": 11.0, "high": 11.0, "low": 11.0, "close": 11.0}
	barDn := map[string]any{"open": 9.0, "high": 9.0, "low": 9.0, "close": 9.0}
	if !LimitUpLocked("600000", barUp, 10.0) {
		t.Fatal("一字涨停应判定买不进")
	}
	if LimitUpLocked("600000", map[string]any{"open": 10.5, "high": 11.0, "low": 10.4, "close": 11.0}, 10.0) {
		t.Fatal("有波动不应判定一字涨停")
	}
	// 10 → 9 是跌停价：一字跌停应判定卖不出；昨收不同则不是跌停价。
	if !LimitDownLocked("600000", barDn, 10.0) {
		t.Fatal("一字跌停应判定卖不出")
	}
	if LimitDownLocked("600000", barDn, 10.5) {
		t.Fatal("昨收 10.5 时 9.0 不是跌停价")
	}

	entry := 10.0
	mfe, mae := mfeMaePct(&entry, []map[string]any{
		{"high": 10.5, "low": 9.8}, {"high": 10.9, "low": 9.6},
	})
	if mfe == nil || *mfe != 9.0 || mae == nil || *mae != -4.0 {
		t.Fatalf("mfe/mae = %v / %v, want 9.0 / -4.0", mfe, mae)
	}
}

// TestValidationSummaryMatchesPython 用 Python validation_summary 生成的期望值做逐值对照。
func TestValidationSummaryMatchesPython(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	rows := []validationRow{
		{date: "20260105", score: 70.0, decile: 7, candidate: true, ret: 2.5, mfe: f(4.0), mae: f(-1.0)},
		{date: "20260105", score: 60.0, decile: 6, candidate: false, ret: -1.2, mfe: f(1.0), mae: f(-3.5)},
		{date: "20260105", score: 55.0, decile: 5, candidate: false, ret: 0.8, mfe: f(2.0), mae: f(-0.5)},
		{date: "20260105", score: 80.0, decile: 8, candidate: true, ret: 5.1, mfe: f(6.2), mae: f(-0.2)},
		{date: "20260106", score: 65.0, decile: 6, candidate: true, ret: -0.5, mfe: f(1.5), mae: f(-2.0)},
		{date: "20260106", score: 50.0, decile: 5, candidate: false, ret: 1.2, mfe: f(2.2), mae: f(-0.8)},
		{date: "20260106", score: 75.0, decile: 7, candidate: true, ret: 3.3, mfe: f(4.4), mae: f(-0.4)},
	}
	s := validationSummary(rows, 20, 200)

	if s.Days != 2 || s.Samples != 7 || s.From == nil || *s.From != "20260105" ||
		s.To == nil || *s.To != "20260106" {
		t.Fatalf("basic = %+v", s)
	}
	if len(s.DailyIC) != 2 ||
		s.DailyIC[0].Date != "20260105" || s.DailyIC[0].N != 4 || s.DailyIC[0].IC != 0.8 ||
		s.DailyIC[1].Date != "20260106" || s.DailyIC[1].N != 3 || s.DailyIC[1].IC != 0.5 {
		t.Fatalf("daily_ic = %+v", s.DailyIC)
	}
	if s.ICMean == nil || *s.ICMean != 0.65 || s.ICPositiveRate == nil || *s.ICPositiveRate != 100.0 {
		t.Fatalf("ic = %v / %v", s.ICMean, s.ICPositiveRate)
	}
	if !s.SmallSample || len(s.Notes) != 3 ||
		s.Notes[0] != "样本偏少（2 个交易日 / 7 条），只适合方向性检查，不能据此调参" {
		t.Fatalf("notes = %v", s.Notes)
	}
	if s.All.N != 7 || *s.All.AvgRet != 1.6 || *s.All.MedianRet != 1.2 ||
		*s.All.WinRate != 71.4 || *s.All.AvgMFE != 3.043 || *s.All.AvgMAE != -1.2 {
		t.Fatalf("all = %+v", s.All)
	}
	if s.Candidates.N != 4 || *s.Candidates.AvgRet != 2.6 || *s.Candidates.MedianRet != 2.9 ||
		*s.Candidates.WinRate != 75.0 || *s.Candidates.AvgMFE != 4.025 || *s.Candidates.AvgMAE != -0.9 {
		t.Fatalf("candidates = %+v", s.Candidates)
	}
	if len(s.Groups) != 4 {
		t.Fatalf("groups = %v", s.Groups)
	}
	if g := s.Groups["5"]; g.N != 2 || *g.AvgRet != 1.0 || *g.WinRate != 100.0 {
		t.Fatalf("group 5 = %+v", g)
	}
	if g := s.Groups["6"]; g.N != 2 || *g.AvgRet != -0.85 || *g.WinRate != 0.0 {
		t.Fatalf("group 6 = %+v", g)
	}
	if g := s.Groups["7"]; g.N != 2 || *g.AvgRet != 2.9 || *g.AvgMFE != 4.2 {
		t.Fatalf("group 7 = %+v", g)
	}
	if g := s.Groups["8"]; g.N != 1 || *g.AvgRet != 5.1 {
		t.Fatalf("group 8 = %+v", g)
	}
}

func seedValidationDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	codes := []string{"000001", "000002", "000003"}
	// 生成日期：20251201 起连续 25 天（历史特征），再补 T 日 20260106 与 T+1 日 20260107。
	dates := make([]string, 0, 27)
	base, err := timeutil.ParseDate("20251201")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		dates = append(dates, base.AddDate(0, 0, i).Format(timeutil.DateLayout))
	}
	dates = append(dates, "20260106", "20260107")
	for ci, code := range codes {
		for j, d := range dates {
			closePx := 10.0 + float64(ci)*0.1 + float64(j)*0.01
			if d == "20260106" {
				closePx = 10.5 + float64(ci)*0.1
			}
			if d == "20260107" {
				closePx = 10.8 + float64(ci)*0.1
			}
			if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume, amount)
				VALUES(?, ?, ?, ?, ?, ?, 1000, 1000000)`,
				code, d, closePx*0.99, closePx*1.02, closePx*0.98, closePx); err != nil {
				t.Fatalf("seed kline: %v", err)
			}
		}
	}
	if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES('20260107', 1)`); err != nil {
		t.Fatal(err)
	}
	for ci, code := range codes {
		if _, err := db.Exec(`INSERT INTO call_auction_snapshot
			(date, code, name, price, pre_close, gap_pct, vol, amount, float_mv, free_float_mv, captured_at)
			VALUES('20260105', ?, ?, ?, 10, ?, ?, 1e8, 1e10, 5e9, '2026-01-05 09:26:00')`,
			code, "测试"+code[5:], 10.0+float64(ci)*0.1, 1.0+float64(ci), 1000.0*float64(ci+1)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO call_auction_snapshot
			(date, code, name, price, pre_close, gap_pct, vol, amount, float_mv, free_float_mv, captured_at)
			VALUES('20260106', ?, ?, ?, 10, ?, ?, 3e7, 1e10, 5e9, '2026-01-06 09:26:00')`,
			code, "测试"+code[5:], 10.2+float64(ci)*0.1, 2.0+float64(ci), 1200.0*float64(ci+1)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO stock_industry(code, industry, updated_at) VALUES(?, '银行', '2026-01-01')`, code); err != nil {
			t.Fatal(err)
		}
		// 历史验证股票池：默认三只股票在最新快照日都有涨停记录。
		if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES('20260106', ?, ?)`,
			code, "测试"+code[5:]); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestValidationEndToEnd(t *testing.T) {
	db := seedValidationDB(t)
	svc := NewService(store.New(db))
	res, err := svc.Validation(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Dates) != 1 || res.Dates[0] != "20260106" {
		t.Fatalf("dates = %v", res.Dates)
	}
	if res.Method.Entry != "T 收盘" || res.Method.Exit != "T+1 收盘" ||
		res.Method.CostRoundtripPct != 0.302 || len(res.Method.Assumptions) != 3 {
		t.Fatalf("method = %+v", res.Method)
	}
	if res.SnapshotsTotal != 3 || res.Excluded["snapshot_rows"] != 3 {
		t.Fatalf("snapshots_total = %d excluded = %v", res.SnapshotsTotal, res.Excluded)
	}
	if res.Excluded["used"] != 3 {
		t.Fatalf("excluded = %v", res.Excluded)
	}
	if len(res.UsedDates) != 1 || res.UsedDates[0] != "20260106" {
		t.Fatalf("used_dates = %v", res.UsedDates)
	}
	if res.Samples != 3 || res.Days != 1 || len(res.DailyIC) != 1 {
		t.Fatalf("summary days=%d samples=%d daily_ic=%v", res.Days, res.Samples, res.DailyIC)
	}
	if !res.SmallSample || res.ICMean == nil {
		t.Fatalf("small=%v ic_mean=%v", res.SmallSample, res.ICMean)
	}
}

func TestValidationOnlyRecentLimitUpStocks(t *testing.T) {
	db := seedValidationDB(t)
	ctx := context.Background()
	// 只保留最近 30 个自然日（20251208..20260106）内有涨停的 000001；
	// 000002 的涨停在窗口外，000003 没有涨停记录，都不应参与验证。
	if _, err := db.Exec(`DELETE FROM limit_up_pool`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES
		('20260106', '000001', '窗口内'),
		('20251207', '000002', '窗口外')`); err != nil {
		t.Fatal(err)
	}
	res, err := NewService(store.New(db)).Validation(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.SnapshotsTotal != 1 || res.Excluded["snapshot_rows"] != 1 || res.Excluded["used"] != 1 {
		t.Fatalf("validation universe not filtered: snapshots=%d excluded=%v", res.SnapshotsTotal, res.Excluded)
	}
	if res.Samples != 1 || len(res.UsedDates) != 1 || res.UsedDates[0] != "20260106" {
		t.Fatalf("result = samples:%d used_dates:%v", res.Samples, res.UsedDates)
	}
}

func TestValidationLimitUpLookbackBoundary(t *testing.T) {
	db := seedValidationDB(t)
	ctx := context.Background()
	// 20260106 往前推 29 天 = 20251208，边界日应包含；20251207 不包含。
	if _, err := db.Exec(`DELETE FROM limit_up_pool`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name) VALUES
		('20251208', '000001', '边界内'),
		('20251207', '000002', '边界外')`); err != nil {
		t.Fatal(err)
	}
	res, err := NewService(store.New(db)).Validation(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.Excluded["used"] != 1 || res.Excluded["snapshot_rows"] != 1 {
		t.Fatalf("boundary filter wrong: %v", res.Excluded)
	}
}

func TestValidationEmpty(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	svc := NewService(store.New(db))
	res, err := svc.Validation(context.Background(), 120)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Dates) != 0 || len(res.UsedDates) != 0 || res.SnapshotsTotal != 0 ||
		len(res.Excluded) != 0 || res.Days != 0 || res.Samples != 0 ||
		res.From != nil || res.To != nil || len(res.DailyIC) != 0 ||
		res.ICMean != nil || res.ICPositiveRate != nil || !res.SmallSample {
		t.Fatalf("res = %+v", res)
	}
	if len(res.Notes) != 3 {
		t.Fatalf("notes = %v", res.Notes)
	}
}

func TestValidationUsesAdjustedReturn(t *testing.T) {
	db := seedValidationDB(t)
	ctx := context.Background()
	// T+1（20260107）000001 每 10 股转增 10 股，原始价减半。
	if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, songzhuangu, qfq_mul, qfq_add, source)
		VALUES('000001', '20260107', 10, 0.5, 0, 'test')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE daily_kline SET open=open/2, high=high/2, low=low/2, close=close/2
		WHERE code='000001' AND date='20260107'`); err != nil {
		t.Fatal(err)
	}
	res, err := NewService(store.New(db)).Validation(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.All.AvgRet == nil || res.All.MedianRet == nil {
		t.Fatalf("all = %+v", res.All)
	}
	// 000001 复权后毛收益 2.857%，另外两只约 2.83% / 2.80%，扣 0.302% 成本后平均 2.528%。
	if math.Abs(*res.All.AvgRet-2.528) > 0.002 || math.Abs(*res.All.MedianRet-2.528) > 0.002 {
		t.Fatalf("avg=%.3f median=%.3f all=%+v excluded=%v", *res.All.AvgRet, *res.All.MedianRet, res.All, res.Excluded)
	}
	if res.Excluded["used"] != 3 || res.Excluded["limit_down_locked_t1"] != 0 {
		t.Fatalf("excluded = %v", res.Excluded)
	}
}

func TestValidationPersistAndRead(t *testing.T) {
	db := seedValidationDB(t)
	svc := NewService(store.New(db))
	ctx := context.Background()

	if _, err := svc.ValidationCached(ctx, 120); !errors.Is(err, ErrValidationNotReady) {
		t.Fatalf("err = %v, want ErrValidationNotReady", err)
	}
	fixed := time.Date(2026, 1, 7, 17, 35, 0, 0, timeutil.CN)
	svc.now = func() time.Time { return fixed }
	computed, err := svc.ComputeAndSaveValidation(ctx, 120)
	if err != nil {
		t.Fatal(err)
	}
	if computed.GeneratedAt != "2026-01-07T17:35:00+08:00" || computed.MaxDates != 120 {
		t.Fatalf("generated_at=%q max_dates=%d", computed.GeneratedAt, computed.MaxDates)
	}
	got, err := svc.ValidationCached(ctx, 120)
	if err != nil {
		t.Fatal(err)
	}
	if got.GeneratedAt != computed.GeneratedAt || got.MaxDates != 120 ||
		got.Days != computed.Days || got.Samples != computed.Samples ||
		len(got.Dates) != len(computed.Dates) {
		t.Fatalf("cached = %+v", got)
	}

	// 不同 max_dates 分开持久化，未生成的粒度仍返回尚未就绪。
	if _, err := svc.ValidationCached(ctx, 1); !errors.Is(err, ErrValidationNotReady) {
		t.Fatalf("err = %v, want ErrValidationNotReady", err)
	}
	if _, err := svc.ComputeAndSaveValidation(ctx, 1); err != nil {
		t.Fatal(err)
	}
	one, err := svc.ValidationCached(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if one.MaxDates != 1 || len(one.Dates) != 1 || one.Dates[0] != "20260106" {
		t.Fatalf("one = %+v", one)
	}
}

func TestValidationCancelledContext(t *testing.T) {
	db := seedValidationDB(t)
	svc := NewService(store.New(db))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.ComputeAndSaveValidation(ctx, 120); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if _, err := svc.ValidationCached(context.Background(), 120); !errors.Is(err, ErrValidationNotReady) {
		t.Fatalf("取消后不应写入结果: %v", err)
	}
}
