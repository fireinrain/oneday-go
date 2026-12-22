package strategy

import (
	"context"
	"sort"
	"strings"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	sbase "github.com/fireinrain/fight-for-stock/backend/internal/strategy"
)

const longKongLongName = "long-kong-long"

const (
	envHot     = "主升"
	envFerment = "发酵"
	envChoppy  = "震荡"
	envEbb     = "退潮"
)

// LongKongLong 是龙空龙策略（有龙做龙，无龙空仓）。
type LongKongLong struct {
	store *store.Store
}

// NewLongKongLong 创建策略。
func NewLongKongLong(st *store.Store) *LongKongLong { return &LongKongLong{store: st} }

// Name 实现 sbase.Strategy。
func (m *LongKongLong) Name() string { return longKongLongName }

// leaderInfo 是定龙结果。
type leaderInfo struct {
	Height   int
	Unique   bool
	Ladder   int
	Industry string
}

// Run 生成龙空龙信号。
func (m *LongKongLong) Run(ctx context.Context, from, to string, params map[string]any) ([]sbase.Signal, error) {
	minHeight := sbase.ParamInt(params, "min_height", 3)
	breadthMin := sbase.ParamInt(params, "breadth_min", 2)
	maxPerDay := sbase.ParamInt(params, "max_per_day", 3)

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

	prior := make([]string, 0)
	for _, d := range allDates {
		if d < dates[0] {
			prior = append(prior, d)
		}
	}
	startQ := dates[0]
	if len(prior) > 0 {
		startQ = prior[len(prior)-1]
	}
	amt, err := m.store.MarketAmountRange(ctx, startQ, dates[len(dates)-1])
	if err != nil {
		return nil, err
	}
	var prevAmount *float64
	if startQ != dates[0] {
		if a, ok := amt[startQ]; ok {
			prevAmount = a.TotalAmount
		}
	}

	signals := make([]sbase.Signal, 0)
	for _, d := range dates {
		lu, err := m.store.GetPool(ctx, store.PoolLimitUp, d, d)
		if err != nil {
			return nil, err
		}
		br, err := m.store.GetPool(ctx, store.PoolBreak, d, d)
		if err != nil {
			return nil, err
		}
		dt, err := m.store.GetPool(ctx, store.PoolLimitDown, d, d)
		if err != nil {
			return nil, err
		}

		ztLU, dn, sealRate, maxHeight := envStats(lu, br, dt)

		var amount *float64
		if a, ok := amt[d]; ok {
			amount = a.TotalAmount
		}
		var chg *float64
		if amount != nil && prevAmount != nil {
			v := numutil.Round(*amount-*prevAmount, 1)
			chg = &v
		}
		if amount != nil {
			prevAmount = amount
		}

		env := sbase.ClassifyCycle(len(ztLU), dn, sealRate, maxHeight, chg)
		leader, info := m.pickLeader(ctx, ztLU)

		qualified := leader != nil && info.Height >= minHeight &&
			(info.Unique || info.Ladder >= 3) && info.Ladder >= breadthMin

		day := make([]sbase.Signal, 0, 3)
		if (env == envHot || env == envFerment) && qualified {
			h := info.Height
			bc := int(dbval.OrZero(dbval.Float(leader, "break_count")))
			if bc >= 1 {
				day = append(day, longSignal(d, leader, "龙·分歧转一致回封",
					86+float64(min(h, 5))*2,
					"龙头炸板后回封=分歧转一致，次日承接确认则介入", env, &info))
			} else {
				extra := 0.0
				if info.Unique {
					extra = 4
				}
				day = append(day, longSignal(d, leader, "龙·总龙头主升",
					80+float64(min(h, 5))*2+extra,
					"身位最高且唯一/梯队完整，主升期重仓，不加仓不T", env, &info))
			}
			// 启动期试错：2 板烂板回封。
			for _, x := range ztLU {
				if dbval.String(x, "code") == dbval.String(leader, "code") || !m.tradable(ctx, x) {
					continue
				}
				if int(dbval.OrZero(dbval.Float(x, "consecutive"))) == 2 &&
					int(dbval.OrZero(dbval.Float(x, "break_count"))) >= 1 {
					day = append(day, longSignal(d, x, "龙·弱转强试错", 70,
						"启动/破局期2板烂板回封，次日弱转强确认试错", env, &info))
					break
				}
			}
		} else {
			var mode, reason string
			switch env {
			case envEbb:
				mode, reason = "空·退潮(回避)", "退潮/冰点：强制空仓，不参与跟风与抄底"
			case envChoppy:
				mode, reason = "空·无龙(回避)", "震荡/混沌：无唯一领头羊，空仓等待"
			default:
				mode, reason = "空·无龙(回避)", "主升/发酵但无合格总龙头(身位/唯一性/梯队不达标)，无龙空仓"
			}
			if leader != nil {
				day = append(day, longSignal(d, leader, mode, 40, reason, env, &info))
			}
		}

		sort.SliceStable(day, func(i, j int) bool { return day[i].Score > day[j].Score })
		if len(day) > maxPerDay {
			day = day[:maxPerDay]
		}
		signals = append(signals, day...)
	}
	return signals, nil
}

func envStats(lu, br, dt []map[string]any) (ztLU []map[string]any, dn int, sealRate float64, maxHeight int) {
	ztLU = make([]map[string]any, 0, len(lu))
	for _, x := range lu {
		if !sbase.IsST(dbval.String(x, "name")) {
			ztLU = append(ztLU, x)
		}
	}
	brN := 0
	for _, x := range br {
		if !sbase.IsST(dbval.String(x, "name")) {
			brN++
		}
	}
	for _, x := range dt {
		if !sbase.IsST(dbval.String(x, "name")) {
			dn++
		}
	}
	attempt := len(ztLU) + brN
	if attempt > 0 {
		sealRate = numutil.Round(float64(len(ztLU))/float64(attempt)*100, 1)
	}
	for _, x := range ztLU {
		h := int(dbval.OrZero(dbval.Float(x, "consecutive")))
		if h == 0 {
			h = 1
		}
		if h > maxHeight {
			maxHeight = h
		}
	}
	return ztLU, dn, sealRate, maxHeight
}

func (m *LongKongLong) tradable(ctx context.Context, x map[string]any) bool {
	rejected, _ := sbase.NegativeCheck(sbase.NegativeInput{
		Code: dbval.String(x, "code"), Name: dbval.String(x, "name"), IsZT: true,
		BreakCount: asIntPtr(x["break_count"]), Turnover: dbval.AsFloat(x["turnover"]),
		FloatMV: dbval.AsFloat(x["float_mv"]), Amount: dbval.AsFloat(x["amount"]),
		Consecutive: asIntPtr(x["consecutive"]), FirstSeal: dbval.AsString(x["first_seal"]),
	})
	return !rejected
}

// pickLeader 定龙：身位最高，其次封板最早、成交额最大；并统计唯一性与梯队。
func (m *LongKongLong) pickLeader(ctx context.Context, lu []map[string]any) (map[string]any, leaderInfo) {
	cands := make([]map[string]any, 0, len(lu))
	for _, x := range lu {
		if m.tradable(ctx, x) {
			cands = append(cands, x)
		}
	}
	if len(cands) == 0 {
		return nil, leaderInfo{}
	}

	sort.SliceStable(cands, func(i, j int) bool {
		hi, hj := int(dbval.OrZero(dbval.Float(cands[i], "consecutive"))),
			int(dbval.OrZero(dbval.Float(cands[j], "consecutive")))
		if hi != hj {
			return hi > hj
		}
		si, sj := 1e9, 1e9
		if v := sbase.SealTimeSeconds(dbval.AsString(cands[i]["first_seal"])); v != nil {
			si = float64(*v)
		}
		if v := sbase.SealTimeSeconds(dbval.AsString(cands[j]["first_seal"])); v != nil {
			sj = float64(*v)
		}
		if si != sj {
			return si < sj
		}
		return dbval.OrZero(dbval.Float(cands[i], "amount")) > dbval.OrZero(dbval.Float(cands[j], "amount"))
	})

	leader := cands[0]
	h := int(dbval.OrZero(dbval.Float(leader, "consecutive")))
	if h == 0 {
		h = 1
	}
	same := 0
	for _, x := range cands {
		hh := int(dbval.OrZero(dbval.Float(x, "consecutive")))
		if hh == 0 {
			hh = 1
		}
		if hh == h {
			same++
		}
	}
	ind := dbval.String(leader, "industry")
	ladder := 0
	for _, x := range cands {
		if dbval.String(x, "industry") == ind {
			ladder++
		}
	}
	return leader, leaderInfo{Height: h, Unique: same == 1, Ladder: ladder, Industry: ind}
}

func longSignal(d string, x map[string]any, mode string, score float64,
	confirm, env string, info *leaderInfo) sbase.Signal {
	consecutive := x["consecutive"]
	unique, ladder, industry := any(nil), any(nil), any(dbval.String(x, "industry"))
	if info != nil {
		if info.Height != 0 {
			consecutive = int64(info.Height)
		}
		unique = info.Unique
		ladder = info.Ladder
		if info.Industry != "" {
			industry = info.Industry
		}
	}
	var turnover any
	if v := dbval.AsFloat(x["turnover"]); v != nil && *v != 0 {
		turnover = numutil.Round(*v, 2)
	}

	return sbase.Signal{
		Date: d, Code: dbval.String(x, "code"), Name: dbval.String(x, "name"),
		Strategy: longKongLongName, Mode: mode,
		Price:     dbval.OrZero(dbval.AsFloat(x["price"])),
		Score:     numutil.Round(minFloat(100, score), 1),
		Tradeable: !strings.Contains(mode, "回避"),
		MetaJSON: sbase.PackMeta(map[string]any{
			"confirm": confirm, "env": env, "consecutive": consecutive,
			"unique": unique, "ladder": ladder, "industry": industry,
			"break_count": x["break_count"], "turnover": turnover,
			"amount": x["amount"], "first_seal": x["first_seal"],
		}),
	}
}
