package wencai

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	libwencai "github.com/fireinrain/wencai-go/wencai"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newWencaiStore(t *testing.T) (*store.Store, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return store.New(db), db
}

func execSQL(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func stockRows() []map[string]any {
	return []map[string]any{
		{"股票代码": "605555.SH", "股票简称": "德昌股份", "最新价": "32.50", "最新涨跌幅": "10.02%"},
		{"股票代码": "000001.SZ", "股票简称": "平安银行", "最新价": 12.0, "最新涨跌幅": -2.5},
		{"code": "605555", "股票简称": "重复代码"},
		{"股票代码": "无代码", "股票简称": "应跳过"},
	}
}

func TestFavoritesCRUDGlobal(t *testing.T) {
	st, _ := newWencaiStore(t)
	q := &fakeQuerier{}
	svc := NewService(q, nil).WithStore(st)
	ctx := context.Background()

	// 归一化后收藏
	fav, err := svc.AddFavorite(ctx, FavoriteInput{Question: "  今日涨停，  非ST ", QueryType: "stock"})
	if err != nil {
		t.Fatalf("add favorite: %v", err)
	}
	if fav.Question != "今日涨停， 非ST" || fav.QueryType != "stock" || fav.ID == 0 {
		t.Fatalf("favorite = %+v", fav)
	}
	// 同问句幂等
	dup, err := svc.AddFavorite(ctx, FavoriteInput{Question: "今日涨停， 非ST"})
	if err != nil || dup.ID != fav.ID {
		t.Fatalf("dup = %+v err = %v", dup, err)
	}
	// 校验错误不写库
	if _, err := svc.AddFavorite(ctx, FavoriteInput{Question: "  "}); err == nil {
		t.Fatal("expected validation error")
	}

	list, err := svc.ListFavorites(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v err = %v", list, err)
	}
	// 收藏为全局共享：不区分用户，任何登录用户看到同一份列表
	if all, _ := svc.ListFavorites(ctx); len(all) != 1 || all[0].ID != fav.ID {
		t.Fatalf("global favorites = %+v", all)
	}
	if err := svc.DeleteFavorite(ctx, fav.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := svc.DeleteFavorite(ctx, fav.ID); err == nil {
		t.Fatal("expected not found after delete")
	}
	if q.calls != 0 {
		t.Fatalf("favorites should not call upstream, calls = %d", q.calls)
	}
}

func TestCreateSubscriptionRejectsTooLargeAndNonStock(t *testing.T) {
	st, _ := newWencaiStore(t)
	q := &fakeQuerier{}
	svc := NewService(q, nil).WithStore(st)
	ctx := context.Background()

	// 非 A 股问句不允许订阅
	if _, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日上涨的指数", QueryType: "zhishu"}); err == nil {
		t.Fatal("expected non-stock validation error")
	}

	// 结果集过大：3053 只 > 100，应拒绝并给出明确提示
	q.res = &libwencai.Result{RowCount: 3053, Rows: []map[string]any{{"股票代码": "000001.SZ"}}}
	_, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "非ST"})
	if err == nil {
		t.Fatal("expected too-large error")
	}
	ae, ok := apperr.As(err)
	if !ok || ae.Status != http.StatusUnprocessableEntity {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(ae.Message, "3053") || !strings.Contains(ae.Message, "不适合作为策略订阅") {
		t.Fatalf("message = %q", ae.Message)
	}
	// 不应落库
	if list, _ := svc.ListSubscriptions(ctx); len(list) != 0 {
		t.Fatalf("too-large subscription must not be saved, got %+v", list)
	}

	// 结果集适中：创建成功并自动命名
	q.res = &libwencai.Result{RowCount: 2, Rows: stockRows()[:2]}
	res, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "  今日涨停，非ST  ", Name: ""})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if res.Item.ID == 0 || res.Item.Name != "今日涨停，非ST" || !res.Item.Enabled || res.Item.QueryType != "stock" {
		t.Fatalf("item = %+v", res.Item)
	}
	if res.Warning != "" {
		t.Fatalf("unexpected warning: %q", res.Warning)
	}
	// 重复订阅同一问句
	_, err = svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日涨停，非ST"})
	if ae, ok := apperr.As(err); !ok || ae.Status != http.StatusConflict {
		t.Fatalf("duplicate err = %v", err)
	}
	// 订阅为全局共享：任何账号再次创建同一问句都应冲突
	if _, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日涨停，非ST"}); err == nil {
		t.Fatal("expected global duplicate subscription conflict")
	}
}

func TestSubscriptionCreateProbeFailurePolicies(t *testing.T) {
	st, _ := newWencaiStore(t)
	q := &fakeQuerier{}
	svc := NewService(q, nil).WithStore(st)
	ctx := context.Background()

	// 暂态错误（上游 502）：仍保存订阅，并返回 warning 提示稍后校验
	q.err = errors.New("boom")
	q.res = nil
	res, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "主力资金净流入前20名"})
	if err != nil {
		t.Fatalf("transient probe should still create: %v", err)
	}
	if res.Warning == "" || !strings.Contains(res.Warning, "暂时无法确认") {
		t.Fatalf("warning = %q", res.Warning)
	}

	// 上游业务错误（422）：拒绝创建
	q.err = &libwencai.BusinessError{Message: "无法理解该问句"}
	if _, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "火星人今天来了吗"}); err == nil {
		t.Fatal("expected business error on probe")
	}
}

func TestRunSubscriptionNowStoresPicksAndPerformance(t *testing.T) {
	st, db := newWencaiStore(t)
	execSQL(t, db, `INSERT INTO trade_calendar (cal_date, is_open) VALUES ('20261225', 1), ('20261226', 0), ('20261227', 0), ('20261228', 1)`)
	q := &fakeQuerier{}
	svc := NewService(q, nil).WithStore(st)
	fixed := time.Date(2026, 12, 25, 15, 45, 0, 0, timeutil.CN)
	svc.now = func() time.Time { return fixed }
	ctx := context.Background()

	q.res = &libwencai.Result{RowCount: 2, Rows: stockRows()[:2]}
	created, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日涨停，非ST", Name: "涨停复盘"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	subID := created.Item.ID
	fixed = time.Date(2026, 12, 25, 15, 45, 0, 0, timeutil.CN)
	svc.now = func() time.Time { return fixed }

	run, err := svc.RunSubscriptionNow(ctx, subID)
	if err != nil {
		t.Fatalf("run now: %v", err)
	}
	if run.Status != RunStatusSuccess || run.PickedCount != 2 || run.TradeDate != "20261225" || run.RowCount != 2 {
		t.Fatalf("run = %+v", run)
	}
	// 清理重复行：picksFromRows 应按代码去重并忽略无代码行
	if run.PickedCount != 2 {
		t.Fatalf("picked = %d", run.PickedCount)
	}

	// 写入后续日线：605555 涨到 35.75（+10%），000001 跌到 10.8（-10%）
	execSQL(t, db, `INSERT INTO daily_kline (code, date, close) VALUES ('605555', '20261225', 32.5), ('605555', '20261226', 35.75), ('000001', '20261225', 12.0), ('000001', '20261226', 10.8)`)

	detail, err := svc.SubscriptionDetail(ctx, subID)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if len(detail.Runs) != 1 || detail.Runs[0].Stats.PricedCount != 2 {
		t.Fatalf("detail = %+v", detail)
	}
	st0 := detail.Runs[0].Stats
	if st0.AvgReturn == nil || *st0.AvgReturn != 0 || st0.WinRate == nil || *st0.WinRate != 50 ||
		st0.BestReturn == nil || *st0.BestReturn != 10 || st0.WorstReturn == nil || *st0.WorstReturn != -10 {
		t.Fatalf("run stats = %+v", st0)
	}
	if detail.Stats.Runs != 1 || detail.Stats.PickCount != 2 || detail.Stats.PricedCount != 2 || detail.Stats.AvgReturn == nil || *detail.Stats.AvgReturn != 0 {
		t.Fatalf("overall stats = %+v", detail.Stats)
	}

	runDetail, err := svc.SubscriptionRunDetail(ctx, subID, run.ID)
	if err != nil {
		t.Fatalf("run detail: %v", err)
	}
	if len(runDetail.Picks) != 2 {
		t.Fatalf("picks = %+v", runDetail.Picks)
	}
	byCode := map[string]Pick{}
	for _, p := range runDetail.Picks {
		byCode[p.Code] = p
	}
	p1 := byCode["605555"]
	if p1.Name != "德昌股份" || p1.PickPrice == nil || *p1.PickPrice != 32.5 || p1.ChangePct == nil || *p1.ChangePct != 10.02 ||
		p1.LatestPrice == nil || *p1.LatestPrice != 35.75 || p1.LatestDate != "20261226" || p1.ReturnPct == nil || *p1.ReturnPct != 10 {
		t.Fatalf("pick 605555 = %+v", p1)
	}
	p2 := byCode["000001"]
	if p2.ReturnPct == nil || *p2.ReturnPct != -10 {
		t.Fatalf("pick 000001 = %+v", p2)
	}

	// 订阅为全局共享：不带用户维度也可查看详情
	if _, err := svc.SubscriptionDetail(ctx, subID); err != nil {
		t.Fatalf("global subscription detail: %v", err)
	}
}

func TestManualRunUsesPreviousTradingDayOnWeekendAndNoKlineYet(t *testing.T) {
	st, db := newWencaiStore(t)
	// 真实交易日历只落库开市日，周末没有行：应通过最近开市日判断 20261227 为非交易日
	execSQL(t, db, `INSERT INTO trade_calendar (cal_date, is_open) VALUES ('20261225', 1), ('20261228', 1)`)
	q := &fakeQuerier{res: &libwencai.Result{RowCount: 1, Rows: stockRows()[:1]}}
	svc := NewService(q, nil).WithStore(st)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, timeutil.CN) // 周日
	svc.now = func() time.Time { return now }
	ctx := context.Background()

	created, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日涨停"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	run, err := svc.RunSubscriptionNow(ctx, created.Item.ID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if run.TradeDate != "20261225" {
		t.Fatalf("weekend manual run should use previous trading day, got %s", run.TradeDate)
	}
	// 只有入选日当天日线（没有后续日线）：至今表现计 0%（收盘价=入选价一致）
	execSQL(t, db, `INSERT INTO daily_kline (code, date, close) VALUES ('605555', '20261225', 32.5)`)
	rd, err := svc.SubscriptionRunDetail(ctx, created.Item.ID, run.ID)
	if err != nil {
		t.Fatalf("run detail: %v", err)
	}
	if len(rd.Picks) != 1 || rd.Picks[0].ReturnPct == nil || *rd.Picks[0].ReturnPct != 0 {
		t.Fatalf("picks = %+v", rd.Picks)
	}

	// 若没有任何日线：表现留空而非 0
	execSQL(t, db, `DELETE FROM daily_kline`)
	rd, err = svc.SubscriptionRunDetail(ctx, created.Item.ID, run.ID)
	if err != nil {
		t.Fatalf("run detail 2: %v", err)
	}
	if rd.Picks[0].ReturnPct != nil || rd.Picks[0].LatestPrice != nil {
		t.Fatalf("picks without kline = %+v", rd.Picks[0])
	}
}

func TestRunTooLargeAndFailedAreRecorded(t *testing.T) {
	st, db := newWencaiStore(t)
	execSQL(t, db, `INSERT INTO trade_calendar (cal_date, is_open) VALUES ('20261225', 1), ('20261228', 1)`)
	q := &fakeQuerier{}
	svc := NewService(q, nil).WithStore(st)
	now := time.Date(2026, 12, 25, 15, 50, 0, 0, timeutil.CN)
	svc.now = func() time.Time { return now }
	ctx := context.Background()

	q.res = &libwencai.Result{RowCount: 1, Rows: stockRows()[:1]}
	created, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日涨停", Name: "过大测试"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	subID := created.Item.ID

	// 运行结果集突然变大（150 > 100）：记为 too_large，不保存股票列表
	q.res = &libwencai.Result{RowCount: 150, Rows: stockRows()[:2]}
	run, err := svc.RunSubscriptionNow(ctx, subID)
	if err != nil {
		t.Fatalf("run too large should not error: %v", err)
	}
	if run.Status != RunStatusTooLarge || run.PickedCount != 0 || !strings.Contains(run.Message, "150") {
		t.Fatalf("run = %+v", run)
	}
	rd, err := svc.SubscriptionRunDetail(ctx, subID, run.ID)
	if err != nil {
		t.Fatalf("run detail: %v", err)
	}
	if len(rd.Picks) != 0 {
		t.Fatalf("too large run must not store picks: %+v", rd.Picks)
	}

	// 上游失败：返回错误并记录 failed（attempts 递增）
	q.res = nil
	q.err = errors.New("upstream down")
	if _, err := svc.RunSubscriptionNow(ctx, subID); err == nil {
		t.Fatal("expected upstream error")
	}
	runs, _ := st.ListWencaiSubscriptionRuns(ctx, subID, 10)
	if len(runs) != 1 || runs[0].Status != RunStatusFailed || runs[0].Attempts != 2 {
		t.Fatalf("failed run = %+v", runs)
	}
	fresh, _ := st.GetWencaiSubscription(ctx, subID)
	if fresh.LastStatus != RunStatusFailed || fresh.LastMessage == "" {
		t.Fatalf("subscription last status = %+v", fresh)
	}
}

func TestRunDueSubscriptionsIdempotentAndRetryPolicy(t *testing.T) {
	st, db := newWencaiStore(t)
	execSQL(t, db, `INSERT INTO trade_calendar (cal_date, is_open) VALUES ('20261225', 1), ('20261226', 0), ('20261228', 1)`)
	q := &fakeQuerier{res: &libwencai.Result{RowCount: 1, Rows: stockRows()[:1]}}
	svc := NewService(q, nil).WithStore(st)
	now := time.Date(2026, 12, 25, 15, 45, 0, 0, timeutil.CN)
	svc.now = func() time.Time { return now }
	ctx := context.Background()

	a, _ := svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日涨停", Name: "A"})
	b, _ := svc.CreateSubscription(ctx, SubscriptionInput{Question: "主力资金净流入前20名", Name: "B"})
	paused := false
	if _, err := svc.UpdateSubscription(ctx, b.Item.ID, SubscriptionUpdate{Enabled: &paused}); err != nil {
		t.Fatalf("pause: %v", err)
	}
	callsBefore := q.calls // 创建订阅的 probe 调用 2 次

	// 非交易日（周六）不运行
	if err := svc.RunDueSubscriptions(ctx, time.Date(2026, 12, 26, 16, 0, 0, 0, timeutil.CN)); err != nil {
		t.Fatalf("nontrading run: %v", err)
	}
	if q.calls != callsBefore {
		t.Fatalf("nontrading day should not call upstream, calls = %d", q.calls)
	}

	// 交易日：只运行启用中的 A；B 已暂停
	if err := svc.RunDueSubscriptions(ctx, now); err != nil {
		t.Fatalf("due run: %v", err)
	}
	if q.calls != callsBefore+1 {
		t.Fatalf("calls after due = %d, want %d", q.calls, callsBefore+1)
	}
	runsA, _ := st.ListWencaiSubscriptionRuns(ctx, a.Item.ID, 10)
	if len(runsA) != 1 || runsA[0].Status != RunStatusSuccess {
		t.Fatalf("runs A = %+v", runsA)
	}
	if runsB, _ := st.ListWencaiSubscriptionRuns(ctx, b.Item.ID, 10); len(runsB) != 0 {
		t.Fatalf("paused B should not run: %+v", runsB)
	}

	// 再次调用：当天已成功，不重复调用上游
	if err := svc.RunDueSubscriptions(ctx, now.Add(5*time.Minute)); err != nil {
		t.Fatalf("second due run: %v", err)
	}
	if q.calls != callsBefore+1 {
		t.Fatalf("successful run should be skipped, calls = %d", q.calls)
	}

	// 失败重试：新订阅 C，先让 probe 成功，再让运行失败
	q.err = nil
	q.res = &libwencai.Result{RowCount: 1, Rows: stockRows()[:1]}
	c, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "连续3日放量上涨", Name: "C"})
	if err != nil {
		t.Fatalf("create C: %v", err)
	}
	q.res = nil
	q.err = errors.New("upstream down")
	callsAtC := q.calls

	tFail := now.Add(10 * time.Minute)
	svc.now = func() time.Time { return tFail }
	if err := svc.RunDueSubscriptions(ctx, tFail); err == nil {
		t.Fatal("expected due run to report failure")
	}
	if q.calls != callsAtC+1 {
		t.Fatalf("C should be attempted once, calls = %d", q.calls)
	}
	runsC, _ := st.ListWencaiSubscriptionRuns(ctx, c.Item.ID, 10)
	if len(runsC) != 1 || runsC[0].Status != RunStatusFailed || runsC[0].Attempts != 1 {
		t.Fatalf("runs C after first failure = %+v", runsC)
	}

	// 间隔不足 15 分钟：不重试
	if err := svc.RunDueSubscriptions(ctx, tFail.Add(5*time.Minute)); err != nil {
		t.Fatalf("too-early retry: %v", err)
	}
	if q.calls != callsAtC+1 {
		t.Fatalf("retry too early, calls = %d", q.calls)
	}

	// 超过 15 分钟后重试第 2、3 次
	t1 := tFail.Add(16 * time.Minute)
	svc.now = func() time.Time { return t1 }
	if err := svc.RunDueSubscriptions(ctx, t1); err == nil {
		t.Fatal("expected retry failure")
	}
	t2 := t1.Add(16 * time.Minute)
	svc.now = func() time.Time { return t2 }
	if err := svc.RunDueSubscriptions(ctx, t2); err == nil {
		t.Fatal("expected third failure")
	}
	runsC, _ = st.ListWencaiSubscriptionRuns(ctx, c.Item.ID, 10)
	if runsC[0].Attempts != RunRetryLimit || q.calls != callsAtC+3 {
		t.Fatalf("attempts = %d calls = %d", runsC[0].Attempts, q.calls)
	}
	// 达到 3 次后当天不再尝试
	svc.now = func() time.Time { return t2.Add(time.Hour) }
	if err := svc.RunDueSubscriptions(ctx, t2.Add(time.Hour)); err != nil {
		t.Fatalf("after retry limit: %v", err)
	}
	if q.calls != callsAtC+3 {
		t.Fatalf("should stop after %d attempts, calls = %d", RunRetryLimit, q.calls)
	}
}

func TestPicksFromRowsDedupAndParsing(t *testing.T) {
	picks := picksFromRows(stockRows())
	if len(picks) != 2 {
		t.Fatalf("picks = %+v", picks)
	}
	if picks[0].Code != "605555" || picks[0].Name != "德昌股份" || picks[0].PickPrice == nil || *picks[0].PickPrice != 32.5 ||
		picks[0].ChangePct == nil || *picks[0].ChangePct != 10.02 {
		t.Fatalf("pick0 = %+v", picks[0])
	}
	if picks[1].Code != "000001" || picks[1].PickPrice == nil || *picks[1].PickPrice != 12 || picks[1].ChangePct == nil || *picks[1].ChangePct != -2.5 {
		t.Fatalf("pick1 = %+v", picks[1])
	}
}

func TestSubscriptionPerformanceUsesAdjustedReturn(t *testing.T) {
	st, db := newWencaiStore(t)
	execSQL(t, db, `INSERT INTO trade_calendar (cal_date, is_open) VALUES ('20261225', 1), ('20261228', 1)`)
	q := &fakeQuerier{res: &libwencai.Result{RowCount: 1, Rows: []map[string]any{
		{"股票代码": "605555.SH", "股票简称": "德昌股份", "最新价": "27.11", "最新涨跌幅": 0},
	}}}
	svc := NewService(q, nil).WithStore(st)
	now := time.Date(2026, 12, 25, 15, 45, 0, 0, timeutil.CN)
	svc.now = func() time.Time { return now }
	ctx := context.Background()

	created, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日涨停"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	run, err := svc.RunSubscriptionNow(ctx, created.Item.ID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	// 2026-12-26 除权：每 10 股转增 4.2 股；原始价 27.11 -> 19.53。
	if _, err := st.ReplaceAdjustEvents(ctx, "605555", []klineadjust.Event{{
		Code: "605555", Date: "20261226", Songzhuangu: 4.2,
	}}, "test", "2026-12-28T00:00:00+08:00"); err != nil {
		t.Fatalf("replace events: %v", err)
	}
	execSQL(t, db, `INSERT INTO daily_kline (code, date, close) VALUES ('605555', '20261225', 27.11), ('605555', '20261226', 19.53)`)

	rd, err := svc.SubscriptionRunDetail(ctx, created.Item.ID, run.ID)
	if err != nil {
		t.Fatalf("run detail: %v", err)
	}
	if len(rd.Picks) != 1 {
		t.Fatalf("picks = %+v", rd.Picks)
	}
	p := rd.Picks[0]
	if p.PickPrice == nil || *p.PickPrice != 27.11 || p.LatestPrice == nil || *p.LatestPrice != 19.53 {
		t.Fatalf("raw prices = %+v", p)
	}
	// 复权后入选价 = 27.11 / 1.42 = 19.091549，收益约 +2.2967%，而不是 -27.96%。
	want := (19.53/(27.11/1.42) - 1) * 100
	if p.ReturnPct == nil || math.Abs(*p.ReturnPct-want) > 0.001 {
		t.Fatalf("return = %v, want %.4f", p.ReturnPct, want)
	}
}

func TestRunDueSubscriptionsNewYearWithoutCalendarStillRuns(t *testing.T) {
	st, db := newWencaiStore(t)
	// 只有上一年日历：新年第一天不能被误判为非交易日。
	execSQL(t, db, `INSERT INTO trade_calendar (cal_date, is_open) VALUES ('20261231', 1)`)
	q := &fakeQuerier{res: &libwencai.Result{RowCount: 1, Rows: stockRows()[:1]}}
	svc := NewService(q, nil).WithStore(st)
	now := time.Date(2027, 1, 4, 15, 45, 0, 0, timeutil.CN)
	svc.now = func() time.Time { return now }
	ctx := context.Background()
	created, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日涨停", Name: "跨年"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	callsBefore := q.calls
	if err := svc.RunDueSubscriptions(ctx, now); err != nil {
		t.Fatalf("RunDueSubscriptions: %v", err)
	}
	if q.calls != callsBefore+1 {
		t.Fatalf("新年日历未收录时应按未知继续运行，calls=%d want %d", q.calls, callsBefore+1)
	}
	runs, err := st.ListWencaiSubscriptionRuns(ctx, created.Item.ID, 10)
	if err != nil || len(runs) != 1 || runs[0].TradeDate != "20270104" {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
}

func TestConcurrentRunSubscriptionNowSerialized(t *testing.T) {
	st, db := newWencaiStore(t)
	execSQL(t, db, `INSERT INTO trade_calendar (cal_date, is_open) VALUES ('20261225', 1), ('20261228', 1)`)
	q := &fakeQuerier{}
	svc := NewService(q, nil).WithStore(st)
	now := time.Date(2026, 12, 25, 15, 45, 0, 0, timeutil.CN)
	svc.now = func() time.Time { return now }
	ctx := context.Background()
	q.res = &libwencai.Result{RowCount: 1, Rows: stockRows()[:1]}
	created, err := svc.CreateSubscription(ctx, SubscriptionInput{Question: "今日涨停", Name: "并发"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for n := 0; n < 2; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.RunSubscriptionNow(ctx, created.Item.ID)
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("并发手动运行不应出现唯一键冲突或覆盖错误: %v", err)
		}
	}
	runs, err := st.ListWencaiSubscriptionRuns(ctx, created.Item.ID, 10)
	if err != nil || len(runs) != 1 || runs[0].Status != RunStatusSuccess {
		t.Fatalf("同一天应只有 1 条运行记录: %+v, %v", runs, err)
	}
	picks, err := st.ListWencaiSubscriptionPicks(ctx, runs[0].ID)
	if err != nil || len(picks) != 1 {
		t.Fatalf("picks = %+v, err = %v", picks, err)
	}
}
