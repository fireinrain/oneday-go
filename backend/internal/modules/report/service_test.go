package report

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// newTestService 建立临时报告目录：
// 2026/01/05 两份（涨停情绪、5% 强标），2026/01/04 一份，另有 README（应忽略）。
func newTestService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"2026/01/05/每日涨停情绪复盘_stock-skill_2026-01-05_15-30.md":                   "# 涨停\n今日跌停家数很少\n",
		"2026/01/05/涨幅5pct标的分析_stock-closing-5pct-analysis_2026-01-05_15-20.md": "## 5%\n内容\n",
		"2026/01/04/每日龙头战法复盘_long-kong-long_2026-01-04_16-00.md":                "## 龙头\n龙头内容\n",
		"2026/01/05/README.md": "readme\n",
	}
	for rel, content := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewService(Config{Dir: dir}, nil)
	svc.now = func() time.Time { return time.Date(2026, 1, 5, 16, 0, 0, 0, timeutil.CN) }
	return svc
}

func TestClassifyAndDate(t *testing.T) {
	cases := map[string]string{
		"每日涨停情绪复盘_stock-skill_x.md": "stock-skill",
		"涨幅5pct标的分析_x.md":           "closing-5pct",
		"龙头战法_x.md":                 "long-kong-long",
		"无关.md":                     "other",
	}
	for name, want := range cases {
		if got, _ := classify(name); got != want {
			t.Errorf("classify(%s) = %s, want %s", name, got, want)
		}
	}

	if d := dateOf("2026/01/05/a.md", "a"); d != "2026-01-05" {
		t.Errorf("dateOf path = %s", d)
	}
	if d := dateOf("x/a_2025-12-31.md", "a_2025-12-31"); d != "2025-12-31" {
		t.Errorf("dateOf stem = %s", d)
	}
	if d := dateOf("x/a.md", "a"); d != "" {
		t.Errorf("dateOf none = %s", d)
	}

	at := generatedAt("标题_2026-01-05_15-30", time.Date(2026, 1, 1, 0, 0, 0, 0, timeutil.CN))
	if at != "2026-01-05 15:30" {
		t.Errorf("generatedAt = %s", at)
	}
}

func TestDays(t *testing.T) {
	svc := newTestService(t)
	data, err := svc.Days(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data["total_days"] != 2 || data["total_reports"] != 3 || data["latest"] != "2026-01-05" {
		t.Fatalf("days = %v / %v / %v", data["total_days"], data["total_reports"], data["latest"])
	}
	days := data["days"].([]*dayGroup)
	if len(days) != 2 || days[0].Date != "2026-01-05" || days[0].Count != 2 {
		t.Fatalf("days = %+v", days)
	}
	// kinds 按 order 排序：涨停情绪(10) 在 5% 强标(20) 前。
	if days[0].Kinds[0]["kind"] != "stock-skill" || days[0].Kinds[1]["kind"] != "closing-5pct" {
		t.Fatalf("kinds = %v", days[0].Kinds)
	}
	if data["source"] != "local" {
		t.Fatalf("source = %v", data["source"])
	}
	missing := data["missing"].([]map[string]any)
	// 2026-01-05(周一) 有报告；缺的是之前的 6 个工作日。
	if len(missing) != 6 || missing[0]["date"] != "2026-01-02" {
		t.Fatalf("missing = %v", missing)
	}
}

func TestDay(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	data, err := svc.Day(ctx, "2026-01-05")
	if err != nil {
		t.Fatal(err)
	}
	reports := data["reports"].([]map[string]any)
	if len(reports) != 2 || reports[0]["kind"] != "stock-skill" {
		t.Fatalf("reports = %v", reports)
	}

	if _, err := svc.Day(ctx, "2026/01/05"); err == nil {
		t.Fatal("日期格式错误应 400")
	}
	if _, err := svc.Day(ctx, "2026-01-03"); err == nil {
		t.Fatal("无报告应 404")
	}
}

func TestContent(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	name := "每日涨停情绪复盘_stock-skill_2026-01-05_15-30.md"

	data, err := svc.Content(ctx, "2026-01-05", name)
	if err != nil {
		t.Fatal(err)
	}
	if data["kind"] != "stock-skill" || data["generated_at"] != "2026-01-05 15:30" {
		t.Fatalf("content = %v", data)
	}
	if data["content"] != "# 涨停\n今日跌停家数很少\n" {
		t.Fatalf("content = %q", data["content"])
	}
	if data["lines"] != 3 || data["chars"] == 0 {
		t.Fatalf("lines=%v chars=%v", data["lines"], data["chars"])
	}

	// 路径穿越/非法文件名。
	for _, bad := range []string{"../x.md", "sub/x.md", "x.txt", "..", `a\b.md`} {
		if _, err := svc.Content(ctx, "2026-01-05", bad); err == nil {
			t.Errorf("name %q 应被拒绝", bad)
		}
	}
	if _, err := svc.Content(ctx, "bad", name); err == nil {
		t.Fatal("日期非法应 400")
	}
	if _, err := svc.Content(ctx, "2026-01-05", "不存在.md"); err == nil {
		t.Fatal("不存在应 404")
	} else if ae, ok := apperr.As(err); !ok || ae.Status != 404 {
		t.Fatalf("err = %v", err)
	}
}

func TestSearch(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	data, err := svc.Search(ctx, "跌停", 30)
	if err != nil {
		t.Fatal(err)
	}
	if data["total"] != 1 {
		t.Fatalf("total = %v", data["total"])
	}
	hits := data["date_hits"].(map[string]int)
	if hits["2026-01-05"] != 1 {
		t.Fatalf("date_hits = %v", hits)
	}
	items := data["items"].([]map[string]any)
	if len(items) != 1 || items[0]["kind"] != "stock-skill" {
		t.Fatalf("items = %v", items)
	}

	// limit 只截断 items，不截断 total/date_hits。
	limited, _ := svc.Search(ctx, "内容", 1)
	if limited["total"] != 2 || len(limited["items"].([]map[string]any)) != 1 {
		t.Fatalf("limited = %v", limited)
	}

	empty, _ := svc.Search(ctx, "   ", 30)
	if empty["total"] != 0 {
		t.Fatalf("empty = %v", empty)
	}
	if _, err := svc.Search(ctx, "x", 0); err == nil {
		t.Fatal("limit 越界应 422")
	}
}
