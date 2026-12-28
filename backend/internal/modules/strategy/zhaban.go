package strategy

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	sbase "github.com/fireinrain/oneday-go/backend/internal/strategy"
)

const zhabanName = "zhaban-dip-buy"

const (
	earlySealSec     = 65 * 60
	veryEarlySealSec = 30 * 60
	lateSealSec      = 4*3600 + 35*60
)

// ZhabanDipBuy 是涨停炸板次日低吸策略。
type ZhabanDipBuy struct {
	store Store
}

// NewZhabanDipBuy 创建策略。
func NewZhabanDipBuy(st Store) *ZhabanDipBuy { return &ZhabanDipBuy{store: st} }

// Name 实现 sbase.Strategy。
func (m *ZhabanDipBuy) Name() string { return zhabanName }

// prevBoards d 之前该股连续涨停板数（不含 d）。
func prevBoards(code, d string, luCodesD map[string]map[string]bool, allIdx map[string]int, allDates []string) int {
	i, ok := allIdx[d]
	if !ok {
		return 0
	}
	j, n := i-1, 0
	for j >= 0 && luCodesD[allDates[j]][code] {
		n++
		j--
	}
	return n
}

// Run 生成炸板次日低吸信号。
func (m *ZhabanDipBuy) Run(ctx context.Context, from, to string, params map[string]any) ([]sbase.Signal, error) {
	minAmount := sbase.ParamFloat(params, "min_amount", 100_000_000)
	pctMin := sbase.ParamFloat(params, "pct_min", 2.0)
	boardMax := sbase.ParamInt(params, "board_max", 2)
	tMin := sbase.ParamFloat(params, "t_min", 3.0)
	tMax := sbase.ParamFloat(params, "t_max", 25.0)
	earlySeal := sbase.ParamInt(params, "early_seal", earlySealSec)
	lateSeal := sbase.ParamInt(params, "late_seal", lateSealSec)
	requireAboveVWAP := paramBool(params, "require_above_vwap", true)
	resonanceMinZT := sbase.ParamInt(params, "resonance_min_zt", 2)
	closeStrengthMin, hasCloseStrengthMin := paramFloatOpt(params, "close_strength_min")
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
	allIdx := make(map[string]int, len(allDates))
	for i, d := range allDates {
		allIdx[d] = i
	}
	luCodesD := make(map[string]map[string]bool, len(luMap))
	for dx, rows := range luMap {
		set := make(map[string]bool, len(rows))
		for _, r := range rows {
			set[dbval.String(r, "code")] = true
		}
		luCodesD[dx] = set
	}

	// 行业 → 非 ST 涨停家数（仅窗口内日期）。
	indZT := make(map[string]map[string]int, len(dates))
	for _, dx := range dates {
		cnt := make(map[string]int)
		for _, x := range luMap[dx] {
			if sbase.IsST(dbval.String(x, "name")) {
				continue
			}
			if ind := strings.TrimSpace(dbval.String(x, "industry")); ind != "" {
				cnt[ind]++
			}
		}
		indZT[dx] = cnt
	}

	// 候选：窗口内炸板池的沪深主板/创业板非 ST 票。
	candByCode := make(map[string][]upEntry)
	candOrder := make([]string, 0)
	for _, dx := range dates {
		for _, x := range brMap[dx] {
			code := dbval.String(x, "code")
			if !sbase.IsTradableBoard(code) || sbase.IsST(dbval.String(x, "name")) {
				continue
			}
			if _, ok := candByCode[code]; !ok {
				candOrder = append(candOrder, code)
			}
			candByCode[code] = append(candByCode[code], upEntry{date: dx, row: x})
		}
	}
	if len(candByCode) == 0 {
		return []sbase.Signal{}, nil
	}

	codes := make([]string, 0, len(candByCode))
	for c := range candByCode {
		codes = append(codes, c)
	}
	sortStrings(codes)

	winStart := dates[0]
	if t, err := parseYMD(dates[0]); err == nil {
		winStart = t.AddDate(0, 0, -20).Format("20060102")
	}
	klineMap, err := m.store.KlineSeriesMany(ctx, codes, winStart, dates[len(dates)-1])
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

	signals := make([]sbase.Signal, 0)
	for _, d := range dates {
		env, err := poolEnv(ctx, m.store, d, luMap, brMap, dnMap, allDates)
		if err != nil {
			return nil, err
		}
		for _, code := range candOrder {
			var row map[string]any
			for _, ent := range candByCode[code] {
				if ent.date == d {
					row = ent.row
					break
				}
			}
			if row == nil {
				continue
			}
			kl := klineMap[code]
			pos := posOf[code]
			if len(kl) == 0 || pos == nil {
				continue
			}
			di, ok := pos[d]
			if !ok || di < 5 {
				continue
			}

			kt := kl[di]
			closePx := kfloat(kt, "close")
			if closePx == 0 {
				if v := dbval.AsFloat(row["price"]); v != nil {
					closePx = *v
				}
			}
			if closePx == 0 {
				continue
			}
			prevClose := kfloat(kl[di-1], "close")
			pct := dbval.AsFloat(row["pct"])
			if pct == nil {
				v := numutil.Round(dayPctOf(kt, closePx, prevClose), 2)
				pct = &v
			}
			turnover := dbval.AsFloat(row["turnover"])
			amount := dbval.AsFloat(row["amount"])
			breakCount := dbval.AsFloat(row["break_count"])
			sealSec := sbase.SealTimeSeconds(dbval.AsString(row["first_seal"]))
			name := dbval.String(row, "name")

			ma5Sum := 0.0
			for j := 0; j < 5; j++ {
				ma5Sum += kfloat(kl[di-4+j], "close")
			}
			ma5 := ma5Sum / 5

			vols := make([]float64, 0, 5)
			allNonZero := true
			for j := 0; j < 5; j++ {
				v := kfloat(kl[di-5+j], "volume")
				vols = append(vols, v)
				if v == 0 {
					allNonZero = false
				}
			}
			avg5 := 0.0
			if allNonZero {
				avg5 = avg(vols)
			}
			var vr *float64
			if avg5 > 0 {
				v := numutil.Round(kfloat(kt, "volume")/avg5, 2)
				vr = &v
			}

			kv := kfloat(kt, "volume")
			ka := dbval.AsFloat(kt["amount"])
			var vwap *float64
			if v := dbval.Float(kt, "vwap"); v != nil && *v != 0 {
				vwap = v
			} else if kv > 0 && ka != nil && *ka != 0 {
				v := *ka / kv
				vwap = &v
			}
			aboveVWAP := true
			if vwap != nil {
				aboveVWAP = closePx >= *vwap
			}

			hi, lo := kfloat(kt, "high"), kfloat(kt, "low")
			var closeStrength *float64
			if hi > lo {
				v := (closePx - lo) / (hi - lo)
				closeStrength = &v
			}

			industry := dbval.String(row, "industry")
			var peerZT *int
			if industry != "" {
				n := indZT[d][industry]
				peerZT = &n
			}

			prev := prevBoards(code, d, luCodesD, allIdx, allDates)
			attempt := prev + 1

			turnVal := 0.0
			if turnover != nil {
				turnVal = *turnover
			}
			rejected, flags := sbase.NegativeCheck(sbase.NegativeInput{
				Code: code, Name: name, IsZT: false,
				BreakCount: asIntPtr(row["break_count"]), Turnover: &turnVal,
				FloatMV: dbval.AsFloat(row["float_mv"]), Amount: amount,
				Consecutive: &attempt, FirstSeal: dbval.AsString(row["first_seal"]),
				IsBreakPool: true,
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
				score   float64
			)
			switch {
			case attempt > boardMax:
				mode, confirm, score = "高位炸板·回避", "高位接盘高危区，不参与", 40
			case breakCount != nil && *breakCount >= 3:
				mode, confirm, score = "多次炸板·回避", "反复炸板，分歧过大疑似出货", 40
			case turnover != nil && *turnover > tMax:
				mode, confirm, score = "巨量分歧·回避", "死亡换手(出货信号)", 40
			case turnover != nil && *turnover < tMin:
				mode, confirm, score = "缩量炸板·回避", "无量诱多、筹码断层", 40
			case pct != nil && *pct < pctMin:
				mode, confirm, score = "弱势炸板·回避", "承接不足(A 杀风险)", 40
			case closePx < ma5:
				mode, confirm, score = "破位炸板·回避", "收盘跌破 5 日线，生命线失守", 40
			case requireAboveVWAP && !aboveVWAP:
				mode, confirm, score = "破均价线·回避", "收盘低于当日成交均价，尾盘买盘不占优", 40
			case hasCloseStrengthMin && closeStrength != nil && *closeStrength < closeStrengthMin:
				mode, confirm, score = "收盘弱势·回避", "收盘位于振幅下沿，尾盘跳水", 40
			case resonanceMinZT > 0 && peerZT != nil && *peerZT < resonanceMinZT:
				mode, confirm, score = "孤板无共振·回避", "所属板块当日涨停不足，题材未发酵", 40
			case sealSec != nil && int(*sealSec) >= lateSeal:
				mode, confirm, score = "尾盘炸板·回避", "尾盘才触板，次日溢价低", 40
			case sealSec != nil && int(*sealSec) > earlySeal:
				mode, confirm, score = "非早板炸板·回避", "封板时间偏晚，低吸确定性不足", 40
			case env == "退潮":
				mode, confirm, score = "退潮炸板·回避", "退潮期不做逆势低吸", 40
			default:
				sc := 55.0
				if sealSec != nil {
					switch {
					case *sealSec <= veryEarlySealSec:
						sc += 12
					case *sealSec <= earlySealSec:
						sc += 8
					default:
						sc += 4
					}
				}
				if attempt == 1 {
					sc += 12
				} else {
					sc += 6
				}
				if breakCount != nil && *breakCount <= 1 {
					sc += 10
				}
				if turnover != nil && *turnover >= 5 && *turnover <= 15 {
					sc += 8
				}
				if pct != nil && *pct >= 7 {
					sc += 8
				} else if pct != nil && *pct >= 5 {
					sc += 4
				}
				if vr != nil && *vr <= 1.5 {
					sc += 6
				}
				if env == "主升" {
					sc += 6
				} else if env == "发酵" {
					sc += 3
				}
				score = numutil.Round(minFloat(100, sc), 1)

				base := "连板"
				if attempt == 1 {
					base = "首板"
				} else if attempt == 2 {
					base = "二板"
				}
				mode = base + "·炸板低吸"
				confirm = "次日竞价平开~小幅低开(-7%~+3%)缩量企稳处低吸；高开>3%不追，跌破炸板日最低价止损。"
			}

			signals = append(signals, sbase.Signal{
				Date: d, Code: code, Name: name, Strategy: zhabanName, Mode: mode,
				Price: closePx, Score: score,
				Tradeable: !strings.Contains(mode, "回避"),
				MetaJSON: sbase.PackMeta(map[string]any{
					"flags": flags, "confirm": confirm, "prev_boards": prev,
					"attempt": attempt, "break_count": breakCount, "pct": pct,
					"turnover": turnover, "vol_ratio": vr,
					"seal_time": dbval.AsString(row["first_seal"]), "amount": amount,
					"ma5": numutil.Round(ma5, 3), "vwap": vwap, "above_vwap": aboveVWAP,
					"close_strength": closeStrength, "industry": industry,
					"peer_zt": peerZT, "env": env,
				}),
			})
		}
	}
	return truncateSignals(signals, topN, len(dates)), nil
}

func sortStrings(v []string) { sort.Strings(v) }

func parseYMD(s string) (time.Time, error) { return timeutil.ParseDate(s) }

func paramFloatOpt(params map[string]any, key string) (float64, bool) {
	if params == nil {
		return 0, false
	}
	switch v := params[key].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	default:
		return 0, false
	}
}
