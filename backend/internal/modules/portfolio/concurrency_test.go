package portfolio

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
)

func TestTradeRollbackOnWriteFailure(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	seedKline(t, db, "600000", "20260105", 10)
	snap, _ := svc.New(ctx, NewInput{Capital: 10000})
	pid := snap["id"].(int64)

	if _, err := db.Exec(`ALTER TABLE portfolio_trade RENAME TO portfolio_trade_bak`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(100), Date: "20260105"}); err == nil {
		t.Fatal("成交表写入失败时应返回错误")
	}
	p, _ := svc.store.GetPortfolio(ctx, pid)
	if p["cash"] != 10000.0 {
		t.Fatalf("事务回滚后现金应保持 10000，实际 %v", p["cash"])
	}
	positions, _ := svc.store.PortfolioPositions(ctx, pid)
	if len(positions) != 0 {
		t.Fatalf("事务回滚后不应残留持仓: %v", positions)
	}
}

func TestConcurrentTradeNoLostUpdate(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	seedKline(t, db, "600000", "20260105", 10)
	snap, _ := svc.New(ctx, NewInput{Capital: 10000})
	pid := snap["id"].(int64)

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for n := 0; n < 2; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			// 每笔约 6000 元，10000 现金只能成功一笔。
			_, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "buy", Shares: i(600), Date: "20260105"})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	ok, failed := 0, 0
	for err := range errs {
		if err == nil {
			ok++
			continue
		}
		if ae, isApp := apperr.As(err); !isApp || ae.Status != 400 {
			t.Fatalf("并发失败应为 400 现金不足，实际 %v", err)
		}
		failed++
	}
	if ok != 1 || failed != 1 {
		t.Fatalf("并发买入应恰好成功 1 笔、失败 1 笔，实际 ok=%d failed=%d", ok, failed)
	}
	snap, err := svc.Detail(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	p := snap["portfolio"].(map[string]any)
	pos := snap["positions"].([]map[string]any)
	if len(pos) != 1 || pos[0]["shares"] != int64(600) {
		t.Fatalf("持仓应只有 600 股: %v", pos)
	}
	if p["cash"] != 3998.5 {
		t.Fatalf("现金应为 3998.5，实际 %v", p["cash"])
	}
	if trades := snap["trades"].([]map[string]any); len(trades) != 1 {
		t.Fatalf("成交流水应只有 1 笔: %v", trades)
	}
}

func TestConcurrentCorporateActionsApplyOnce(t *testing.T) {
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
	seedKline(t, db, "600000", "20260107", 4)
	if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, fenhong, songzhuangu) VALUES
		('600000','20260106',5,3), ('600000','20260107',0,2)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return cnDate(2026, 1, 7) }

	start := make(chan struct{})
	var wg sync.WaitGroup
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := svc.Detail(ctx, pid); err != nil {
				t.Errorf("并发 Detail 失败: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	// 100 股 -> 10 送 3 得 130 股、派息 50 元；再 10 送 2 得 26 股 -> 156 股。
	snap, err := svc.Detail(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	pos := snap["positions"].([]map[string]any)
	p := snap["portfolio"].(map[string]any)
	if len(pos) != 1 || pos[0]["shares"] != int64(156) {
		t.Fatalf("并发送转后持仓应为 156 股: %v", pos)
	}
	if p["cash"] != 9049.75 || len(snap["corporate_actions"].([]map[string]any)) != 2 {
		t.Fatalf("并发入账结果错误: cash=%v actions=%v", p["cash"], snap["corporate_actions"])
	}
}

func TestOddLotSellAfterCorporateAction(t *testing.T) {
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
	if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, songzhuangu) VALUES('600000','20260106',3)`); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return cnDate(2026, 1, 6) }
	snap, err := svc.Detail(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	if pos := snap["positions"].([]map[string]any)[0]; pos["shares"] != int64(130) {
		t.Fatalf("送转后应为 130 股: %v", pos)
	}
	// 非整手且不是全部持仓：拒绝。
	if _, err := svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "sell", Shares: i(30), Date: "20260106"}); err == nil {
		t.Fatal("持 130 股卖 30 股应被拒绝")
	}
	// 一次性卖出全部零股：允许清仓。
	snap, err = svc.Trade(ctx, pid, TradeInput{Code: "600000", Side: "sell", Shares: i(130), Date: "20260106"})
	if err != nil {
		t.Fatalf("应允许一次性卖出全部零股: %v", err)
	}
	if pos := snap["positions"].([]map[string]any); len(pos) != 0 {
		t.Fatalf("清仓后应无持仓: %v", pos)
	}
}
