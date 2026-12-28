package xuanxue

import (
	"context"
	"sort"
	"testing"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestIndustries(t *testing.T) {
	svc := NewService(nil)
	if len(IndustryWXMap) != 115 {
		t.Fatalf("行业数 = %d, want 115", len(IndustryWXMap))
	}
	all, err := svc.Industries("")
	if err != nil || all["total"] != 115 {
		t.Fatalf("all = %v, %v", all["total"], err)
	}
	fire, err := svc.Industries("火")
	if err != nil {
		t.Fatal(err)
	}
	for ind, wx := range fire["indices"].(map[string]string) {
		if wx != "火" {
			t.Errorf("%s = %s", ind, wx)
		}
	}
	if _, err := svc.Industries("x"); err == nil {
		t.Fatal("非法五行应 422")
	}
}

func TestDailySignal(t *testing.T) {
	svc := NewService(nil)
	// 每个五行各取一个已收录行业。
	rows := make([]map[string]any, 0, 5)
	for _, wx := range WxSet {
		for ind, w := range IndustryWXMap {
			if w == wx {
				rows = append(rows, map[string]any{"industry": ind})
				break
			}
		}
	}
	if len(rows) != 5 {
		t.Fatalf("rows = %d", len(rows))
	}

	got, err := svc.DailySignal(context.Background(), "20260105", rows)
	if err != nil {
		t.Fatal(err)
	}
	if got["zt_total"] != 5 {
		t.Fatalf("zt_total = %v", got["zt_total"])
	}
	counts := got["wx_count"].(map[string]int)
	for _, wx := range WxSet {
		if counts[wx] != 1 {
			t.Errorf("%s count = %d", wx, counts[wx])
		}
	}
	ratio := got["wx_ratio"].(map[string]any)
	if ratio["火"] != 0.2 {
		t.Errorf("ratio = %v", ratio["火"])
	}
	if len(got["strong_wx"].([]string)) != 0 {
		t.Errorf("strong = %v（占比等于均值不算强）", got["strong_wx"])
	}

	cal, _ := Daily("20260105")
	attack := cal["attack_wx"].([]string)
	wantPct := float64(len(attack)) / 5
	if got["attack_pct"] != wantPct {
		t.Errorf("attack_pct = %v, want %v", got["attack_pct"], wantPct)
	}

	// 无涨停数据：ratio 全为 nil、total 0。
	empty, _ := svc.DailySignal(context.Background(), "20260105", nil)
	if empty["zt_total"] != 0 || empty["wx_ratio"].(map[string]any)["火"] != nil {
		t.Fatalf("empty = %v", empty)
	}
}

func TestDailyByDate(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(IndustryWXMap))
	for k := range IndustryWXMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, industry) VALUES
		('20260105','000001',?), ('20260105','600000',?)`, keys[0], keys[1]); err != nil {
		t.Fatal(err)
	}
	svc := NewService(store.New(db))
	got, err := svc.DailyByDate(context.Background(), "20260105")
	if err != nil {
		t.Fatal(err)
	}
	if got["zt_total"] != 2 {
		t.Fatalf("zt_total = %v", got["zt_total"])
	}
	if _, err := svc.DailyByDate(context.Background(), "20260106"); err == nil {
		t.Fatal("无涨停池应 404")
	}
	if _, err := svc.DailyByDate(context.Background(), "2026-01-05"); err == nil {
		t.Fatal("非法日期应 422")
	}
}

func TestDailySignalHolidayCap(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	// 2026-01-07(三) 起连续休市 3 天 → 2 个自然日内果然有假期。
	if _, err := db.Exec(`INSERT INTO trade_calendar(cal_date, is_open) VALUES
		('20260107',0), ('20260108',0), ('20260109',0)`); err != nil {
		t.Fatal(err)
	}
	svc := NewService(store.New(db))
	got, err := svc.DailySignal(context.Background(), "20260105", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got["holiday_days"] != 3 || got["holiday_soon"] != true {
		t.Fatalf("holiday = %v / %v", got["holiday_days"], got["holiday_soon"])
	}
	if cap := got["jianchu_cap"].(float64); cap > 0.5 {
		t.Fatalf("cap = %v, want <= 0.5", cap)
	}
}

func TestStockByDate(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	for _, d := range []string{"20260101", "20260102", "20260103", "20260104", "20260105"} {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close, volume) VALUES('A', ?, 100, 100)`, d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close, volume) VALUES
		('A','20260106',110,200), ('B','20260106',50,10)`); err != nil {
		t.Fatal(err)
	}

	fireInd, woodInd := "", ""
	for k, v := range IndustryWXMap {
		if v == "火" && fireInd == "" {
			fireInd = k
		}
		if v == "木" && woodInd == "" {
			woodInd = k
		}
	}
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name, industry, consecutive, pct) VALUES
		('20260106','A','甲',?,1,9.9),
		('20260106','000002','乙',?,3,10.0),
		('20260106','B','丙',?,2,5.0),
		('20260106','000003','丁','不存在行业',1,3.0)`, fireInd, fireInd, woodInd); err != nil {
		t.Fatal(err)
	}

	svc := NewService(store.New(db))
	data, err := svc.StockByDate(context.Background(), "20260106", "")
	if err != nil {
		t.Fatal(err)
	}
	if data["total"] != 3 {
		t.Fatalf("total = %v（未收录行业应跳过）", data["total"])
	}
	groups := data["groups"].(map[string][]map[string]any)
	fire := groups["火"]
	if len(fire) != 2 || fire[0]["code"] != "000002" {
		t.Fatalf("火 = %v（应按连板降序）", fire)
	}
	var a map[string]any
	for _, it := range fire {
		if it["code"] == "A" {
			a = it
		}
	}
	if a == nil || a["vol_ratio"] != 2.0 || a["chg5"] != 10.0 {
		t.Fatalf("A = %v", a)
	}
	if b := groups["木"][0]; b["vol_ratio"] != nil || b["chg5"] != nil {
		t.Fatalf("B = %v（缺历史应为 null）", b)
	}

	filtered, _ := svc.StockByDate(context.Background(), "20260106", "火")
	if filtered["total"] != 2 || len(filtered["wx"].([]map[string]any)) != 2 {
		t.Fatalf("filtered = %v", filtered)
	}

	if _, err := svc.StockByDate(context.Background(), "20260107", ""); err == nil {
		t.Fatal("无涨停池应 404")
	}
}

func TestBacktest(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(IndustryWXMap))
	for k := range IndustryWXMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, industry) VALUES
		('20260105','000001',?), ('20260105','600000',?),
		('20260106','000001',?),
		('20260107','000001',?), ('20260107','600000',?), ('20260107','300001',?)`,
		keys[0], keys[1], keys[0], keys[0], keys[1], keys[0]); err != nil {
		t.Fatal(err)
	}

	svc := NewService(store.New(db))
	data, err := svc.Backtest(context.Background(), 2, "20260107")
	if err != nil {
		t.Fatal(err)
	}
	if data["start"] != "20260106" || data["end"] != "20260107" {
		t.Fatalf("range = %v ~ %v", data["start"], data["end"])
	}
	rows := data["rows"].([]map[string]any)
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[1]["zt_total"] != 3 {
		t.Fatalf("zt_total = %v", rows[1]["zt_total"])
	}
	counts := rows[1]["wx_count"].(map[string]int)
	if len(counts) != 5 {
		t.Fatalf("wx_count = %v（必须固定五个键）", counts)
	}
	if rows[0]["ganzhi"] == "" || rows[0]["jc_grade"] == "" {
		t.Fatalf("row = %v", rows[0])
	}

	if _, err := svc.Backtest(context.Background(), 0, ""); err == nil {
		t.Fatal("days=0 应 422")
	}
	if _, err := svc.Backtest(context.Background(), 60, "20200101"); err == nil {
		t.Fatal("end 早于所有交易日应 404")
	}
}

func TestPredictAndSettle(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	for _, d := range []string{"20260102", "20260103", "20260104", "20260105", "20260106"} {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close, volume) VALUES
			('A', ?, 10, 100), ('B', ?, 10, 100)`, d, d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close, volume) VALUES
		('A','20260107',10.5,200), ('B','20260107',10.6,200)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, open, high, low, close, volume) VALUES
		('A','20260108',11,12,10.5,11.5,300)`); err != nil {
		t.Fatal(err)
	}

	fireInd := ""
	for k, v := range IndustryWXMap {
		if v == "火" {
			fireInd = k
			break
		}
	}
	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name, pct, industry) VALUES
		('20260107','A','甲',9.9,?)`, fireInd); err != nil {
		t.Fatal(err)
	}

	svc := NewService(store.New(db))
	got, err := svc.Predict(context.Background(), "20260108")
	if err != nil {
		t.Fatal(err)
	}
	if got["base"] != "20260107" || got["zt_total"] != 1 {
		t.Fatalf("base/zt = %v / %v", got["base"], got["zt_total"])
	}
	if got["total"] != 1 {
		t.Fatalf("total = %v（strong 池应被 onlyZT 过滤）", got["total"])
	}
	cand := got["candidates"].([]map[string]any)[0]
	if cand["code"] != "A" || cand["vol_ratio"] != 2.0 || cand["wx"] != "火" {
		t.Fatalf("candidate = %v", cand)
	}
	// 涨停池只有火行 → strong 必含火；attack 由日历决定。
	cal, _ := Daily("20260108")
	wantTier := 2
	if containsString(cal["attack_wx"].([]string), "火") {
		wantTier = 0
	}
	if dbval.AsInt(cand["tier"]) != wantTier {
		t.Fatalf("tier = %v, want %d", cand["tier"], wantTier)
	}

	settled, err := svc.SettleDefault(context.Background(), "20260108")
	if err != nil {
		t.Fatal(err)
	}
	if settled["hits"] != 1 || settled["total"] != 1 || settled["hit_rate"] != 1.0 {
		t.Fatalf("settled = %v", settled)
	}
	row := settled["rows"].([]map[string]any)[0]
	if row["close_pct"] != 9.52 || row["open_pct"] != 4.76 {
		t.Fatalf("row = %v", row)
	}
}

func TestKline5dAdjustsExDate(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"20260103", "20260104", "20260105", "20260106", "20260107"} {
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close, volume) VALUES('A', ?, 10, 100)`, d); err != nil {
			t.Fatal(err)
		}
	}
	// 2026-01-08 每 10 股转增 10 股：原始价减半，5 日前收盘 10 对应除权参考 5.0。
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close, volume) VALUES('A', '20260108', 5.45, 200)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO adjust_factor(code, date, songzhuangu, qfq_mul, qfq_add, source)
		VALUES('A', '20260108', 10, 0.5, 0, 'test')`); err != nil {
		t.Fatal(err)
	}
	got, err := NewService(store.New(db)).kline5d(ctx, []string{"A"}, "20260108")
	if err != nil {
		t.Fatal(err)
	}
	row := got["A"]
	// 5.45 / 5.0 - 1 = +9.0%，而不是 5.45/10 - 1 = -45.5%。
	if row == nil || row["chg5"] != 9.0 {
		t.Fatalf("chg5 = %v, want 9.0", row)
	}
}
