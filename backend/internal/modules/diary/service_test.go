package diary

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func newTestService(t *testing.T, autoFill AutoFillFunc) (*Service, *sql.DB) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewService(store.New(db), autoFill), db
}

func strPtr(s string) *string { return &s }
func intPtr(n int) *int       { return &n }

func TestSaveAndUpdate(t *testing.T) {
	svc, _ := newTestService(t, func(context.Context, string) map[string]any {
		return map[string]any{"zt_count": 10, "seal_rate": 50.0, "total_amount": 100.0}
	})
	ctx := context.Background()

	got, err := svc.Save(ctx, SaveInput{
		Date: "20260105", Mood: strPtr("calm"), Rating: intPtr(3),
		MarketNote: strPtr("环境"), ProfitPct: OptFloat{Set: true, Value: 1.5},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["date"] != "20260105" {
		t.Fatalf("save = %v", got)
	}

	row, err := svc.Get(ctx, "20260105")
	if err != nil {
		t.Fatal(err)
	}
	d := row["diary"].(map[string]any)
	if d["mood"] != "calm" || d["market_note"] != "环境" || d["profit_pct"] != 1.5 {
		t.Fatalf("diary = %v", d)
	}
	if d["zt_count"] != int64(10) || d["total_amount"] != 100.0 {
		t.Fatalf("auto fill = %v", d)
	}

	// 同日再保存是更新，不新增行。
	got2, err := svc.Save(ctx, SaveInput{Date: "20260105", Mood: strPtr("warm")})
	if err != nil {
		t.Fatal(err)
	}
	if got2["id"] != got["id"] {
		t.Fatalf("id 变化: %v != %v", got2["id"], got["id"])
	}
	row, _ = svc.Get(ctx, "20260105")
	if row["diary"].(map[string]any)["mood"] != "warm" {
		t.Fatalf("update 未生效: %v", row)
	}
}

func TestSaveValidation(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()

	if _, err := svc.Save(ctx, SaveInput{Date: "20260105", Mood: strPtr("bad")}); err == nil {
		t.Fatal("非法 mood 应 400")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 400 {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.Save(ctx, SaveInput{Date: "20260105", Rating: intPtr(6)}); err == nil {
		t.Fatal("rating 越界应 422")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 422 {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.Save(ctx, SaveInput{}); err == nil {
		t.Fatal("缺 date 应报错")
	}
}

func TestOptFloatEmptyString(t *testing.T) {
	var in SaveInput
	if err := json.Unmarshal([]byte(`{"date":"20260105","profit_pct":""}`), &in); err != nil {
		t.Fatal(err)
	}
	if in.ProfitPct.Set {
		t.Fatalf("空字符串应按未设置处理: %+v", in.ProfitPct)
	}
	if err := json.Unmarshal([]byte(`{"date":"20260105","profit_pct":2.5}`), &in); err != nil {
		t.Fatal(err)
	}
	if !in.ProfitPct.Set || in.ProfitPct.Value != 2.5 {
		t.Fatalf("profit_pct = %+v", in.ProfitPct)
	}
}

func TestListFiltersAndPagination(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	for _, d := range []string{"20260101", "20260102", "20260103"} {
		if _, err := svc.Save(ctx, SaveInput{Date: d, Mood: strPtr("calm"), Tags: strPtr("tag-" + d)}); err != nil {
			t.Fatal(err)
		}
	}

	items, total, pages, err := svc.List(ctx, store.DiaryFilter{}, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || pages != 2 || len(items) != 2 || items[0]["date"] != "20260103" {
		t.Fatalf("page1 = %d items, total=%d pages=%d first=%v", len(items), total, pages, items[0]["date"])
	}

	items, _, pages, _ = svc.List(ctx, store.DiaryFilter{}, 5, 2)
	if pages != 2 || len(items) != 1 || items[0]["date"] != "20260101" {
		t.Fatalf("last page = %v", items)
	}

	items, total, _, _ = svc.List(ctx, store.DiaryFilter{Start: "20260102", End: "20260102"}, 1, 20)
	if total != 1 || items[0]["date"] != "20260102" {
		t.Fatalf("range filter = %v", items)
	}
	_, total, _, _ = svc.List(ctx, store.DiaryFilter{Tag: "tag-20260103"}, 1, 20)
	if total != 1 {
		t.Fatalf("tag filter total = %d", total)
	}
	_, total, _, _ = svc.List(ctx, store.DiaryFilter{Mood: "ebb"}, 1, 20)
	if total != 0 {
		t.Fatalf("mood filter total = %d", total)
	}
}

func TestDeleteClearAndProfit(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	for _, d := range []string{"20260101", "20260102"} {
		_, _ = svc.Save(ctx, SaveInput{Date: d, ProfitPct: OptFloat{Set: true, Value: 2}})
	}

	if err := svc.Delete(ctx, "20260101"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, "20260101"); err == nil {
		t.Fatal("重复删除应 404")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 404 {
		t.Fatalf("err = %v", err)
	}

	series, err := svc.ProfitSeries(ctx)
	if err != nil || len(series) != 1 || series[0]["date"] != "20260102" {
		t.Fatalf("series = %v, %v", series, err)
	}

	n, err := svc.Clear(ctx)
	if err != nil || n != 1 {
		t.Fatalf("clear = %d, %v", n, err)
	}
	items, _, _, _ := svc.List(ctx, store.DiaryFilter{}, 1, 20)
	if len(items) != 0 {
		t.Fatalf("清空后仍有数据: %v", items)
	}
}

func TestExportMarkdown(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	_, err := svc.Save(ctx, SaveInput{
		Date: "20260105", Mood: strPtr("calm"), Rating: intPtr(3),
		MarketNote: strPtr("环境A"), Plan: strPtr("计划B"), Tags: strPtr("t1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// 直接写指标列，验证导出格式。
	if _, err := svc.store.SaveDiary(ctx, map[string]any{
		"date": "20260105", "zt_count": 10, "seal_rate": 50.0, "total_amount": 12000.0,
	}); err != nil {
		t.Fatal(err)
	}

	exp, err := svc.Export(ctx, "md")
	if err != nil {
		t.Fatal(err)
	}
	content := string(exp.Content)
	for _, want := range []string{
		"## 2026-01-05", "情绪：平静", "评级：★★★☆☆", "涨停：10",
		"封板率：50.0%", "成交额：1.2万亿", "### 市场环境\n环境A", "### 明日计划\n计划B", "标签：t1",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("md 导出缺少 %q\n---\n%s", want, content)
		}
	}
	if exp.Filename != "diary_export.md" || exp.ContentType != "text/markdown" {
		t.Fatalf("export meta = %+v", exp)
	}

	// 其它格式按 txt 处理（与原实现一致）。
	exp, err = svc.Export(ctx, "txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(exp.Content), "========== 2026-01-05 ==========") {
		t.Fatalf("txt 导出 = %s", exp.Content)
	}
}

func TestExportEmpty(t *testing.T) {
	svc, _ := newTestService(t, nil)
	if _, err := svc.Export(context.Background(), "json"); err == nil {
		t.Fatal("空库导出应 400")
	}
}

func TestImportRawMarkdown(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	raw := `## 2026-01-05
> 情绪：平静 | 评级：★★★☆☆

### 市场环境
环境A

### 操作回顾
操作B

标签：t1,t2

---
## 2026-01-06
> 情绪：退潮

### 心得反思
反思C
`
	n, err := svc.Import(ctx, ImportInput{Rows: []map[string]any{{"_raw": raw, "_fmt": "md"}}})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("imported = %d, want 2", n)
	}
	row, _ := svc.Get(ctx, "20260105")
	d := row["diary"].(map[string]any)
	if d["mood"] != "calm" || d["rating"] != int64(3) || d["market_note"] != "环境A" ||
		d["trade_note"] != "操作B" || d["tags"] != "t1,t2" {
		t.Fatalf("diary = %v", d)
	}
	row, _ = svc.Get(ctx, "20260106")
	if row["diary"].(map[string]any)["reflect"] != "反思C" {
		t.Fatalf("diary2 = %v", row)
	}
}

func TestImportValidation(t *testing.T) {
	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	if _, err := svc.Import(ctx, ImportInput{}); err == nil {
		t.Fatal("空 rows 应 400")
	}
	if _, err := svc.Import(ctx, ImportInput{Rows: []map[string]any{{"foo": "bar"}}}); err == nil {
		t.Fatal("无有效行应 400")
	}
	// 结构化行直接导入。
	n, err := svc.Import(ctx, ImportInput{Rows: []map[string]any{{"date": "20260107", "mood": "warm"}}})
	if err != nil || n != 1 {
		t.Fatalf("import = %d, %v", n, err)
	}
}

func TestAutoFillMergesOverviewAndAmount(t *testing.T) {
	svc, _ := newTestService(t, func(context.Context, string) map[string]any {
		return map[string]any{"zt_count": 5, "dt_count": 1, "seal_rate": 80.0, "total_amount": 111.0}
	})
	row := svc.AutoFill(context.Background(), "20260105")
	if row["zt_count"] != 5 || row["total_amount"] != 111.0 {
		t.Fatalf("auto fill = %v", row)
	}
}
