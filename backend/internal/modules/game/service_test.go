package game

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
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
	for i := 1; i <= 10; i++ {
		date := "2026" + "01" + twoDigit(i)
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume) VALUES('600000', ?, ?, ?, ?, ?, 1000)`,
			date, 9.0+float64(i), 9.5+float64(i), 8.5+float64(i), 9.0+float64(i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO stock_list(code, name) VALUES('600000','浦发银行')`); err != nil {
		t.Fatal(err)
	}
	return NewService(store.New(db)), db
}

func twoDigit(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}

func TestNewHidesCode(t *testing.T) {
	svc, _ := newTestService(t)
	got, err := svc.New(context.Background(), NewInput{Code: "600000", Days: 6, WarmStart: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got["shown_code"] != hidden || got["shown_name"] != hidden {
		t.Fatalf("双盲应隐藏代码/名称: %v / %v", got["shown_code"], got["shown_name"])
	}
	if sess := got["session"].(map[string]any); sess["code"] != hidden || sess["name"] != hidden {
		t.Fatalf("双盲期间 session 也不应泄露真实代码/名称: %v / %v", sess["code"], sess["name"])
	}
	if got["bar_count"] != 2 || got["visible"] != 2 {
		t.Fatalf("bars = %v visible = %v", got["bar_count"], got["visible"])
	}
	if got["status"] != "active" {
		t.Fatalf("status = %v", got["status"])
	}

	// 关闭双盲后显示真实代码。
	blind := false
	got2, err := svc.New(context.Background(), NewInput{Code: "600000", Days: 6, WarmStart: 1, Blind: &blind})
	if err != nil {
		t.Fatal(err)
	}
	if got2["shown_code"] != "600000" || got2["shown_name"] != "浦发银行" {
		t.Fatalf("shown = %v / %v", got2["shown_code"], got2["shown_name"])
	}
}

func TestNewValidation(t *testing.T) {
	svc, db := newTestService(t)
	// 随机选股要求至少 20 根日线。
	for i := 11; i <= 20; i++ {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume)
			VALUES('600000', ?, 20, 21, 19, 20, 1000)`, "202601"+twoDigit(i)); err != nil {
			t.Fatal(err)
		}
	}
	// 未注入分时源。
	if _, err := svc.New(context.Background(), NewInput{Code: "600000", Mode: "intraday"}); err == nil {
		t.Fatal("分时应报错")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 502 {
		t.Fatalf("err = %v", err)
	}
	// 缺 code → 随机选股（测试库只有 600000，且有本地日线）。
	blindFalse := false
	snap, err := svc.New(context.Background(), NewInput{Days: 8, WarmStart: 2, Blind: &blindFalse})
	if err != nil {
		t.Fatalf("随机选股: %v", err)
	}
	if dbvalOf(snap["session"], "code") != "600000" {
		t.Fatalf("随机选到 %v", dbvalOf(snap["session"], "code"))
	}
	if _, err := svc.New(context.Background(), NewInput{Code: "999999"}); err == nil {
		t.Fatal("无本地日线应 400")
	}
}

func TestNewIntraday(t *testing.T) {
	svc, _ := newTestService(t)
	price := 10.5
	svc.WithIntradayFetcher(func(context.Context, string) (marketdata.IntradayTrend, error) {
		pts := make([]marketdata.IntradayPoint, 0, 6)
		for i := 0; i < 6; i++ {
			p := price + float64(i)*0.1
			pts = append(pts, marketdata.IntradayPoint{
				Time: fmt.Sprintf("09:%02d", 30+i), Open: &p, High: &p, Low: &p,
				Price: &p, Volume: &p, Amount: &p,
			})
		}
		return marketdata.IntradayTrend{Date: "20260106", Points: pts}, nil
	})

	snap, err := svc.New(context.Background(), NewInput{Code: "600000", Mode: "intraday", WarmStart: 2})
	if err != nil {
		t.Fatal(err)
	}
	sess := snap["session"].(map[string]any)
	if sess["mode"] != "intraday" {
		t.Fatalf("mode = %v", sess["mode"])
	}
	if snap["bar_count"] != 2 {
		t.Fatalf("bar_count = %v", snap["bar_count"])
	}
	if sess["start_date"] != "20260106" || sess["end_date"] != "20260106" {
		t.Fatalf("range = %v~%v", sess["start_date"], sess["end_date"])
	}
}

func TestVerdictAction(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	snap, err := svc.New(ctx, NewInput{Code: "600000", Days: 8, WarmStart: 2})
	if err != nil {
		t.Fatal(err)
	}
	sid := asI64(dbvalOf(snap["session"], "id"))

	up := "up"
	got, err := svc.Action(ctx, sid, ActionInput{Action: "predict", Predict: &up})
	if err != nil {
		t.Fatal(err)
	}
	steps := got["steps"].([]map[string]any)
	if len(steps) != 2 { // init + predict
		t.Fatalf("steps = %d", len(steps))
	}
	last := steps[len(steps)-1]
	if last["action"] != "predict" || last["hit"] != int64(1) {
		t.Fatalf("step = %v（收盘递增应命中 up）", last)
	}
	if dbvalOf(got["session"], "day_index") != int64(3) {
		t.Fatalf("day_index = %v", dbvalOf(got["session"], "day_index"))
	}
}

func TestTradeActionAndFinish(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	snap, err := svc.New(ctx, NewInput{Code: "600000", Days: 10, WarmStart: 1, Style: "trade", Capital: 100000})
	if err != nil {
		t.Fatal(err)
	}
	sid := asI64(dbvalOf(snap["session"], "id"))

	buy := "buy"
	got, err := svc.Action(ctx, sid, ActionInput{Action: "trade", Trade: &buy})
	if err != nil {
		t.Fatal(err)
	}
	sess := got["session"].(map[string]any)
	if dbvalOf(sess, "position") != int64(9000) {
		t.Fatalf("position = %v", sess["position"])
	}
	if dbvalOf(sess, "cash").(float64) >= 100000 {
		t.Fatalf("cash = %v", sess["cash"])
	}

	sell := "sell"
	got, err = svc.Action(ctx, sid, ActionInput{Action: "trade", Trade: &sell})
	if err != nil {
		t.Fatal(err)
	}
	if dbvalOf(got["session"], "position") != int64(0) {
		t.Fatalf("position = %v", got["session"])
	}
	trades := got["trades"].([]map[string]any)
	if len(trades) != 1 {
		t.Fatalf("trades = %d", len(trades))
	}

	fin := "finish"
	got, err = svc.Action(ctx, sid, ActionInput{Action: fin})
	if err != nil {
		t.Fatal(err)
	}
	sess = got["session"].(map[string]any)
	if sess["status"] != "finished" || sess["metrics_json"] == "" {
		t.Fatalf("session = %v", sess)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM game_session WHERE status='finished'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("finished = %d, %v", n, err)
	}
}

func TestHistoryDetailRemove(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	s1, _ := svc.New(ctx, NewInput{Code: "600000", Days: 6, WarmStart: 1})
	s2, _ := svc.New(ctx, NewInput{Code: "600000", Days: 6, WarmStart: 1})
	id1 := asI64(dbvalOf(s1["session"], "id"))
	id2 := asI64(dbvalOf(s2["session"], "id"))

	items, total, pages, err := svc.History(ctx, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || pages != 1 || len(items) != 2 {
		t.Fatalf("history = %d/%d/%d", len(items), total, pages)
	}

	if _, err := svc.Detail(ctx, id1); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Detail(ctx, 9999); err == nil {
		t.Fatal("不存在应 404")
	}

	n, err := svc.Remove(ctx, id2)
	if err != nil || n != 1 {
		t.Fatalf("remove = %d, %v", n, err)
	}
	if _, err := svc.Detail(ctx, id2); err == nil {
		t.Fatal("删除后应 404")
	}
}

// dbvalOf 读取 map 字段并做数值断言（测试内小工具）。
func dbvalOf(v any, key string) any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return m[key]
}

func asI64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	default:
		return 0
	}
}

func TestEarlyFinishUsesVisibleBarAndPersistsPosition(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	snap, err := svc.New(ctx, NewInput{Code: "600000", Days: 10, WarmStart: 2, Style: "trade", Capital: 100000})
	if err != nil {
		t.Fatal(err)
	}
	sid := asI64(dbvalOf(snap["session"], "id"))
	buy := "buy"
	snap, err = svc.Action(ctx, sid, ActionInput{Action: "trade", Trade: &buy})
	if err != nil {
		t.Fatal(err)
	}
	// 当前已展示 3 根（day_index=3），提前结束应只在第 3 根（20260103, close=12）卖出；
	// 不能用最后一根（20260110, close=19）结算。
	fin := "finish"
	snap, err = svc.Action(ctx, sid, ActionInput{Action: fin})
	if err != nil {
		t.Fatal(err)
	}
	trades := snap["trades"].([]map[string]any)
	if len(trades) != 1 {
		t.Fatalf("trades = %v", trades)
	}
	if trades[0]["sell_date"] != "20260103" || trades[0]["sell_price"] != 12.0 {
		t.Fatalf("提前结束应按当前可见日结算: %v", trades[0])
	}
	sess := snap["session"].(map[string]any)
	if sess["status"] != "finished" || sess["position"] != int64(0) || sess["cost_basis"] != 0.0 {
		t.Fatalf("结算后 session 应持久化已平仓状态: %v", sess)
	}
	var pos int
	var cash, cost float64
	if err := db.QueryRow(`SELECT position, cash, cost_basis FROM game_session WHERE id = ?`, sid).Scan(&pos, &cash, &cost); err != nil {
		t.Fatal(err)
	}
	if pos != 0 || cost != 0 || cash != sess["cash"].(float64) {
		t.Fatalf("数据库中的结算状态不一致: pos=%d cash=%v cost=%v session=%v", pos, cash, cost, sess)
	}
	stats := snap["stats"].(map[string]any)
	if stats["bench_ret_pct"] != 0.0 {
		t.Fatalf("提前结束基准收益只能算到可见日（当日买入当日结算应为 0）: %v", stats["bench_ret_pct"])
	}
}

func TestConcurrentActionsAdvanceOnceEach(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	snap, err := svc.New(ctx, NewInput{Code: "600000", Days: 20, WarmStart: 1, Style: "verdict"})
	if err != nil {
		t.Fatal(err)
	}
	sid := asI64(dbvalOf(snap["session"], "id"))
	up := "up"
	start := make(chan struct{})
	var wg sync.WaitGroup
	for n := 0; n < 5; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := svc.Action(ctx, sid, ActionInput{Action: "predict", Predict: &up}); err != nil {
				t.Errorf("并发 Action 失败: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	snap, err = svc.Detail(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	sess := snap["session"].(map[string]any)
	if sess["day_index"] != int64(6) {
		t.Fatalf("并发 5 次 action 后 day_index 应为 1+5=6，实际 %v", sess["day_index"])
	}
	if steps := snap["steps"].([]map[string]any); len(steps) != 6 {
		t.Fatalf("应有 init + 5 个决策步骤，实际 %d", len(steps))
	}
}
