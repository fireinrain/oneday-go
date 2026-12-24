package strategy

import (
	"context"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/modules/review"
	"github.com/fireinrain/oneday-go/backend/internal/modules/review/storeadapter"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	sbase "github.com/fireinrain/oneday-go/backend/internal/strategy"
)

const moneyFlowName = "money-flow"

const (
	mfModeCore    = "龙头接力·三板主攻"
	mfModeHigh    = "龙头接力·高标接力"
	mfModeFerment = "龙头接力·发酵试探"
	mfModeEbb     = "龙头接力·退潮回避"
	mfModeTrap    = "龙头接力·五板陷阱"
	mfClusterMin  = 3
)

var mfBoardScore = map[int]float64{1: 6, 2: 10, 3: 22, 4: 18, 5: 4, 6: 16}

// MoneyFlow 是龙头资金接力策略（仅当日涨停池）。
type MoneyFlow struct {
	store Store
}

// NewMoneyFlow 创建策略。
func NewMoneyFlow(st Store) *MoneyFlow { return &MoneyFlow{store: st} }

// Name 实现 sbase.Strategy。
func (m *MoneyFlow) Name() string { return moneyFlowName }

// Run 生成次日接力信号。
func (m *MoneyFlow) Run(ctx context.Context, from, to string, params map[string]any) ([]sbase.Signal, error) {
	minConsecutive := sbase.ParamInt(params, "min_consecutive", 3)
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

	reviewSvc := review.NewService(storeadapter.NewFromSource(m.store), nil)
	signals := make([]sbase.Signal, 0)

	for _, d := range dates {
		rows, err := m.store.GetPool(ctx, store.PoolLimitUp, d, d)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			continue
		}
		codes := make([]string, 0, len(rows))
		for _, x := range rows {
			codes = append(codes, dbval.String(x, "code"))
		}
		i := indexOf(allDates, d)
		start := allDates[max(0, i-60)]
		candles, err := m.store.KlineSeriesMany(ctx, codes, start, d)
		if err != nil {
			return nil, err
		}

		ov, err := reviewSvc.DailyOverview(ctx, d)
		if err != nil {
			return nil, err
		}
		cycle := sbase.ClassifyCycle(ov.ZTCount, ov.DTCount, ov.SealRate, ov.MaxHeight, ov.AmountChg)
		cluster := clusterOf(rows)

		for _, x := range rows {
			code := dbval.String(x, "code")
			name := dbval.String(x, "name")
			if code == "" || !sbase.IsTradableBoard(code) || sbase.IsST(name) {
				continue
			}
			klines := candles[code]
			if len(klines) < 22 {
				continue
			}
			clu := cluster[code]
			if clu == 0 {
				clu = 1
			}
			sig := scoreOne(d, code, name, klines, x, cycle, ov.SealRate, clu, minConsecutive)
			if sig != nil {
				signals = append(signals, *sig)
			}
		}
	}
	return truncateSignals(signals, topN, len(dates)), nil
}

// clusterOf 当日涨停池按 industry 聚簇，返回 {code: 同板块涨停家数}。
func clusterOf(rows []map[string]any) map[string]int {
	cnt := make(map[string]int)
	for _, x := range rows {
		if ind := strings.TrimSpace(dbval.String(x, "industry")); ind != "" {
			cnt[ind]++
		}
	}
	out := make(map[string]int, len(rows))
	for _, x := range rows {
		out[dbval.String(x, "code")] = cnt[strings.TrimSpace(dbval.String(x, "industry"))]
	}
	return out
}

// boardCount 从 K 线倒推信号日连板身位。
func boardCount(klines []map[string]any, code, name string) int {
	thr := (sbase.LimitPct(code, name) - 0.4) / 100
	n := 0
	for a := len(klines) - 1; a > 0; a-- {
		c := kfloat(klines[a], "close")
		p := kfloat(klines[a-1], "close")
		if p != 0 && (c/p-1) >= thr {
			n++
		} else {
			break
		}
	}
	return n
}

func scoreOne(d, code, name string, klines []map[string]any,
	extra map[string]any, cycle string, sealRate float64, cluster, minConsecutive int) *sbase.Signal {
	cur := klines[len(klines)-1]
	prev := klines[len(klines)-2]
	consec := boardCount(klines, code, name)
	if consec < 1 {
		return nil
	}

	lmt := sbase.LimitPct(code, name)
	prevClose := kfloat(prev, "close")
	curClose := kfloat(cur, "close")
	pct := 0.0
	if prevClose != 0 {
		pct = (curClose/prevClose - 1) * 100
	}
	if pct < lmt-0.4 {
		return nil
	}

	amount := orZero(extra["amount"])
	turnover := orZero(extra["turnover"])
	firstSeal := dbval.AsString(extra["first_seal"])
	breakCount := int(orZero(extra["break_count"]))
	sealAmt := dbval.AsFloat(extra["seal_amt"])

	if consec < minConsecutive {
		return nil
	}

	board := 6.0
	if v, ok := mfBoardScore[min(consec, 6)]; ok {
		board = v
	}

	var (
		mode      string
		cap       float64
		tradeable bool
	)
	switch {
	case consec >= 5:
		mode, cap, tradeable = mfModeTrap, 45.0, false
	case cycle == "退潮":
		mode, cap, tradeable = mfModeEbb, 40.0, false
	case consec == 3:
		mode, cap, tradeable = mfModeCore, 100.0, true
	case consec >= 4:
		mode, cap, tradeable = mfModeHigh, 90.0, true
	default: // 2 板
		if cycle == "主升" || cycle == "发酵" {
			mode, cap, tradeable = mfModeFerment, 55.0, false
		} else {
			return nil
		}
	}

	cyc := -4.0
	switch cycle {
	case "主升", "发酵":
		cyc = 6
	case "震荡":
		cyc = 2
	}
	sealPt := -2.0
	if sealRate >= 65 {
		sealPt = 4
	} else if sealRate >= 55 {
		sealPt = 2
	}

	money := 3.0
	switch {
	case amount >= 2_000_000_000:
		money = 16
	case amount >= 1_000_000_000:
		money = 14
	case amount >= 500_000_000:
		money = 11
	case amount >= 200_000_000:
		money = 8
	}
	if turnover > 40 {
		money -= 4
	} else if turnover < 2 {
		money -= 2
	}

	qual := 4.0
	if len(firstSeal) >= 6 && digitsOnly(firstSeal) {
		hh, _ := atoi2(firstSeal[:2])
		mm, _ := atoi2(firstSeal[2:4])
		ss, _ := atoi2(firstSeal[4:6])
		sec := hh*3600 + mm*60 + ss
		if sec <= 9*3600+40*60 {
			qual += 5
		} else if sec <= 10*3600+30*60 {
			qual += 3
		}
	}
	if breakCount == 0 {
		qual += 3
	} else if breakCount <= 1 {
		qual += 1
	}
	if sealAmt != nil && *sealAmt != 0 && amount != 0 && *sealAmt/amount >= 0.3 {
		qual += 3
	}

	clu := 0.0
	if cluster >= mfClusterMin {
		clu = 5
	} else if cluster == 2 {
		clu = 2
	}

	volumes := make([]float64, 0, len(klines))
	for _, r := range klines {
		volumes = append(volumes, kfloat(r, "volume"))
	}
	avg20 := 0.0
	if len(volumes) > 1 {
		win := volumes[max(0, len(volumes)-21) : len(volumes)-1]
		avg20 = sumF(win) / float64(max(1, len(win)))
	}
	var vr *float64
	if avg20 > 0 {
		v := volumes[len(volumes)-1] / avg20
		vr = &v
	}
	volPt := 5.0
	if vr != nil {
		switch {
		case *vr >= 4:
			volPt = 1
		case *vr >= 3:
			volPt = 3
		case *vr >= 1.5:
			volPt = 5
		case *vr >= 1.0:
			volPt = 4
		default:
			volPt = 2
		}
	}

	score := numutil.Round(mathMin(cap, board+cyc+sealPt+money+qual+clu+volPt), 1)

	var vrOut any
	if vr != nil {
		vrOut = numutil.Round(*vr, 2)
	}
	return &sbase.Signal{
		Date: d, Code: code, Name: name, Strategy: moneyFlowName, Mode: mode,
		Price: curClose, Score: score, Tradeable: tradeable,
		MetaJSON: sbase.PackMeta(map[string]any{
			"d_board": numutil.Round(board, 1), "d_cycle": numutil.Round(cyc, 1),
			"d_money": numutil.Round(money, 1), "d_quality": numutil.Round(qual, 1),
			"d_cluster": numutil.Round(clu, 1), "d_volume": numutil.Round(volPt, 1),
			"board": consec, "cycle": cycle, "cluster": cluster, "seal_rate": sealRate,
			"pct": numutil.Round(pct, 2), "amount": amount,
			"turnover": numutil.Round(turnover, 2), "break_count": breakCount,
			"first_seal": firstSeal, "seal_amt": sealAmt, "vol_ratio": vrOut,
		}),
	}
}

func sumF(v []float64) float64 {
	total := 0.0
	for _, x := range v {
		total += x
	}
	return total
}

func atoi2(s string) (int, bool) {
	if len(s) != 2 {
		return 0, false
	}
	a, b := int(s[0]-'0'), int(s[1]-'0')
	if a < 0 || a > 9 || b < 0 || b > 9 {
		return 0, false
	}
	return a*10 + b, true
}

func digitsOnly(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
