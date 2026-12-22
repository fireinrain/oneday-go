package strategy

import (
	"context"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestLongKongLong(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	// 第一天：总龙头 4 板 + 3 家同行业梯队 + 2 板烂板 + 占位，共 41 家涨停（发酵）。
	stmts := []string{
		`INSERT INTO limit_up_pool(date, code, name, consecutive, first_seal, amount, turnover, break_count, industry, price) VALUES
			('20260105','600000','总龙头',4,'093000',500000000,10,0,'银行',10),
			('20260105','600001','二板',2,'094000',100000000,10,1,'证券',5),
			('20260105','600002','梯队甲',1,'100000',100000000,5,0,'银行',6),
			('20260105','600003','梯队乙',1,'100000',100000000,5,0,'银行',7)`,
	}
	for i := 0; i < 37; i++ {
		stmts = append(stmts, `INSERT INTO limit_up_pool(date, code, name, consecutive, amount, industry) VALUES('20260105', '6010`+
			string(rune('0'+i/10))+string(rune('0'+i%10))+`', '占位', 1, 100000000, '其他')`)
	}
	stmts = append(stmts, `INSERT INTO limit_up_pool(date, code, name, consecutive, amount) VALUES
		('20260106','600010','孤立涨停',1,100000000)`)
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	signals, err := svc.RunStrategy(context.Background(), "long-kong-long", "20260105", "20260106", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 3 {
		t.Fatalf("signals = %d, want 3: %+v", len(signals), signals)
	}

	leader := signals[0]
	if leader.Code != "600000" || leader.Mode != "龙·总龙头主升" || leader.Score != 92 {
		t.Fatalf("leader = %+v", leader)
	}
	if signals[1].Code != "600001" || signals[1].Mode != "龙·弱转强试错" || signals[1].Score != 70 {
		t.Fatalf("trial = %+v", signals[1])
	}
	ebb := signals[2]
	if ebb.Date != "20260106" || ebb.Mode != "空·退潮(回避)" || ebb.Score != 40 {
		t.Fatalf("ebb = %+v", ebb)
	}
}
