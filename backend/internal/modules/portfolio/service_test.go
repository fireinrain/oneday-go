package portfolio

import (
	"context"
	"database/sql"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func f(v float64) *float64 { return &v }
func i(v int) *int         { return &v }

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
	return NewService(store.New(db), func(context.Context, string) string { return "" }, nil), db
}

func seedKline(t *testing.T, db *sql.DB, code, date string, close float64) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES(?, ?, ?)`, code, date, close); err != nil {
		t.Fatalf("seed kline: %v", err)
	}
}

func TestTradeFee(t *testing.T) {
	cases := []struct {
		side, kind string
		amount     float64
		want       float64
	}{
		{"buy", "stock", 1000, 0.25},
		{"sell", "stock", 1100, 0.83},
		{"sell", "fund", 1100, 0.28},
		{"sell", "stock", 2500, 1.88},
	}
	for _, tc := range cases {
		if got := tradeFee(tc.side, tc.kind, tc.amount); got != tc.want {
			t.Errorf("tradeFee(%s,%s,%v) = %v, want %v", tc.side, tc.kind, tc.amount, got, tc.want)
		}
	}
}

func TestNewAndDetail(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	snap, err := svc.New(ctx, NewInput{Name: "  测试组合  ", Capital: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := snap["id"]; !ok {
		t.Fatalf("snap = %v", snap)
	}
	p := snap["portfolio"].(map[string]any)
	if p["name"] != "测试组合" || p["cash"] != 5000.0 || p["nav"] != 5000.0 {
		t.Fatalf("portfolio = %v", p)
	}
	if p["position_count"] != 0 {
		t.Fatalf("position_count = %v", p["position_count"])
	}

	if _, err := svc.Detail(ctx, 999); err == nil {
		t.Fatal("不存在的组合应 404")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 404 {
		t.Fatalf("err = %v", err)
	}
}

func TestBuyAndSell(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	seedKline(t, db, "600000", "20260105", 10)
	seedKline(t, db, "600000", "20260106", 11)

	snap, _ := svc.New(ctx, NewInput{Capital: 10000})
	pid := snap["id"].(int64)

	// 买入 100 股 @ 20260105 收盘 10。
	snap, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(100), Date: "20260105"})
	if err != nil {
		t.Fatal(err)
	}
	p := snap["portfolio"].(map[string]any)
	if p["cash"] != 8999.75 {
		t.Fatalf("cash = %v, want 8999.75", p["cash"])
	}
	pos := snap["positions"].([]map[string]any)[0]
	if pos["shares"] != int64(100) || pos["avg_cost"] != 10.0025 {
		t.Fatalf("position = %v", pos)
	}

	// 卖出 100 股 @ 20260106 收盘 11。
	snap, err = svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "sell", Shares: i(100), Date: "20260106"})
	if err != nil {
		t.Fatal(err)
	}
	p = snap["portfolio"].(map[string]any)
	if p["cash"] != 10098.92 {
		t.Fatalf("cash = %v, want 10098.92", p["cash"])
	}
	if p["realized"] != 98.92 {
		t.Fatalf("realized = %v, want 98.92", p["realized"])
	}
	if len(snap["positions"].([]map[string]any)) != 0 {
		t.Fatal("清仓后应无持仓")
	}
	trades := snap["trades"].([]map[string]any)
	if len(trades) != 2 || trades[1]["side"] != "sell" {
		t.Fatalf("trades = %v", trades)
	}
}

func TestBuyInsufficientCash(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	seedKline(t, db, "600000", "20260105", 10)
	snap, _ := svc.New(ctx, NewInput{Capital: 1000})
	pid := snap["id"].(int64)

	_, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(100)})
	if err == nil {
		t.Fatal("现金不足应 400")
	}
}

func TestTradeValidations(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	seedKline(t, db, "600000", "20260105", 10)
	snap, _ := svc.New(ctx, NewInput{Capital: 10000})
	pid := snap["id"].(int64)

	cases := []TradeInput{
		{Code: "600000", Side: "buy", Shares: i(150)},   // 非整手
		{Code: "600000", Side: "sell", Amount: f(1000)}, // 卖出按金额
		{Code: "600000", Side: "sell", Shares: i(100)},  // 无持仓
		{Code: "abc", Side: "buy", Shares: i(100)},      // 非法代码
		{Code: "600000", Side: "hold", Shares: i(100)},  // 非法方向
		{Code: "999999", Side: "buy", Shares: i(100)},   // 无 K 线
	}
	for idx, in := range cases {
		if _, err := svc.Trade(ctx, pid, in); err == nil {
			t.Errorf("case %d 应报错: %+v", idx, in)
		}
	}
}

func TestAmountConvertsToLots(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	seedKline(t, db, "600000", "20260105", 10)
	snap, _ := svc.New(ctx, NewInput{Capital: 10000})
	pid := snap["id"].(int64)

	snap, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Amount: f(2500)})
	if err != nil {
		t.Fatal(err)
	}
	pos := snap["positions"].([]map[string]any)[0]
	if pos["shares"] != int64(200) {
		t.Fatalf("shares = %v, want 200", pos["shares"])
	}
}

func TestRenameAndDelete(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	snap, _ := svc.New(ctx, NewInput{Capital: 1000})
	pid := snap["id"].(int64)

	got, err := svc.Rename(ctx, pid, "新名字")
	if err != nil || got["name"] != "新名字" {
		t.Fatalf("rename = %v, %v", got, err)
	}
	if _, err := svc.Rename(ctx, 999, "x"); err == nil {
		t.Fatal("不存在的组合应 404")
	}

	n, err := svc.Delete(ctx, pid)
	if err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	if _, err := svc.Detail(ctx, pid); err == nil {
		t.Fatal("删除后应 404")
	}
}

func TestListPagination(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	for k := 0; k < 3; k++ {
		if _, err := svc.New(ctx, NewInput{Capital: 1000}); err != nil {
			t.Fatal(err)
		}
	}
	items, total, pages, err := svc.List(ctx, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || pages != 2 || len(items) != 2 {
		t.Fatalf("list = %d items, total=%d pages=%d", len(items), total, pages)
	}
}

func TestSearchLocal(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO stock_list(code, name) VALUES
		('600000','浦发银行'), ('600001','邯郸钢铁'), ('000001','平安银行')`); err != nil {
		t.Fatal(err)
	}
	items, err := svc.Search(ctx, "6000", 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %v", items)
	}
	if empty, _ := svc.Search(ctx, "  ", 12); len(empty) != 0 {
		t.Fatalf("空查询应返回空: %v", empty)
	}
}

func TestKlineFetchOnMissing(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	ensures := 0
	svc.WithKlineEnsurer(func(_ context.Context, code, start, end string) error {
		ensures++
		if start == end {
			seedKline(t, db, code, start, 9.9)
		} else {
			seedKline(t, db, code, "20260109", 12.3)
		}
		return nil
	})

	last, err := svc.latestKline(ctx, "600000")
	if err != nil || last == nil || ensures != 1 || last["close"] != 12.3 {
		t.Fatalf("last = %v ensures = %d err = %v", last, ensures, err)
	}
	row, err := svc.klineOn(ctx, "600001", "20260108")
	if err != nil || row == nil || ensures != 2 || row["close"] != 9.9 {
		t.Fatalf("row = %v ensures = %d err = %v", row, ensures, err)
	}
}

func TestRefreshAll(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	for _, stmt := range []string{
		`INSERT INTO portfolio(id, name, capital, cash, status) VALUES
			(1, '活跃组合', 100000, 90000, 'active'),
			(2, '已关闭组合', 50000, 50000, 'closed'),
			(3, '空仓组合', 20000, 20000, 'active')`,
		`INSERT INTO portfolio_position(portfolio_id, code, name, kind, shares, avg_cost, last_price, last_date)
			VALUES(1, '600000', '浦发银行', 'stock', 1000, 10, 10, '20260105')`,
		`INSERT INTO daily_kline(code, date, open, high, low, close, volume, amount)
			VALUES('600000', '20260106', 12, 13, 11.5, 12.5, 1000, 100000)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	n, err := svc.RefreshAll(ctx, "20260106")
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("refreshed = %d, want 1", n)
	}
	var price float64
	var lastDate string
	if err := db.QueryRow(`SELECT last_price, last_date FROM portfolio_position WHERE portfolio_id=1 AND code='600000'`).
		Scan(&price, &lastDate); err != nil {
		t.Fatal(err)
	}
	if price != 12.5 || lastDate != "20260106" {
		t.Fatalf("position price=%v date=%s", price, lastDate)
	}
	var nav, cash, posValue float64
	if err := db.QueryRow(`SELECT nav, cash, position_value FROM portfolio_nav
		WHERE portfolio_id=1 AND date='20260106'`).Scan(&nav, &cash, &posValue); err != nil {
		t.Fatal(err)
	}
	if nav != 102500 || cash != 90000 || posValue != 12500 {
		t.Fatalf("nav=%v cash=%v pos=%v", nav, cash, posValue)
	}
	// 已关闭组合与空仓组合不写净值快照。
	var cnt int
	if err := db.QueryRow(`SELECT COUNT(*) FROM portfolio_nav WHERE portfolio_id IN (2,3)`).Scan(&cnt); err != nil || cnt != 0 {
		t.Fatalf("其他组合净值行 = %d err = %v", cnt, err)
	}
}
