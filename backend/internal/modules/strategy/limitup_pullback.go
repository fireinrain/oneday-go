package strategy

import (
	"context"
	"strings"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	sbase "github.com/fireinrain/fight-for-stock/backend/internal/strategy"
)

const pullbackName = "limit-up-pullback"

// LimitUpPullback 是涨停缩量回调策略。
type LimitUpPullback struct {
	store *store.Store
}

// NewLimitUpPullback 创建策略。
func NewLimitUpPullback(st *store.Store) *LimitUpPullback { return &LimitUpPullback{store: st} }

// Name 实现 sbase.Strategy。
func (m *LimitUpPullback) Name() string { return pullbackName }

type upEntry struct {
	date string
	row  map[string]any
}

// Run 生成回调信号。
func (m *LimitUpPullback) Run(ctx context.Context, from, to string, params map[string]any) ([]sbase.Signal, error) {
	maxGap := sbase.ParamInt(params, "max_gap", 4)
	pullMin := sbase.ParamFloat(params, "pull_min", -12)
	volMax := sbase.ParamFloat(params, "vol_max", 0.65)
	avgVolMax := sbase.ParamFloat(params, "avg_vol_max", 0.85)
	minAmount := sbase.ParamFloat(params, "min_amount", 200_000_000)
	boardMax := sbase.ParamInt(params, "board_max", 2)
	requireStaple := paramBool(params, "require_staple", true)
	allowChoppy := paramBool(params, "allow_choppy", false)
	topN := sbase.ParamInt(params, "top_n", 30)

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

	luMap := make(map[string][]map[string]any, len(allDates))
	brMap := make(map[string][]map[string]any, len(allDates))
	dnMap := make(map[string][]map[string]any, len(allDates))
	for _, dx := range allDates {
		if luMap[dx], err = m.store.GetPool(ctx, store.PoolLimitUp, dx, dx); err != nil {
			return nil, err
		}
		if brMap[dx], err = m.store.GetPool(ctx, store.PoolBreak, dx, dx); err != nil {
			return nil, err
		}
		if dnMap[dx], err = m.store.GetPool(ctx, store.PoolLimitDown, dx, dx); err != nil {
			return nil, err
		}
	}

	upByCode := make(map[string][]upEntry)
	upOrder := make([]string, 0)
	for _, dx := range allDates {
		for _, x := range luMap[dx] {
			code := dbval.String(x, "code")
			if !sbase.IsTradableBoard(code) {
				continue
			}
			if _, ok := upByCode[code]; !ok {
				upOrder = append(upOrder, code)
			}
			upByCode[code] = append(upByCode[code], upEntry{date: dx, row: x})
		}
	}

	firstIdx := indexOf(allDates, dates[0])
	codes := make([]string, 0, len(upOrder))
	for _, code := range upOrder {
		ups := upByCode[code]
		if len(ups) > 0 && indexOf(allDates, ups[len(ups)-1].date) >= firstIdx-maxGap-1 {
			codes = append(codes, code)
		}
	}

	winStart := allDates[0]
	if t, err := timeutil.ParseDate(allDates[0]); err == nil {
		winStart = t.AddDate(0, 0, -20).Format(timeutil.DateLayout)
	}
	klineMap, err := m.store.KlineSeriesMany(ctx, codes, winStart, allDates[len(allDates)-1])
	if err != nil {
		return nil, err
	}
	posOf := make(map[string]map[string]int, len(klineMap))
	for code, kl := range klineMap {
		pos := make(map[string]int, len(kl))
		for i, r := range kl {
			pos[dbval.String(r, "date")] = i
		}
		posOf[code] = pos
	}

	luCodesD := make(map[string]map[string]bool, len(luMap))
	for dx, rows := range luMap {
		set := make(map[string]bool, len(rows))
		for _, r := range rows {
			set[dbval.String(r, "code")] = true
		}
		luCodesD[dx] = set
	}

	signals := make([]sbase.Signal, 0)
	for _, d := range dates {
		env, err := poolEnv(ctx, m.store, d, luMap, brMap, dnMap, allDates)
		if err != nil {
			return nil, err
		}
		todayLU := luCodesD[d]

		for _, code := range upOrder {
			if todayLU[code] {
				continue // 当日仍涨停则非回调
			}
			ups := upByCode[code]
			last := -1
			for i, u := range ups {
				if u.date < d {
					last = i
				}
			}
			if last < 0 {
				continue
			}
			ref := ups[last]
			kl := klineMap[code]
			if len(kl) == 0 {
				continue
			}
			pos := posOf[code]
			gi, ok1 := pos[ref.date]
			di, ok2 := pos[d]
			if !ok1 || !ok2 {
				continue
			}
			gap := di - gi
			if gap <= 0 || gap > maxGap {
				continue
			}

			kr, kt := kl[gi], kl[di]
			refVol := kfloat(kr, "volume")
			if refVol <= 0 {
				continue
			}
			krClose := kfloat(kr, "close")
			ktClose := kfloat(kt, "close")
			if krClose == 0 {
				continue
			}
			pullChg := numutil.Round((ktClose/krClose-1)*100, 2)
			if pullChg >= -0.5 {
				continue
			}

			seg := kl[gi+1 : di+1]
			ratios := make([]float64, 0, len(seg))
			for _, r := range seg {
				ratios = append(ratios, kfloat(r, "volume")/refVol)
			}
			volRatio := ratios[len(ratios)-1]
			avgRatio := numutil.Round(avg(ratios), 3)

			upChg := 0.0
			if di > 0 {
				prevClose := kfloat(kl[di-1], "close")
				if prevClose != 0 {
					upChg = numutil.Round((ktClose/prevClose-1)*100, 2)
				}
			}

			ktHigh, ktLow := kfloat(kt, "high"), kfloat(kt, "low")
			ktOpen := kfloat(kt, "open")
			rng := ktHigh - ktLow
			lowerShadow := 0.0
			doji := 1.0
			if rng > 0 {
				lowerShadow = (minFloat(ktOpen, ktClose) - ktLow) / rng
				doji = absF(ktClose-ktOpen) / rng
			}
			broken := ktLow < kfloat(kr, "low")
			deep := pullChg <= pullMin

			name := dbval.String(ref.row, "name")
			consecutive := int(orZero(ref.row["consecutive"]))
			if consecutive == 0 {
				consecutive = 1
			}
			refAmount := dbval.AsFloat(ref.row["amount"])
			if refAmount == nil || *refAmount < minAmount {
				continue
			}
			turn := dbval.AsFloat(ref.row["turnover"])
			turnVal := 0.0
			if turn != nil {
				turnVal = *turn
			}

			rejected, flags := sbase.NegativeCheck(sbase.NegativeInput{
				Code: code, Name: name, IsZT: false,
				Turnover: &turnVal, Amount: refAmount,
				Consecutive: &consecutive, FirstSeal: dbval.AsString(ref.row["first_seal"]),
			})
			if rejected {
				continue
			}

			var (
				mode    string
				confirm string
				score   float64
			)
			envBad := env == "退潮"
			switch {
			case consecutive > boardMax:
				mode, confirm, score = "高位连板·回调(回避)", "连板>=3 回调属接盘高危区，不参与", 40
			case broken:
				mode, confirm, score = "破位回调·缩量失效(回避)", "收盘跌破涨停日最低价，洗盘失败", 40
			case volRatio >= 1.0:
				mode, confirm, score = "放量回调·出货信号(回避)", "回调放量(≥涨停日量)，疑似出货", 40
			case deep:
				mode, confirm, score = "深调破势·回调过深(回避)", "回调幅度超出允许下限", 40
			case !envBad && (allowChoppy || env == "主升" || env == "发酵") &&
				volRatio <= volMax && avgRatio <= avgVolMax:
				stapleOK := upChg >= -0.5 || lowerShadow >= 0.3 || doji <= 0.25
				if requireStaple && !stapleOK {
					continue
				}
				sc := 50.0
				switch consecutive {
				case 1:
					sc += 15
				case 2:
					sc += 12
				default:
					sc += 8
				}
				switch {
				case volRatio <= 0.45:
					sc += 18
				case volRatio <= 0.6:
					sc += 12
				default:
					sc += 6
				}
				switch {
				case pullChg >= -9:
					sc += 10
				case pullChg >= -3:
					sc += 4
				default:
					sc += 2
				}
				if upChg > -1 {
					sc += 6
				}
				if lowerShadow >= 0.3 {
					sc += 5
				}
				if doji <= 0.25 {
					sc += 4
				}
				if st := sbase.SealTimeSeconds(dbval.AsString(ref.row["first_seal"])); st != nil && *st < 1800 {
					sc += 4
				}
				if turn != nil && *turn >= 3 && *turn <= 15 {
					sc += 4
				}
				if env == "主升" {
					sc += 6
				} else if env == "发酵" {
					sc += 3
				}
				score = numutil.Round(minFloat(100, sc), 1)

				staple := ""
				if lowerShadow >= 0.3 || doji <= 0.25 {
					staple = "·企稳"
				}
				base := "连板"
				if consecutive == 1 {
					base = "首板"
				} else if consecutive == 2 {
					base = "二板"
				}
				mode = base + "·缩量回调" + staple
				confirm = "次日竞价不深低开(>-1%)且量能不缩过度可竞价介入；高开>4%不追、跌破回调低点止损。"
			default:
				continue
			}

			signals = append(signals, sbase.Signal{
				Date: d, Code: code, Name: name, Strategy: pullbackName,
				Mode: mode, Price: ktClose, Score: score,
				Tradeable: !strings.Contains(mode, "回避"),
				MetaJSON: sbase.PackMeta(map[string]any{
					"flags": flags, "confirm": confirm, "ref_date": ref.date,
					"consecutive": consecutive, "pullback_pct": pullChg,
					"vol_ratio": numutil.Round(volRatio, 2), "avg_vol_ratio": avgRatio,
					"pct": upChg, "amount": refAmount, "env": env,
				}),
			})
		}
	}
	return truncateSignals(signals, topN, len(dates)), nil
}

// poolEnv 计算某日情绪周期（剔除 ST 的池统计 + 成交额环比）。
func poolEnv(ctx context.Context, st *store.Store, d string,
	luMap, brMap, dnMap map[string][]map[string]any, allDates []string) (string, error) {
	nonST := func(rows []map[string]any) []map[string]any {
		out := make([]map[string]any, 0, len(rows))
		for _, x := range rows {
			if !sbase.IsST(dbval.String(x, "name")) {
				out = append(out, x)
			}
		}
		return out
	}
	lu, br, dn := nonST(luMap[d]), nonST(brMap[d]), nonST(dnMap[d])
	zt, zb, dnN := len(lu), len(br), len(dn)
	attempt := zt + zb
	sealRate := 0.0
	if attempt > 0 {
		sealRate = numutil.Round(float64(zt)/float64(attempt)*100, 1)
	}
	maxHeight := 0
	for _, x := range lu {
		h := int(orZero(x["consecutive"]))
		if h == 0 {
			h = 1
		}
		if h > maxHeight {
			maxHeight = h
		}
	}

	var amtChg *float64
	amtMap, err := st.MarketAmountRange(ctx, allDates[0], allDates[len(allDates)-1])
	if err != nil {
		return "", err
	}
	i := indexOf(allDates, d)
	cur := amtMap[d].TotalAmount
	var pre *float64
	if i > 0 {
		pre = amtMap[allDates[i-1]].TotalAmount
	}
	if cur != nil && pre != nil && *pre != 0 {
		v := numutil.Round(*cur-*pre, 0)
		amtChg = &v
	}
	return sbase.ClassifyCycle(zt, dnN, sealRate, maxHeight, amtChg), nil
}

func paramBool(params map[string]any, key string, def bool) bool {
	if params == nil {
		return def
	}
	if v, ok := params[key].(bool); ok {
		return v
	}
	return def
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
