package strategy

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/modules/xuanxue"
	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func TestClassifyWx(t *testing.T) {
	attack, avoid, strong := []string{"火"}, []string{"水"}, []string{"火", "木"}

	if tier, mode := classifyWx("水", attack, avoid, strong, "破", "凶", 1.0, true); tier != 4 || mode != "黄道避险·建除凶日x五行死囚" {
		t.Errorf("凶+死囚 = %d %s", tier, mode)
	}
	if tier, mode := classifyWx("火", attack, avoid, strong, "破", "凶", 1.0, true); tier != 4 || mode != "黄道避险·建除凶日" {
		t.Errorf("凶 = %d %s", tier, mode)
	}
	if tier, mode := classifyWx("火", attack, avoid, strong, "破", "凶", 0.4, false); tier != 4 || mode != "黄道避险·多重不利叠加" {
		t.Errorf("多重不利 = %d %s", tier, mode)
	}
	if tier, mode := classifyWx("火", attack, avoid, strong, "成", "吉", 1.0, true); tier != 0 || mode != "五行共振·天时地利双击" {
		t.Errorf("共振 = %d %s", tier, mode)
	}
	if tier, _ := classifyWx("火", attack, avoid, []string{"木"}, "成", "吉", 1.0, true); tier != 1 {
		t.Errorf("宜攻 = %d", tier)
	}
	if tier, _ := classifyWx("木", attack, avoid, strong, "成", "吉", 1.0, true); tier != 2 {
		t.Errorf("盘面强 = %d", tier)
	}
	if tier, mode := classifyWx("金", attack, avoid, strong, "平", "平", 0.6, true); tier != 3 || mode == "" {
		t.Errorf("随缘 = %d %s", tier, mode)
	}
	if tier, mode := classifyWx("金", attack, avoid, strong, "平", "平", 0.4, true); tier != 3 || mode != "" {
		t.Errorf("低环境随缘应无 mode = %d %s", tier, mode)
	}
}

func TestMoonJieqiMercury(t *testing.T) {
	if v := moonAdj(map[string]any{"lunar_day": "十五"}, true); v != 0.85 {
		t.Errorf("满月 = %v", v)
	}
	if v := moonAdj(map[string]any{"lunar_day": "初二"}, true); v != 1.10 {
		t.Errorf("新月 = %v", v)
	}
	if v := moonAdj(map[string]any{"lunar_day": "初十"}, true); v != 1 {
		t.Errorf("平日 = %v", v)
	}
	if v := moonAdj(map[string]any{"lunar_day": "十五"}, false); v != 1 {
		t.Errorf("关闭 = %v", v)
	}

	if v := jieqiAdj(map[string]any{"prev_jieqi": "立春"}, true); v != 1.12 {
		t.Errorf("节气 = %v", v)
	}
	if v := jieqiAdj(map[string]any{"next_jieqi": "冬至"}, true); v != 1.12 {
		t.Errorf("节气 = %v", v)
	}
	if v := jieqiAdj(map[string]any{"prev_jieqi": "大暑"}, true); v != 1 {
		t.Errorf("普通节气 = %v", v)
	}

	if v := mercuryAdj("20260701", true); v != 0.80 {
		t.Errorf("水逆 = %v", v)
	}
	if v := mercuryAdj("20260724", true); v != 1 {
		t.Errorf("非水逆 = %v", v)
	}
	if v := mercuryAdj("20260701", false); v != 1 {
		t.Errorf("关闭 = %v", v)
	}

	if wzBaseScore(0) != 85 || wzBaseScore(4) != 10 || wzBaseScore(99) != 10 {
		t.Error("base score")
	}
}

func TestXuanxueWuxingRun(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	wxKeys := make([]string, 0, len(xuanxue.IndustryWXMap))
	for k := range xuanxue.IndustryWXMap {
		wxKeys = append(wxKeys, k)
	}
	sort.Strings(wxKeys)
	industry := wxKeys[0]
	wx := xuanxue.IndustryWX(industry)

	if _, err := db.Exec(`INSERT INTO limit_up_pool(date, code, name, industry, amount, price) VALUES
		('20260105','600000','甲',?,400000000,10)`, industry); err != nil {
		t.Fatal(err)
	}

	svc := NewService(store.New(db))
	signals, err := svc.RunStrategy(context.Background(), "xuanxue-wuxing", "20260105", "20260105", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 1 {
		t.Fatalf("signals = %d, want 1: %+v", len(signals), signals)
	}
	sig := signals[0]
	if !strings.Contains(sig.MetaJSON, `"wx":"`+wx+`"`) ||
		!strings.Contains(sig.MetaJSON, `"strong_wx":"`+wx+`"`) {
		t.Fatalf("meta = %s", sig.MetaJSON)
	}
	if sig.Mode == "" || sig.Score <= 0 {
		t.Fatalf("signal = %+v", sig)
	}

	// 成交额不足 → 无信号。
	if _, err := db.Exec(`UPDATE limit_up_pool SET amount = 100000000`); err != nil {
		t.Fatal(err)
	}
	empty, err := svc.RunStrategy(context.Background(), "xuanxue-wuxing", "20260105", "20260105", nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty = %v, %v", empty, err)
	}
}
