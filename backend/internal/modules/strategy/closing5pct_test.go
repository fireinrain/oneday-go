package strategy

import (
	"context"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestClosing5PctModels(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	stmts := []string{
		`INSERT INTO limit_up_pool(date, code, name, pct, amount, turnover, break_count, consecutive, first_seal, price) VALUES
			('20260105','600000','甲',10,2000000000,5,1,1,'093500',10),
			('20260105','000001','乙',10,700000000,12,0,2,'093500',11),
			('20260105','688001','科创',10,2000000000,5,0,1,'093500',10),
			('20260105','000005','低额',10,100000000,5,0,1,'093500',10)`,
		`INSERT INTO break_pool(date, code, name, pct, amount, turnover, amplitude) VALUES
			('20260105','000002','丙',6,600000000,20,5),
			('20260105','000003','丁',6,300000000,5,12),
			('20260105','000007','ST某某',6,900000000,5,3)`,
		`INSERT INTO market_snapshot(date, code, name, pct, amount, turnover) VALUES
			('20260105','000004','戊',7,300000000,5)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	signals, err := svc.RunStrategy(context.Background(), "closing-5pct", "20260105", "20260105", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 5 {
		t.Fatalf("signals = %d, want 5: %+v", len(signals), signals)
	}

	byCode := make(map[string]int, len(signals))
	for i, sig := range signals {
		byCode[sig.Code] = i
	}
	check := func(code, mode string, score float64) {
		t.Helper()
		idx, ok := byCode[code]
		if !ok {
			t.Fatalf("缺少 %s", code)
		}
		sig := signals[idx]
		if sig.Mode != mode || sig.Score != score {
			t.Errorf("%s = %s/%v, want %s/%v", code, sig.Mode, sig.Score, mode, score)
		}
	}

	check("600000", "高辨识度流动性聚光", 74)
	check("000001", "主升温和加速", 70)
	check("000002", "大阳强洗(未封板)", 66)
	check("000003", "诱多出货(回避)", 20)
	check("000004", "大阳未封(观察)", 50)

	if signals[byCode["000003"]].Tradeable {
		t.Error("回避信号 tradeable 应为 false")
	}
	for _, code := range []string{"688001", "000005", "000007"} {
		if _, ok := byCode[code]; ok {
			t.Errorf("%s 不应出现", code)
		}
	}

	// top_n=1 且只有 1 个交易日 → 只保留最高分。
	one, err := svc.RunStrategy(context.Background(), "closing-5pct", "20260105", "20260105",
		map[string]any{"top_n": 1.0})
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 1 || one[0].Code != "600000" {
		t.Fatalf("top_n = %+v", one)
	}
}
