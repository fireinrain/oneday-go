package strategy

import (
	"context"
	"math"
	"sort"
	"strings"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
	sbase "github.com/fireinrain/fight-for-stock/backend/internal/strategy"
)

const closing5Name = "closing-5pct"

// Closing5Pct 是收盘涨幅 ≥5% 的四模型信号引擎。
type Closing5Pct struct {
	store *store.Store
}

// NewClosing5Pct 创建策略。
func NewClosing5Pct(st *store.Store) *Closing5Pct { return &Closing5Pct{store: st} }

// Name 实现 sbase.Strategy。
func (m *Closing5Pct) Name() string { return closing5Name }

type close5Candidate struct {
	x   map[string]any
	src string // zt / break / spot
}

// Run 生成信号。
func (m *Closing5Pct) Run(ctx context.Context, from, to string, params map[string]any) ([]sbase.Signal, error) {
	minAmount := sbase.ParamFloat(params, "min_amount", 200_000_000)
	topN := sbase.ParamInt(params, "top_n", 40)
	pctTh := sbase.ParamFloat(params, "pct_th", 5.0)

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
	if len(dates) < 1 {
		return []sbase.Signal{}, nil
	}

	limitUp := make(map[string][]map[string]any, len(dates))
	breaks := make(map[string][]map[string]any, len(dates))
	snaps := make(map[string][]map[string]any, len(dates))
	for _, d := range dates {
		if limitUp[d], err = m.store.GetPool(ctx, store.PoolLimitUp, d, d); err != nil {
			return nil, err
		}
		if breaks[d], err = m.store.GetPool(ctx, store.PoolBreak, d, d); err != nil {
			return nil, err
		}
		if snaps[d], err = m.store.MarketSnapshot(ctx, d); err != nil {
			return nil, err
		}
	}

	signals := make([]sbase.Signal, 0)
	for _, d := range dates {
		cand := make(map[string]*close5Candidate)
		order := make([]string, 0)
		add := func(code string, x map[string]any, src string) {
			if _, ok := cand[code]; ok {
				return
			}
			cand[code] = &close5Candidate{x: x, src: src}
			order = append(order, code)
		}
		for _, x := range limitUp[d] {
			add(dbval.String(x, "code"), x, "zt")
		}
		for _, x := range breaks[d] {
			if orZero(x["pct"]) >= pctTh {
				add(dbval.String(x, "code"), x, "break")
			}
		}
		for _, x := range snaps[d] {
			code := dbval.String(x, "code")
			if _, ok := cand[code]; ok {
				continue
			}
			lim := sbase.LimitPct(code, dbval.String(x, "name"))
			if lim < 10 {
				continue
			}
			pct := orZero(x["pct"])
			if pct >= pctTh && pct < lim-0.5 {
				add(code, x, "spot")
			}
		}

		amtSorted := make([]float64, 0, len(cand))
		for _, c := range cand {
			amtSorted = append(amtSorted, orZero(c.x["amount"]))
		}
		sort.Float64s(amtSorted)

		for _, code := range order {
			ent := cand[code]
			x, src := ent.x, ent.src
			isZT := src == "zt"

			name := dbval.String(x, "name")
			pct := orZero(x["pct"])
			amount := dbval.AsFloat(x["amount"])
			turnover := orZero(x["turnover"])
			floatMV := dbval.AsFloat(x["float_mv"])
			breakCount := asIntPtr(x["break_count"])
			consecutive := asIntPtr(x["consecutive"])
			amplitude := dbval.AsFloat(x["amplitude"])
			price := x["price"]
			firstSeal := dbval.AsString(x["first_seal"])

			if !sbase.IsTradableBoard(code) {
				continue
			}
			if pct < pctTh {
				continue
			}
			rejected, flags := sbase.NegativeCheck(sbase.NegativeInput{
				Code: code, Name: name, IsZT: isZT,
				BreakCount: breakCount, Turnover: &turnover, FloatMV: floatMV,
				Amount: amount, Consecutive: consecutive, FirstSeal: firstSeal,
				IsBreakPool: !isZT,
			})
			if rejected {
				continue
			}
			if amount == nil || *amount < minAmount {
				continue
			}

			var (
				mode    string
				confirm string
				tickSet bool
				score   float64
			)
			set := func(m, cf string, sc float64) {
				tickSet = true
				mode, confirm = m, cf
				if sc > score {
					score = sc
				}
			}

			// 模型4：未封板强势股的负向判定（诱多出货）。
			if !isZT {
				if amplitude != nil && *amplitude >= 10 {
					set("诱多出货(回避)", "次日大概率低开，套牢盘竞压", 20)
				} else if amount != nil && *amount >= 1.5e9 && orZero(amplitude) >= 6 {
					set("诱多出货(回避)", "高位炸板巨量，回避", 15)
				}
			}

			// 大阳未封（炸板池收盘 ≥5%、形态未坏）。
			if !tickSet && !isZT {
				switch {
				case turnover >= 15 && orZero(amount) >= 500_000_000:
					set("大阳强洗(未封板)", "次日竞价高开承接则参与；低开/破分时放弃", 66)
				case turnover >= 8 && orZero(amount) >= 300_000_000:
					set("大阳强洗(未封板)", "次日竞价高开承接则参与；低开破位放弃", 60)
				case orZero(amount) >= 200_000_000:
					set("大阳未封(观察)", "次日需放量承接确认", 50)
				}
			}

			// 模型1：巨量分歧 / 烂板弱转强。
			if !tickSet && isZT {
				if breakCount != nil && *breakCount >= 2 && turnover >= 8 {
					set("烂板弱转强", "次日竞价大幅高开/抢筹则买；平开低走判死刑", 68)
				} else if breakCount != nil && *breakCount == 1 && turnover >= 15 {
					set("烂板弱转强(单次炸板)", "次日竞价验证", 60)
				}
			}

			// 模型2：高辨识度流动性聚光。
			if !tickSet && isZT {
				amtRank := 1
				for _, a := range amtSorted {
					if a > orZero(amount) {
						amtRank++
					}
				}
				if orZero(amount) >= 1.5e9 || amtRank <= 3 {
					set("高辨识度流动性聚光", "次日聚光灯延续,买盘充足", 74)
				} else if turnover >= 10 && orZero(amount) >= 800_000_000 {
					set("高辨识度(充分换手)", "次日承接确认", 62)
				}
			}

			// 模型3：主升缩量 / 温和加速。
			if !tickSet && isZT {
				consec := 0
				if consecutive != nil {
					consec = *consecutive
				}
				seal := sbase.SealTimeSeconds(firstSeal)
				if consec >= 2 && turnover < 15 && seal != nil && *seal < 1800 {
					set("主升温和加速", "次日分时站稳均线上方", 70)
				} else if consec == 1 && turnover < 8 && seal != nil && *seal < 1200 {
					set("一字/缩量首板", "次日需放量承接确认", 55)
				}
			}

			// 兜底：普通涨停。
			if !tickSet && isZT {
				if orZero(amount) >= 600_000_000 {
					set("普通涨停(观察)", "次日竞价走强才考虑", 45)
				}
			}

			if !tickSet {
				continue
			}
			score = numutil.Round(math.Min(100, math.Max(0, score)), 1)
			signals = append(signals, sbase.Signal{
				Date: d, Code: code, Name: name, Strategy: closing5Name,
				Mode: mode, Price: orZero(price), Score: score,
				Tradeable: !strings.Contains(mode, "回避"),
				MetaJSON: sbase.PackMeta(map[string]any{
					"flags": flags, "board": boardName(code), "src": src, "confirm": confirm,
					"pct": pct, "consecutive": consecutive, "break_count": breakCount,
					"turnover": numutil.Round(turnover, 2), "amount": amount, "amplitude": amplitude,
				}),
			})
		}
	}
	return truncateSignals(signals, topN, len(dates)), nil
}

func boardName(code string) string {
	switch {
	case hasPrefixAny(code, "600", "601", "603", "605"):
		return "沪主板"
	case hasPrefixAny(code, "000", "001", "002", "003"):
		return "深主板"
	case hasPrefixAny(code, "300", "301"):
		return "创业板"
	default:
		return "科创板(仅参考)"
	}
}

func hasPrefixAny(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func asIntPtr(v any) *int {
	if f := dbval.AsFloat(v); f != nil {
		n := int(*f)
		return &n
	}
	return nil
}

func orZero(v any) float64 { return dbval.OrZero(dbval.AsFloat(v)) }
