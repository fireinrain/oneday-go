package strategy

import (
	"context"
	"sort"
	"strings"

	"github.com/fireinrain/fight-for-stock/backend/internal/modules/xuanxue"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	sbase "github.com/fireinrain/fight-for-stock/backend/internal/strategy"
)

const xuanxueWxName = "xuanxue-wuxing"

var wxSet = []string{"金", "木", "水", "火", "土"}

var favorableJieqi = map[string]bool{
	"立春": true, "雨水": true, "惊蛰": true, "春分": true,
	"谷雨": true, "小暑": true, "霜降": true, "冬至": true,
}

var mercuryRetrograde2026 = [][2]string{
	{"20260226", "20260320"},
	{"20260629", "20260723"},
	{"20261024", "20261113"},
}

var lunarDayMap = map[string]int{
	"初一": 1, "初二": 2, "初三": 3, "初四": 4, "初五": 5,
	"初六": 6, "初七": 7, "初八": 8, "初九": 9, "初十": 10,
	"十一": 11, "十二": 12, "十三": 13, "十四": 14, "十五": 15,
	"十六": 16, "十七": 17, "十八": 18, "十九": 19, "二十": 20,
	"廿一": 21, "廿二": 22, "廿三": 23, "廿四": 24, "廿五": 25,
	"廿六": 26, "廿七": 27, "廿八": 28, "廿九": 29, "三十": 30,
}

// XuanxueWuxing 是玄学黄道五行策略。
type XuanxueWuxing struct {
	store *store.Store
}

// NewXuanxueWuxing 创建策略。
func NewXuanxueWuxing(st *store.Store) *XuanxueWuxing { return &XuanxueWuxing{store: st} }

// Name 实现 sbase.Strategy。
func (m *XuanxueWuxing) Name() string { return xuanxueWxName }

// Run 生成玄学五行信号。
func (m *XuanxueWuxing) Run(ctx context.Context, from, to string, params map[string]any) ([]sbase.Signal, error) {
	minAmount := sbase.ParamFloat(params, "min_amount", 300_000_000)
	topN := sbase.ParamInt(params, "top_n", 30)
	useMoon := paramBool(params, "use_moon", true)
	useJieqi := paramBool(params, "use_jieqi", true)
	useMercury := paramBool(params, "use_mercury", true)
	avoidOnXiong := paramBool(params, "avoid_on_xiong", true)

	from = strings.ReplaceAll(from, "-", "")
	to = strings.ReplaceAll(to, "-", "")

	allDates, err := m.store.PoolDates(ctx)
	if err != nil {
		return nil, err
	}
	dates := make([]string, 0, len(allDates))
	for _, d := range allDates {
		if from <= d && d <= to {
			dates = append(dates, d)
		}
	}
	if len(dates) == 0 {
		return []sbase.Signal{}, nil
	}

	signals := make([]sbase.Signal, 0)
	for _, d := range dates {
		cal, err := xuanxue.Daily(d)
		if err != nil {
			continue
		}
		attackWx := cal["attack_wx"].([]string)
		avoidWx := cal["avoid_wx"].([]string)
		jianchu := dbval.AsString(cal["jianchu"])
		jcGrade := dbval.AsString(cal["jianchu_grade"])
		dayWx := dbval.AsString(cal["day_wx"])
		dayGanzhi := dbval.AsString(cal["day_ganzhi"])

		moonAdj := moonAdj(cal, useMoon)
		jieqiAdj := jieqiAdj(cal, useJieqi)
		mercuryAdj := mercuryAdj(d, useMercury)
		envMult := moonAdj * jieqiAdj * mercuryAdj

		ztRows, err := m.store.GetPool(ctx, store.PoolLimitUp, d, d)
		if err != nil {
			return nil, err
		}
		snRows, err := m.store.MarketSnapshot(ctx, d)
		if err != nil {
			return nil, err
		}

		cand := make(map[string]map[string]any)
		order := make([]string, 0)
		for _, r := range ztRows {
			code := dbval.String(r, "code")
			if code == "" || !sbase.IsAShare(code) {
				continue
			}
			if _, ok := cand[code]; !ok {
				order = append(order, code)
			}
			cand[code] = map[string]any{
				"code": code, "name": dbval.AsString(r["name"]),
				"industry": dbval.AsString(r["industry"]),
				"wx":       xuanxue.IndustryWX(dbval.AsString(r["industry"])),
				"pct":      dbval.OrZero(dbval.AsFloat(r["pct"])),
				"amount":   dbval.OrZero(dbval.AsFloat(r["amount"])),
				"turnover": dbval.OrZero(dbval.AsFloat(r["turnover"])),
				"price":    dbval.OrZero(dbval.AsFloat(r["price"])),
				"src":      "zt",
			}
		}

		snMap := make(map[string]string)
		for _, r := range snRows {
			code := dbval.String(r, "code")
			if code == "" || !sbase.IsAShare(code) {
				continue
			}
			name := strings.TrimSpace(dbval.AsString(r["name"]))
			upper := strings.ToUpper(name)
			if strings.HasPrefix(upper, "ST") || strings.HasPrefix(upper, "*ST") {
				continue
			}
			snMap[code] = name
		}

		wxCnt := make(map[string]int)
		for _, c := range cand {
			if wx := dbval.AsString(c["wx"]); wx != "" {
				wxCnt[wx]++
			}
		}
		totZT := 0
		for _, n := range wxCnt {
			totZT += n
		}
		strongWx := make([]string, 0, len(wxSet))
		if totZT > 0 {
			for _, w := range wxSet {
				if float64(wxCnt[w])/float64(totZT) > 0.2 {
					strongWx = append(strongWx, w)
				}
			}
			sort.SliceStable(strongWx, func(i, j int) bool { return wxCnt[strongWx[i]] > wxCnt[strongWx[j]] })
		}

		for _, code := range order {
			c := cand[code]
			amount := dbval.OrZero(dbval.AsFloat(c["amount"]))
			if amount < minAmount {
				continue
			}
			wx := dbval.AsString(c["wx"])
			if wx == "" {
				continue
			}
			name := dbval.AsString(c["name"])
			if name == "" {
				if n, ok := snMap[code]; ok {
					name = n
				} else {
					name = code
				}
			}

			tier, mode := classifyWx(wx, attackWx, avoidWx, strongWx,
				jianchu, jcGrade, envMult, avoidOnXiong)
			if mode == "" {
				continue
			}

			score := numutil.Round(mathMin(100, wzBaseScore(tier)*envMult), 1)
			signals = append(signals, sbase.Signal{
				Date: d, Code: code, Name: name, Strategy: xuanxueWxName, Mode: mode,
				Price: dbval.OrZero(dbval.AsFloat(c["price"])), Score: score,
				Tradeable: true,
				MetaJSON: sbase.PackMeta(map[string]any{
					"wx": wx, "tier": tier, "day_ganzhi": dayGanzhi, "day_wx": dayWx,
					"jianchu": jianchu, "jianchu_grade": jcGrade,
					"attack_wx":   strings.Join(attackWx, ","),
					"strong_wx":   strings.Join(strongWx, ","),
					"moon_adj":    numutil.Round(moonAdj, 2),
					"jieqi_adj":   numutil.Round(jieqiAdj, 2),
					"mercury_adj": numutil.Round(mercuryAdj, 2),
					"env_mult":    numutil.Round(envMult, 2),
					"industry":    dbval.AsString(c["industry"]),
				}),
			})
		}
	}
	return truncateSignals(signals, topN, len(dates)), nil
}

// classifyWx 返回 (tier, mode)；mode 为空表示不出信号。
func classifyWx(wx string, attack, avoid, strong []string,
	jianchu, jcGrade string, envMult float64, avoidOnXiong bool) (int, string) {
	if avoidOnXiong && jcGrade == "凶" {
		if containsStringSlice(avoid, wx) {
			return 4, "黄道避险·建除凶日x五行死囚"
		}
		return 4, "黄道避险·建除凶日"
	}
	if jcGrade == "凶" && envMult < 0.5 {
		return 4, "黄道避险·多重不利叠加"
	}
	if containsStringSlice(attack, wx) && containsStringSlice(strong, wx) {
		return 0, "五行共振·天时地利双击"
	}
	if containsStringSlice(attack, wx) {
		return 1, "五行共振·日历宜攻"
	}
	if containsStringSlice(strong, wx) {
		return 2, "五行共振·盘面顺势"
	}
	if envMult >= 0.5 {
		return 3, "五行随缘·持仓观察"
	}
	return 3, ""
}

func wzBaseScore(tier int) float64 {
	switch tier {
	case 0:
		return 85
	case 1:
		return 70
	case 2:
		return 55
	case 3:
		return 35
	default:
		return 10
	}
}

func moonAdj(cal map[string]any, enabled bool) float64 {
	if !enabled {
		return 1
	}
	ld := dbval.AsString(cal["lunar_day"])
	if ld == "" {
		return 1
	}
	dayNum, ok := lunarDayMap[ld]
	if !ok {
		dayNum = 15
	}
	if dayNum >= 14 && dayNum <= 16 {
		return 0.85
	}
	if dayNum >= 28 || dayNum <= 3 {
		return 1.10
	}
	return 1
}

func jieqiAdj(cal map[string]any, enabled bool) float64 {
	if !enabled {
		return 1
	}
	if favorableJieqi[dbval.AsString(cal["prev_jieqi"])] || favorableJieqi[dbval.AsString(cal["next_jieqi"])] {
		return 1.12
	}
	return 1
}

func mercuryAdj(date string, enabled bool) float64 {
	if !enabled {
		return 1
	}
	for _, r := range mercuryRetrograde2026 {
		if r[0] <= date && date <= r[1] {
			return 0.80
		}
	}
	return 1
}

func containsStringSlice(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
