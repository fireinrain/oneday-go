package portfolio

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

func cnDate(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 10, 0, 0, 0, timeutil.CN)
}

func TestCorporateActionBonusAndDividend(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	svc.now = func() time.Time { return cnDate(2026, 1, 5) }
	seedKline(t, db, "600000", "20260105", 10)

	snap, _ := svc.New(ctx, NewInput{Capital: 10000})
	pid := snap["id"].(int64)
	snap, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(100), Date: "20260105"})
	if err != nil {
		t.Fatal(err)
	}
	var openedAt string
	if err := db.QueryRow(`SELECT opened_at FROM portfolio_position WHERE portfolio_id=? AND code='600000'`, pid).Scan(&openedAt); err != nil {
		t.Fatal(err)
	}
	if openedAt != "20260105" {
		t.Fatalf("opened_at = %q, want 20260105", openedAt)
	}

	// 除权日：10 转 10 + 10 派 10 元（含税简化），除权价 5。
	seedKline(t, db, "600000", "20260106", 5)
	if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, fenhong, songzhuangu) VALUES('600000','20260106',10,10)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return cnDate(2026, 1, 6) }

	snap, err = svc.Detail(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	p := snap["portfolio"].(map[string]any)
	pos := snap["positions"].([]map[string]any)[0]
	// 成本总额 1000.25 不变，股数 100 -> 200；分红 100 元入现金和已实现。
	if pos["shares"] != int64(200) || pos["avg_cost"] != 5.0012 {
		t.Fatalf("position = %v", pos)
	}
	if p["cash"] != 9099.75 {
		t.Fatalf("cash = %v, want 9099.75", p["cash"])
	}
	if p["dividend_income"] != 100.0 || p["realized"] != 100.0 {
		t.Fatalf("dividend_income=%v realized=%v", p["dividend_income"], p["realized"])
	}
	// 200*5 + 9099.75 = 10099.75；总盈亏 99.75；已实现含分红 100，浮亏 -0.25（买入费用）。
	if p["nav"] != 10099.75 || p["total_pnl"] != 99.75 || p["unrealized"] != -0.25 {
		t.Fatalf("metrics = %v", p)
	}
	actions := snap["corporate_actions"].([]map[string]any)
	if len(actions) != 1 || actions[0]["status"] != "applied" || actions[0]["shares_delta"] != int64(100) || actions[0]["dividend_cash"] != 100.0 {
		t.Fatalf("actions = %+v", actions)
	}

	// 幂等：再次查询、盘后刷新均不会再送股/派息。
	if _, err := svc.Detail(ctx, pid); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshAll(ctx, "20260106"); err != nil {
		t.Fatal(err)
	}
	snap, err = svc.Detail(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	pos = snap["positions"].([]map[string]any)[0]
	p = snap["portfolio"].(map[string]any)
	if pos["shares"] != int64(200) || p["cash"] != 9099.75 || len(snap["corporate_actions"].([]map[string]any)) != 1 {
		t.Fatalf("重复结算后 state = shares %v cash %v actions %d", pos["shares"], p["cash"], len(snap["corporate_actions"].([]map[string]any)))
	}
}

func TestCorporateActionRightsSufficientAndInsufficient(t *testing.T) {
	t.Run("现金充足自动参与配股", func(t *testing.T) {
		svc, db := newTestService(t)
		ctx := context.Background()
		svc.now = func() time.Time { return cnDate(2026, 1, 5) }
		seedKline(t, db, "600000", "20260105", 10)
		snap, _ := svc.New(ctx, NewInput{Capital: 10000})
		pid := snap["id"].(int64)
		if _, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(100), Date: "20260105"}); err != nil {
			t.Fatal(err)
		}
		seedKline(t, db, "600000", "20260106", 5)
		if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, peigu, peigujia) VALUES('600000','20260106',10,5)`); err != nil {
			t.Fatal(err)
		}
		svc.now = func() time.Time { return cnDate(2026, 1, 6) }
		snap, err := svc.Detail(ctx, pid)
		if err != nil {
			t.Fatal(err)
		}
		pos := snap["positions"].([]map[string]any)[0]
		p := snap["portfolio"].(map[string]any)
		if pos["shares"] != int64(200) || pos["avg_cost"] != 7.5012 {
			t.Fatalf("position = %v", pos)
		}
		if p["cash"] != 8499.75 {
			t.Fatalf("cash = %v, want 8499.75", p["cash"])
		}
		actions := snap["corporate_actions"].([]map[string]any)
		if len(actions) != 1 || actions[0]["status"] != "applied" || actions[0]["cash_delta"] != -500.0 || actions[0]["shares_delta"] != int64(100) {
			t.Fatalf("actions = %+v", actions)
		}
	})

	t.Run("现金不足配股整笔放弃且送转派息仍入账", func(t *testing.T) {
		svc, db := newTestService(t)
		ctx := context.Background()
		svc.now = func() time.Time { return cnDate(2026, 1, 5) }
		seedKline(t, db, "600000", "20260105", 10)
		snap, _ := svc.New(ctx, NewInput{Capital: 10000})
		pid := snap["id"].(int64)
		if _, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(100), Date: "20260105"}); err != nil {
			t.Fatal(err)
		}
		seedKline(t, db, "600000", "20260106", 5)
		if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, fenhong, songzhuangu, peigu, peigujia)
			VALUES('600000','20260106',10,10,10,200)`); err != nil {
			t.Fatal(err)
		}
		svc.now = func() time.Time { return cnDate(2026, 1, 6) }
		snap, err := svc.Detail(ctx, pid)
		if err != nil {
			t.Fatal(err)
		}
		pos := snap["positions"].([]map[string]any)[0]
		p := snap["portfolio"].(map[string]any)
		// 送转后 200 股，配股 100 股需 20000 元现金不足；派息 100 元到账。
		if pos["shares"] != int64(200) || pos["avg_cost"] != 5.0012 || p["cash"] != 9099.75 {
			t.Fatalf("position=%v cash=%v", pos, p["cash"])
		}
		actions := snap["corporate_actions"].([]map[string]any)
		if len(actions) != 1 || actions[0]["status"] != "partial" || actions[0]["shares_delta"] != int64(100) {
			t.Fatalf("actions = %+v", actions)
		}
		note, _ := actions[0]["note"].(string)
		if note == "" {
			t.Fatal("配股放弃应记录原因")
		}
	})

	t.Run("纯配股现金不足整条跳过", func(t *testing.T) {
		svc, db := newTestService(t)
		ctx := context.Background()
		svc.now = func() time.Time { return cnDate(2026, 1, 5) }
		seedKline(t, db, "600000", "20260105", 10)
		snap, _ := svc.New(ctx, NewInput{Capital: 1001})
		pid := snap["id"].(int64)
		if _, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(100), Date: "20260105"}); err != nil {
			t.Fatal(err)
		}
		seedKline(t, db, "600000", "20260106", 5)
		if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, peigu, peigujia) VALUES('600000','20260106',10,5)`); err != nil {
			t.Fatal(err)
		}
		svc.now = func() time.Time { return cnDate(2026, 1, 6) }
		snap, err := svc.Detail(ctx, pid)
		if err != nil {
			t.Fatal(err)
		}
		pos := snap["positions"].([]map[string]any)[0]
		p := snap["portfolio"].(map[string]any)
		if pos["shares"] != int64(100) || p["cash"] != 0.75 {
			t.Fatalf("position=%v cash=%v", pos, p["cash"])
		}
		actions := snap["corporate_actions"].([]map[string]any)
		if len(actions) != 1 || actions[0]["status"] != "skipped" || actions[0]["shares_delta"] != int64(0) || actions[0]["cash_delta"] != 0.0 {
			t.Fatalf("actions = %+v", actions)
		}
	})
}

func TestCorporateActionBoughtOnExDateNotEntitled(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	svc.now = func() time.Time { return cnDate(2026, 1, 6) }
	seedKline(t, db, "600000", "20260106", 5)
	if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, fenhong, songzhuangu) VALUES('600000','20260106',10,10)`); err != nil {
		t.Fatal(err)
	}
	snap, _ := svc.New(ctx, NewInput{Capital: 10000})
	pid := snap["id"].(int64)
	snap, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(100), Date: "20260106"})
	if err != nil {
		t.Fatal(err)
	}
	pos := snap["positions"].([]map[string]any)[0]
	p := snap["portfolio"].(map[string]any)
	if pos["shares"] != int64(100) || p["cash"] != 9499.88 {
		t.Fatalf("除权日买入不应享权: position=%v cash=%v", pos, p["cash"])
	}
	if len(snap["corporate_actions"].([]map[string]any)) != 0 || p["dividend_income"] != 0.0 {
		t.Fatalf("actions=%v dividend=%v", snap["corporate_actions"], p["dividend_income"])
	}
}

func TestCorporateActionSellOnExDateUsesAdjustedShares(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	svc.now = func() time.Time { return cnDate(2026, 1, 5) }
	seedKline(t, db, "600000", "20260105", 10)
	snap, _ := svc.New(ctx, NewInput{Capital: 10000})
	pid := snap["id"].(int64)
	if _, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(100), Date: "20260105"}); err != nil {
		t.Fatal(err)
	}
	seedKline(t, db, "600000", "20260106", 5)
	if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, songzhuangu) VALUES('600000','20260106',10)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return cnDate(2026, 1, 6) }
	// 除权后应可卖出 200 股（若未先结算送转，持仓只有 100 股会报持仓不足）。
	snap, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "sell", Shares: i(200), Date: "20260106"})
	if err != nil {
		t.Fatal(err)
	}
	p := snap["portfolio"].(map[string]any)
	if p["cash"] != 9999.0 { // 8999.75 + (200*5 - 0.75 卖出费用)
		t.Fatalf("cash = %v, want 9999.00", p["cash"])
	}
	if p["position_count"] != 0 {
		t.Fatalf("position_count = %v", p["position_count"])
	}
	actions := snap["corporate_actions"].([]map[string]any)
	if len(actions) != 1 {
		t.Fatalf("actions = %+v", actions)
	}
}
