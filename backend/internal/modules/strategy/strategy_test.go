package strategy

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestRegistryMarshalPreservesOrder(t *testing.T) {
	svc := NewService(nil)
	reg := svc.Strategies()
	if len(reg) != 9 {
		t.Fatalf("strategies = %d, want 9", len(reg))
	}

	raw, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if len(s) < 20 || s[:16] != `{"stock-skill":{` {
		t.Fatalf("首项必须是 stock-skill: %s", s[:40])
	}
	if !json.Valid(raw) {
		t.Fatal("非法 JSON")
	}

	var decoded map[string]struct {
		Label string   `json:"label"`
		Modes []string `json:"modes"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 9 {
		t.Fatalf("decoded = %d", len(decoded))
	}
	if decoded["zhaban-dip-buy"].Label == "" || len(decoded["zhaban-dip-buy"].Modes) != 15 {
		t.Fatalf("zhaban = %+v", decoded["zhaban-dip-buy"])
	}
	if decoded["stock-skill"].Modes[0] != "弱转强" {
		t.Fatalf("stock-skill modes = %v", decoded["stock-skill"].Modes)
	}
}

func TestKline(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"20260105", "20260106", "20260107", "20260108"} {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES('600000', ?, 10)`, d); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(store.New(db))
	svc.now = func() time.Time { return time.Date(2026, 1, 8, 16, 0, 0, 0, timeutil.CN) }
	ctx := context.Background()

	data, err := svc.Kline(ctx, "600000", "20260105", "20260107")
	if err != nil {
		t.Fatal(err)
	}
	if len(data["kline"].([]map[string]any)) != 3 {
		t.Fatalf("kline = %v", data["kline"])
	}
	if _, hasErr := data["error"]; hasErr {
		t.Fatalf("区间已覆盖不应报错: %v", data["error"])
	}

	// 默认区间覆盖到最新交易日。
	data, err = svc.Kline(ctx, "600000", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, hasErr := data["error"]; hasErr {
		t.Fatalf("默认区间不应报错: %v", data["error"])
	}

	// 请求超过最新日期：带 error 字段但仍有已入库数据。
	data, err = svc.Kline(ctx, "600000", "20260105", "20260110")
	if err != nil {
		t.Fatal(err)
	}
	if data["error"] == nil || len(data["kline"].([]map[string]any)) != 4 {
		t.Fatalf("data = %v", data)
	}

	// 未知代码：空列表 + error。
	data, _ = svc.Kline(ctx, "999999", "", "")
	if data["error"] == nil || len(data["kline"].([]map[string]any)) != 0 {
		t.Fatalf("unknown = %v", data)
	}
}
