package watchlist

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func f(v float64) *float64 { return &v }

func newTestService(t *testing.T, quotes QuoteProvider, ranges RangeProvider, withCache bool) (*Service, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var c *cache.Cache
	if withCache {
		mr := miniredis.RunT(t)
		cfg := cache.DefaultConfig()
		cfg.Addr = mr.Addr()
		c = cache.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		t.Cleanup(func() { c.Close() })
	}
	return NewService(store.New(db), quotes, ranges, c), db
}

func fakeQuotes(_ context.Context, codes []string) (map[string]Quote, error) {
	out := make(map[string]Quote, len(codes))
	for _, code := range codes {
		out[code] = Quote{Name: "名称" + code, Price: f(10.5), Pct: f(1.2)}
	}
	return out, nil
}

func TestAddIsIdempotentAndList(t *testing.T) {
	svc, _ := newTestService(t, fakeQuotes, nil, false)
	ctx := context.Background()

	first, err := svc.Add(ctx, AddInput{Code: "600000"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Add(ctx, AddInput{Code: "600000"})
	if err != nil {
		t.Fatal(err)
	}
	if first["id"] != second["id"] {
		t.Fatalf("重复添加应返回同一 id: %v != %v", first["id"], second["id"])
	}

	if _, err := svc.Add(ctx, AddInput{Code: "abc"}); err == nil {
		t.Fatal("非法代码应 400")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 400 {
		t.Fatalf("err = %v", err)
	}

	data, err := svc.List(ctx, true, false)
	if err != nil {
		t.Fatal(err)
	}
	items := data["items"].([]map[string]any)
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}
	if items[0]["name"] != "名称600000" {
		t.Fatalf("行情应补全名称: %v", items[0])
	}
	if data["market_status"] == "" {
		t.Fatal("缺少 market_status")
	}
}

func TestListWithRange(t *testing.T) {
	ranges := func(context.Context, string) map[string]any {
		return map[string]any{"pct_5": 1.5, "ma5": 10.0}
	}
	svc, _ := newTestService(t, fakeQuotes, ranges, false)
	ctx := context.Background()
	if _, err := svc.Add(ctx, AddInput{Code: "600000"}); err != nil {
		t.Fatal(err)
	}
	data, _ := svc.List(ctx, false, true)
	item := data["items"].([]map[string]any)[0]
	if item["pct_5"] != 1.5 || item["ma5"] != 10.0 {
		t.Fatalf("item = %v", item)
	}
	if _, ok := item["quote"]; ok {
		t.Fatal("with_quote=false 不应带行情")
	}
}

func TestRemoveManyCascadesGroupItems(t *testing.T) {
	svc, _ := newTestService(t, fakeQuotes, nil, false)
	ctx := context.Background()
	a, _ := svc.Add(ctx, AddInput{Code: "600000"})
	b, _ := svc.Add(ctx, AddInput{Code: "000001"})
	gid, err := svc.CreateGroup(ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := svc.AddGroupItem(ctx, gid, a["id"].(int64)); !ok {
		t.Fatal("加入分组失败")
	}
	if ok, _ := svc.AddGroupItem(ctx, gid, b["id"].(int64)); !ok {
		t.Fatal("加入分组失败")
	}

	removed, err := svc.RemoveMany(ctx, []int64{a["id"].(int64), b["id"].(int64), b["id"].(int64)})
	if err != nil {
		t.Fatal(err)
	}
	if removed["removed"] != 2 {
		t.Fatalf("removed = %v", removed["removed"])
	}
	groups, _ := svc.Groups(ctx)
	if len(groups[0]["items"].([]map[string]any)) != 0 {
		t.Fatalf("分组关联应被清理: %v", groups)
	}
}

func TestGroupsCRUD(t *testing.T) {
	svc, _ := newTestService(t, fakeQuotes, nil, false)
	ctx := context.Background()

	if _, err := svc.CreateGroup(ctx, "  "); err == nil {
		t.Fatal("空名称应 400")
	}
	gid, err := svc.CreateGroup(ctx, " g1 ")
	if err != nil {
		t.Fatal(err)
	}
	name := "g2"
	if err := svc.UpdateGroup(ctx, gid, GroupUpdateInput{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateGroup(ctx, 9999, GroupUpdateInput{Name: &name}); err == nil {
		t.Fatal("不存在应 404")
	}
	groups, _ := svc.Groups(ctx)
	if len(groups) != 1 || groups[0]["name"] != "g2" {
		t.Fatalf("groups = %v", groups)
	}
	if err := svc.DeleteGroup(ctx, gid); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteGroup(ctx, gid); err == nil {
		t.Fatal("重复删除应 404")
	}
}

func TestAlerts(t *testing.T) {
	svc, db := newTestService(t, fakeQuotes, nil, false)
	ctx := context.Background()
	added, _ := svc.Add(ctx, AddInput{Code: "600000"})
	dir := "up"
	if err := svc.SetAlerts(ctx, added["id"].(int64), AlertsInput{
		PctUp: f(5), Price: f(12), MA: intPtr(20), MADir: &dir,
	}); err != nil {
		t.Fatal(err)
	}
	var up, price *float64
	var ma *int
	var madir string
	if err := db.QueryRow(`SELECT alert_pct_up, alert_price, alert_ma, alert_ma_dir FROM watchlist WHERE id = ?`,
		added["id"]).Scan(&up, &price, &ma, &madir); err != nil {
		t.Fatal(err)
	}
	if up == nil || *up != 5 || price == nil || *price != 12 || ma == nil || *ma != 20 || madir != "up" {
		t.Fatalf("alerts = %v %v %v %s", up, price, ma, madir)
	}
}

func TestQuoteCached(t *testing.T) {
	calls := 0
	quotes := func(_ context.Context, codes []string) (map[string]Quote, error) {
		calls++
		return fakeQuotes(context.Background(), codes)
	}
	svc, _ := newTestService(t, quotes, nil, true)
	ctx := context.Background()

	_, _ = svc.Quote(ctx, []string{"600000"})
	res, err := svc.Quote(ctx, []string{"600000"})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("行情应命中缓存, calls=%d", calls)
	}
	qmap, ok := res["quotes"].(map[string]Quote)
	if !ok || len(qmap) != 1 || qmap["600000"].Name != "名称600000" {
		t.Fatalf("缓存命中也必须返回行情, got=%#v", res)
	}
}

func TestKlineRecentMAPct(t *testing.T) {
	_, db := newTestService(t, nil, nil, false)
	for i := 1; i <= 65; i++ {
		date := timeDate(i)
		if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES('600000', ?, ?)`, date, float64(i)); err != nil {
			t.Fatal(err)
		}
	}
	ma, pct, err := store.New(db).KlineRecentMAPct(context.Background(), "600000",
		[]int{5, 10}, []int{5, 10})
	if err != nil {
		t.Fatal(err)
	}
	// 最近 5 根为 61..65，均值 63。
	if ma["ma5"] != 63.0 {
		t.Fatalf("ma5 = %v", ma["ma5"])
	}
	// 65 相对 60 → 8.33%。
	if pct["pct_5"] != 8.33 {
		t.Fatalf("pct5 = %v", pct["pct_5"])
	}
}

func intPtr(n int) *int { return &n }

func timeDate(day int) string {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, day-1).Format("20060102")
}

func TestImport(t *testing.T) {
	svc, _ := newTestService(t, fakeQuotes, nil, false)
	ctx := context.Background()

	in := ImportInput{
		Groups: []ImportGroupInput{{Name: "g1", Stocks: []ImportStockInput{
			{Code: "600000"}, {Code: "bad"},
		}}},
		Rows: []ImportStockInput{{Code: "000001"}, {Code: "600000"}},
	}
	res, err := svc.Import(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Imported != 2 || res.Skipped != 1 || res.GroupsCreated != 1 || res.GroupsReused != 0 {
		t.Fatalf("import = %+v", res)
	}
	if len(res.Invalid) != 1 || res.Invalid[0]["code"] != "bad" {
		t.Fatalf("invalid = %+v", res.Invalid)
	}

	groups, _ := svc.Groups(ctx)
	items := groups[0]["items"].([]map[string]any)
	if len(items) != 1 || items[0]["code"] != "600000" {
		t.Fatalf("group items = %+v", items)
	}

	// 重复导入：票与分组都复用。
	res, err = svc.Import(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Imported != 0 || res.GroupsCreated != 0 || res.GroupsReused != 1 {
		t.Fatalf("re-import = %+v", res)
	}

	// 散票关联到指定分组。
	gid, _ := svc.CreateGroup(ctx, "g2")
	if _, err := svc.Import(ctx, ImportInput{
		Rows:    []ImportStockInput{{Code: "000002"}},
		GroupID: &gid,
	}); err != nil {
		t.Fatal(err)
	}
	groups, _ = svc.Groups(ctx)
	for _, g := range groups {
		if g["id"] == gid {
			if len(g["items"].([]map[string]any)) != 1 {
				t.Fatalf("target group items = %+v", g["items"])
			}
		}
	}

	// 超过 500 只。
	big := make([]ImportStockInput, 501)
	for i := range big {
		big[i] = ImportStockInput{Code: "600000"}
	}
	if _, err := svc.Import(ctx, ImportInput{Rows: big}); err == nil {
		t.Fatal("超过 500 只应 400")
	}
}

func TestRangeDataFetchesWhenNoLocalKline(t *testing.T) {
	ctx := context.Background()
	calls := 0
	ranges := func(_ context.Context, _ string) map[string]any {
		if calls == 0 {
			return map[string]any{"pct_5": nil, "pct_10": nil, "pct_30": nil, "pct_60": nil}
		}
		return map[string]any{"pct_5": 1.2, "ma_5": 10.0}
	}
	svc, _ := newTestService(t, nil, ranges, false)
	svc.now = func() time.Time { return time.Date(2026, 1, 9, 16, 0, 0, 0, time.FixedZone("CN", 8*3600)) }
	var ensured []string
	svc.WithKlineEnsurer(func(_ context.Context, code, start, end string) error {
		ensured = append(ensured, code+" "+start+" "+end)
		calls++
		return nil
	})

	data := svc.rangeData(ctx, "600000")
	if len(ensured) != 1 || ensured[0] != "600000 20250713 20260109" {
		t.Fatalf("ensured = %v", ensured)
	}
	if data["pct_5"] != 1.2 {
		t.Fatalf("data = %v", data)
	}
}

func TestKlineRecentMAPctAdjustsExDate(t *testing.T) {
	_, db := newTestService(t, nil, nil, false)
	if _, err := db.Exec(`INSERT INTO daily_kline(code, date, close) VALUES
		('603596','20261109',27.11), ('603596','20261110',19.53)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO adjust_factor(code,date,songzhuangu,qfq_mul,qfq_add,source)
		VALUES('603596','20261110',4.2,0.7042253521126761,0,'test')`); err != nil {
		t.Fatal(err)
	}
	ma, pct, err := store.New(db).KlineRecentMAPct(context.Background(), "603596", []int{2}, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	// 前复权后 11-09 收盘 19.091549，与 19.53 的均值 19.311。
	if ma["ma2"] != 19.311 {
		t.Fatalf("ma2 = %v", ma["ma2"])
	}
	// 真实单日 +2.30%，不含除权缺口。
	if pct["pct_1"] != 2.3 {
		t.Fatalf("pct_1 = %v", pct["pct_1"])
	}
}
