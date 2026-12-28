package strategy

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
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

	data, err := svc.Kline(ctx, "600000", "20260105", "20260107", "", false)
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
	data, err = svc.Kline(ctx, "600000", "", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, hasErr := data["error"]; hasErr {
		t.Fatalf("默认区间不应报错: %v", data["error"])
	}

	// 请求超过最新日期：带 error 字段但仍有已入库数据。
	data, err = svc.Kline(ctx, "600000", "20260105", "20260110", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if data["error"] == nil || len(data["kline"].([]map[string]any)) != 4 {
		t.Fatalf("data = %v", data)
	}

	// 未知代码：空列表 + error。
	data, _ = svc.Kline(ctx, "999999", "", "", "", false)
	if data["error"] == nil || len(data["kline"].([]map[string]any)) != 0 {
		t.Fatalf("unknown = %v", data)
	}
}

func TestKlineFetchesWhenAllowed(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES('600000','20260105',10)`); err != nil {
		t.Fatal(err)
	}

	calls := 0
	svc := NewService(store.New(db)).WithKlineEnsurer(func(ctx context.Context, code, start, end string) error {
		calls++
		_, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES(?, ?, 11)`, code, end)
		return err
	})

	data, err := svc.Kline(context.Background(), "600000", "20260105", "20260106", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(data["kline"].([]map[string]any)) != 2 {
		t.Fatalf("calls=%d kline=%v", calls, data["kline"])
	}
	if _, hasErr := data["error"]; hasErr {
		t.Fatalf("补抓成功后不应报错: %v", data["error"])
	}

	// 无权限：不抓取，返回错误提示。
	data, err = svc.Kline(context.Background(), "600000", "20260105", "20260107", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || data["error"] == nil {
		t.Fatalf("calls=%d error=%v", calls, data["error"])
	}
}

func TestKlineAdjustModes(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO daily_kline(code,date,open,high,low,close) VALUES
		('603596','20261109',27.5,28,27,27.11),
		('603596','20261110',19.23,20,19,19.53)`); err != nil {
		t.Fatal(err)
	}
	st := store.New(db)
	if _, err := st.ReplaceAdjustEvents(ctx, "603596", []klineadjust.Event{{
		Code: "603596", Date: "20261110", Songzhuangu: 4.2,
	}}, "test", time.Date(2026, 12, 28, 18, 0, 0, 0, timeutil.CN).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	svc := NewService(st)
	svc.now = func() time.Time { return time.Date(2026, 12, 28, 18, 0, 0, 0, timeutil.CN) }

	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-4 }
	// 默认 qfq：历史价换算到最新基准，最新价不变。
	data, err := svc.Kline(ctx, "603596", "20261109", "20261110", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if data["adjust"] != "qfq" || data["factor_count"] != 1 {
		t.Fatalf("meta = %v", data)
	}
	qfq := data["kline"].([]map[string]any)
	if !near(qfq[0]["close"].(float64), 27.11/1.42) || !near(qfq[1]["close"].(float64), 19.53) {
		t.Fatalf("qfq = %+v", qfq)
	}
	raw := data["raw_kline"].([]map[string]any)
	if raw[0]["close"].(float64) != 27.11 || !near(raw[1]["pre_close"].(float64), 27.11/1.42) {
		t.Fatalf("raw = %+v", raw)
	}

	// hfq：除权后价格回溯到最早基准。
	data, err = svc.Kline(ctx, "603596", "20261109", "20261110", "hfq", false)
	if err != nil {
		t.Fatal(err)
	}
	hfq := data["kline"].([]map[string]any)
	if !near(hfq[1]["close"].(float64), 19.53*1.42) {
		t.Fatalf("hfq = %+v", hfq)
	}

	// none：展示原始价，但仍返回除权参考昨收供涨停判断。
	data, err = svc.Kline(ctx, "603596", "20261109", "20261110", "none", false)
	if err != nil {
		t.Fatal(err)
	}
	none := data["kline"].([]map[string]any)
	if data["adjust"] != "none" || none[0]["close"].(float64) != 27.11 {
		t.Fatalf("none = %+v", data)
	}
	if !near(data["raw_kline"].([]map[string]any)[1]["pre_close"].(float64), 27.11/1.42) {
		t.Fatalf("none raw pre_close missing")
	}

	// 非法参数返回校验错误。
	if _, err := svc.Kline(ctx, "603596", "20261109", "20261110", "bad", false); err == nil {
		t.Fatal("expected validation error")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 422 {
		t.Fatalf("err = %v", err)
	}
}
