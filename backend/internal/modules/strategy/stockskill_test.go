package strategy

import (
	"context"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestStockSkillForms(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	stmts := []string{
		`INSERT INTO limit_up_pool(date, code, name, consecutive, amount, turnover, first_seal) VALUES
			('20260104','000003','老龙头',4,300000000,5,'093000')`,
		`INSERT INTO limit_up_pool(date, code, name, consecutive, amount, turnover, first_seal, break_count) VALUES
			('20260105','600000','甲',1,500000000,12,'093000',2),
			('20260105','000001','乙',1,400000000,12,'103000',2),
			('20260105','600002','丙',1,300000000,5,'094500',0),
			('20260105','600003','丁',1,900000000,5,'103000',0),
			('20260105','600004','戊',1,800000000,5,'103000',0),
			('20260105','600005','己',1,700000000,5,'103000',0),
			('20260105','600006','庚',1,600000000,5,'103000',0)`,
		`INSERT INTO break_pool(date, code, name, amount, turnover, break_count) VALUES
			('20260105','000002','辛',300000000,10,1),
			('20260105','000003','老龙头',300000000,5,NULL)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	signals, err := svc.RunStrategy(context.Background(), "stock-skill", "20260104", "20260105", nil)
	if err != nil {
		t.Fatal(err)
	}

	byKey := make(map[string][2]any)
	for _, sig := range signals {
		byKey[sig.Date+"|"+sig.Code] = [2]any{sig.Mode, sig.Score}
	}
	want := map[string][2]any{
		"600000": {"逆市加速", 78.0},
		"000001": {"弱转强(烂板涨停)", 76.0},
		"600002": {"新龙头卡位", 72.0},
		"000002": {"弱转强(等待次日竞价)", 63.0},
		"600003": {"高辨识度核心", 74.0},
	}
	for code, w := range want {
		got, ok := byKey["20260105|"+code]
		if !ok {
			t.Errorf("缺少 %s", code)
			continue
		}
		if got[0] != w[0] || got[1] != w[1] {
			t.Errorf("%s = %v/%v, want %v/%v", code, got[0], got[1], w[0], w[1])
		}
	}
	// 老龙头在 01-04 自身是涨停（逆市加速），但 01-05 作为炸板股无形态。
	if _, ok := byKey["20260105|000003"]; ok {
		t.Error("老龙头在 01-05 不应出信号")
	}
	if got := byKey["20260104|000003"]; got[0] != "逆市加速" || got[1] != 78.0 {
		t.Errorf("01-04 老龙头 = %v", got)
	}
	if len(signals) != 9 {
		t.Errorf("signals = %d, want 9", len(signals))
	}

	// 少于两个交易日直接返回空。
	empty, err := svc.RunStrategy(context.Background(), "stock-skill", "20260105", "20260105", nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty = %v, %v", empty, err)
	}
}
