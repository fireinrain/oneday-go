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

const stockSkillName = "stock-skill"

// StockSkill 是短线情绪四大形态策略。
type StockSkill struct {
	store *store.Store
}

// NewStockSkill 创建策略。
func NewStockSkill(st *store.Store) *StockSkill { return &StockSkill{store: st} }

// Name 实现 sbase.Strategy。
func (m *StockSkill) Name() string { return stockSkillName }

type skillCandidate struct {
	x    map[string]any
	isZT bool
}

// Run 生成四形态信号（互斥，取最高分）。
func (m *StockSkill) Run(ctx context.Context, from, to string, params map[string]any) ([]sbase.Signal, error) {
	minAmount := sbase.ParamFloat(params, "min_amount", 300_000_000)
	weakTurnover := sbase.ParamFloat(params, "weak_turnover", 10)
	weakBreak := sbase.ParamInt(params, "weak_break", 1)
	leaderRank := sbase.ParamInt(params, "leader_amt_rank", 5)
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
	if len(dates) < 2 {
		return []sbase.Signal{}, nil
	}

	limitUp := make(map[string][]map[string]any, len(dates))
	breaks := make(map[string][]map[string]any, len(dates))
	down := make(map[string][]map[string]any, len(dates))
	for _, d := range dates {
		if limitUp[d], err = m.store.GetPool(ctx, store.PoolLimitUp, d, d); err != nil {
			return nil, err
		}
		if breaks[d], err = m.store.GetPool(ctx, store.PoolBreak, d, d); err != nil {
			return nil, err
		}
		if down[d], err = m.store.GetPool(ctx, store.PoolLimitDown, d, d); err != nil {
			return nil, err
		}
	}

	signals := make([]sbase.Signal, 0)
	for i, d := range dates {
		lu, br, dt := limitUp[d], breaks[d], down[d]
		envBad := len(dt) >= 10 || len(lu) < 20

		prevDate := ""
		if i > 0 {
			prevDate = dates[i-1]
		}
		prevLU := limitUp[prevDate]

		// 候选 = 涨停池 ∪ 炸板池（记录来源，等价于 Python 的 x in lu）。
		cand := make(map[string]*skillCandidate)
		order := make([]string, 0)
		add := func(code string, x map[string]any, isZT bool) {
			if _, ok := cand[code]; ok {
				return
			}
			cand[code] = &skillCandidate{x: x, isZT: isZT}
			order = append(order, code)
		}
		for _, x := range lu {
			code := dbval.String(x, "code")
			if sbase.IsAShare(code) {
				add(code, x, true)
			}
		}
		for _, x := range br {
			code := dbval.String(x, "code")
			if sbase.IsAShare(code) {
				add(code, x, false)
			}
		}

		// 第一遍：负面清单 + 流动性门槛。
		kept := make([]*skillCandidate, 0, len(order))
		keptFlags := make(map[string][]string)
		for _, code := range order {
			ent := cand[code]
			x := ent.x
			amount := dbval.AsFloat(x["amount"])
			rejected, flags := sbase.NegativeCheck(sbase.NegativeInput{
				Code: code, Name: dbval.String(x, "name"), IsZT: ent.isZT,
				BreakCount:  asIntPtr(x["break_count"]),
				Turnover:    dbval.AsFloat(x["turnover"]),
				FloatMV:     dbval.AsFloat(x["float_mv"]),
				Amount:      amount,
				Consecutive: asIntPtr(x["consecutive"]),
				FirstSeal:   dbval.AsString(x["first_seal"]),
				IsBreakPool: !ent.isZT,
			})
			if rejected || amount == nil || *amount < minAmount {
				continue
			}
			kept = append(kept, ent)
			keptFlags[code] = flags
		}

		amtSorted := make([]float64, 0, len(kept))
		for _, ent := range kept {
			amtSorted = append(amtSorted, orZero(ent.x["amount"]))
		}
		sort.Float64s(amtSorted)

		luCodes := make(map[string]bool, len(lu))
		for _, x := range lu {
			luCodes[dbval.String(x, "code")] = true
		}
		brCodes := make(map[string]bool, len(br))
		for _, x := range br {
			brCodes[dbval.String(x, "code")] = true
		}

		for _, ent := range kept {
			x := ent.x
			code := dbval.String(x, "code")
			isZT := ent.isZT
			amount := dbval.AsFloat(x["amount"])
			turnover := orZero(x["turnover"])
			firstSeal := dbval.AsString(x["first_seal"])
			breakCount := asIntPtr(x["break_count"])
			consecutive := asIntPtr(x["consecutive"])
			pct := x["pct"]
			price := x["price"]
			sealTime := sbase.SealTimeSeconds(firstSeal)

			type modeEntry struct {
				score float64
				mode  string
				conf  string
			}
			modes := make([]modeEntry, 0, 4)

			// 形态1：弱转强。
			if !isZT {
				if breakCount != nil && *breakCount >= weakBreak && turnover >= weakTurnover {
					modes = append(modes, modeEntry{
						score: mathMin(100, 55+float64(*breakCount)*8),
						mode:  "弱转强(等待次日竞价)",
						conf:  "次日竞价高开>=3% 或 放量拉板",
					})
				}
			} else if breakCount != nil && *breakCount >= weakBreak && turnover >= weakTurnover {
				modes = append(modes, modeEntry{
					score: mathMin(100, 60+float64(*breakCount)*8),
					mode:  "弱转强(烂板涨停)",
					conf:  "次日竞价高开>=3% 则确认；低开走弱即放弃",
				})
			}

			// 形态2：新龙头卡位。
			if isZT {
				prevHigh := 0
				for _, y := range prevLU {
					if v := int(orZero(y["consecutive"])); v > prevHigh {
						prevHigh = v
					}
				}
				oldBroken := false
				if len(prevLU) > 0 {
					for _, tp := range prevLU {
						if int(orZero(tp["consecutive"])) < prevHigh {
							continue
						}
						tpCode := dbval.String(tp, "code")
						if !luCodes[tpCode] && brCodes[tpCode] {
							oldBroken = true
							break
						}
					}
				}
				if prevHigh >= 3 && oldBroken && sealTime != nil && *sealTime < 1800 {
					modes = append(modes, modeEntry{72, "新龙头卡位", "板块效应扩散,封单坚决则确认"})
				}
			}

			// 形态3：逆市加速。
			if isZT && envBad {
				if sealTime != nil && *sealTime < 900 {
					modes = append(modes, modeEntry{78, "逆市加速", "大盘环境差背景下一字/秒板"})
				} else if strings.HasPrefix(firstSeal, "09") {
					modes = append(modes, modeEntry{65, "逆市加速(早盘封板)", "连续竞价确认承接"})
				}
			}

			// 形态4：高辨识度核心。
			if amount != nil && isZT {
				rank := 1
				for _, a := range amtSorted {
					if a > *amount {
						rank++
					}
				}
				if rank <= leaderRank {
					modes = append(modes, modeEntry{74, "高辨识度核心", "次日放量承接则持有兑现流动性"})
				} else if *amount >= 1.5e9 {
					modes = append(modes, modeEntry{66, "高辨识度核心(大额成交)", "次日不破承接位"})
				}
			}

			if len(modes) == 0 {
				continue
			}
			best := modes[0]
			for _, me := range modes[1:] {
				if me.score > best.score { // max 在平局时取第一个
					best = me
				}
			}
			score := numutil.Round(mathMin(100, best.score), 1)

			var turnoverOut any
			if turnover != 0 {
				turnoverOut = numutil.Round(turnover, 2)
			}
			signals = append(signals, sbase.Signal{
				Date: d, Code: code, Name: dbval.String(x, "name"), Strategy: stockSkillName,
				Mode: best.mode, Price: orZero(price), Score: score,
				Tradeable: !strings.Contains(best.mode, "回避"),
				MetaJSON: sbase.PackMeta(map[string]any{
					"flags": keptFlags[code], "confirm": best.conf,
					"consecutive": consecutive, "break_count": breakCount,
					"turnover": turnoverOut, "pct": pct, "amount": amount, "env_bad": envBad,
				}),
			})
		}
	}
	return truncateSignals(signals, topN, len(dates)), nil
}

func mathMin(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
