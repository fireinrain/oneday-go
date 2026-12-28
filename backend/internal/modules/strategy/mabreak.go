package strategy

import (
	"context"
	"math"
	"sort"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	sbase "github.com/fireinrain/oneday-go/backend/internal/strategy"
)

const maBreakName = "ma-break"

const (
	maModeBuy    = "MA20突破·放量标准"
	maModeStrong = "MA20突破·放量偏大"
	maModeWeak   = "MA20突破·量能不足(回避)"
	maModeOver   = "MA20突破·放量过头(回避)"
)

// MABreak 是 MA20 放量突破 · 缩量小阳线入场策略。
type MABreak struct {
	store Store
}

// NewMABreak 创建策略。
func NewMABreak(st Store) *MABreak {
	return &MABreak{store: st}
}

// Name 实现 sbase.Strategy。
func (m *MABreak) Name() string { return maBreakName }

type upRow struct {
	date string
	row  map[string]any
}

type breakResult struct {
	mode      string
	score     float64
	tradeable bool
	volRatio  float64
	side      string
	preGain   float64
}

// Run 在 [from, to] 每个交易日生成「缩量小阳线入场」信号。
func (m *MABreak) Run(ctx context.Context, from, to string, params map[string]any) ([]sbase.Signal, error) {
	maDays := sbase.ParamInt(params, "ma_days", 20)
	minVol := sbase.ParamFloat(params, "min_vol", 3.0)
	maxVol := sbase.ParamFloat(params, "max_vol", 6.0)
	look := sbase.ParamInt(params, "look", 10)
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

	i0 := indexOf(allDates, dates[0])
	iEnd := indexOf(allDates, dates[len(dates)-1])
	winStart := allDates[max(0, i0-look)]
	winEnd := allDates[min(len(allDates)-1, iEnd+look+1)]

	luMap := make(map[string][]upRow)
	luOrder := make([]string, 0)
	for _, dx := range allDates {
		if dx < winStart || dx > winEnd {
			continue
		}
		pool, err := m.store.GetPool(ctx, store.PoolLimitUp, dx, dx)
		if err != nil {
			return nil, err
		}
		for _, x := range pool {
			code := dbval.String(x, "code")
			if !sbase.IsTradableBoard(code) || sbase.IsST(dbval.String(x, "name")) {
				continue
			}
			if _, ok := luMap[code]; !ok {
				luOrder = append(luOrder, code)
			}
			luMap[code] = append(luMap[code], upRow{date: dx, row: x})
		}
	}
	if len(luMap) == 0 {
		return []sbase.Signal{}, nil
	}

	codes := make([]string, 0, len(luMap))
	for c := range luMap {
		codes = append(codes, c)
	}
	sort.Strings(codes)

	klineMap, err := m.store.KlineSeriesMany(ctx, codes, allDates[max(0, i0-look-40)], winEnd)
	if err != nil {
		return nil, err
	}
	posOf := make(map[string]map[string]int)
	for code, kl := range klineMap {
		pos := make(map[string]int, len(kl))
		for i, r := range kl {
			pos[dbval.String(r, "date")] = i
		}
		posOf[code] = pos
	}

	endDate := dates[len(dates)-1]
	signals := make([]sbase.Signal, 0)
	for _, code := range luOrder {
		kl := klineMap[code]
		if len(kl) == 0 {
			continue
		}
		pos := posOf[code]
		for _, up := range luMap[code] {
			brk := breakSignal(code, up.date, kl, pos, maDays, minVol, maxVol)
			if brk == nil {
				continue
			}
			bi, ok := pos[up.date]
			if !ok {
				continue
			}
			for a := 1; a <= look; a++ {
				if bi+a >= len(kl) {
					break
				}
				d := kl[bi+a]
				date := dbval.String(d, "date")
				if date < from || date > endDate {
					continue
				}
				if !isShrinkYang(kl, bi+a) {
					continue
				}
				open := dbval.OrZero(dbval.Float(d, "open"))
				closePx := dbval.OrZero(dbval.Float(d, "close"))
				signals = append(signals, sbase.Signal{
					Date: date, Code: code, Name: dbval.String(up.row, "name"),
					Strategy: maBreakName, Mode: brk.mode,
					Price: closePx, Score: brk.score, Tradeable: brk.tradeable,
					MetaJSON: sbase.PackMeta(map[string]any{
						"break_date": up.date,
						"vol_ratio":  numutil.Round(brk.volRatio, 2),
						"side":       brk.side,
						"pre_gain":   numutil.Round(brk.preGain, 2),
						"pull_days":  a,
						"pct":        numutil.Round((closePx/open-1)*100, 2),
						"confirm":    "突破后缩量小阳确认即可介入；跌破小阳低点或 MA20 止损，持有 4 个交易日左右分批了结。",
					}),
				})
				break // 每次突破只取首个确认小阳线
			}
		}
	}

	return truncateSignals(signals, topN, len(dates)), nil

}

// RunStrategy 按名称分发策略（只实现了 ma-break）。
func (s *Service) RunStrategy(ctx context.Context, name, from, to string, params map[string]any) ([]sbase.Signal, error) {
	// 所有策略统一读取前复权日线（以查询末日为基准），并保留逐日真实涨跌幅。
	st := newAdjustedStore(s.store)
	var (
		signals []sbase.Signal
		err     error
	)
	switch name {
	case "ma-break", "ma_break", "MA20突破":
		signals, err = NewMABreak(st).Run(ctx, from, to, params)
	case "closing-5pct", "closing_5pct":
		signals, err = NewClosing5Pct(st).Run(ctx, from, to, params)
	case "stock-skill", "stock_skill":
		signals, err = NewStockSkill(st).Run(ctx, from, to, params)
	case "money-flow", "money_flow", "资金放量共振":
		signals, err = NewMoneyFlow(st).Run(ctx, from, to, params)
	case "limit-up-pullback", "limit_up_pullback", "涨停缩量回调":
		signals, err = NewLimitUpPullback(st).Run(ctx, from, to, params)
	case "xuanxue-wuxing", "xuanxue_wuxing", "玄学黄道阴阳五行":
		signals, err = NewXuanxueWuxing(st).Run(ctx, from, to, params)
	case "zhaban-dip-buy", "zhaban_dip_buy", "涨停炸板次日低吸", "涨停炸板低吸":
		signals, err = NewZhabanDipBuy(st).Run(ctx, from, to, params)
	case "trend-resonance", "trend_resonance", "趋势共振":
		signals, err = NewTrendResonance(st).Run(ctx, from, to, params)
	case "long-kong-long", "long_kong_long", "龙空龙":
		signals, err = NewLongKongLong(st).Run(ctx, from, to, params)
	default:
		return nil, apperr.BadRequest("unknown strategy: " + name)
	}
	if err != nil {
		return nil, err
	}
	// 统一出口再兜底过滤一次，任何策略实现遗漏都无法把北交所股票带出。
	out := make([]sbase.Signal, 0, len(signals))
	for _, sig := range signals {
		if stockcode.IsExcludedCode(sig.Code) {
			continue
		}
		out = append(out, sig)
	}
	return out, nil
}

func breakSignal(code, tD string, kl []map[string]any, pos map[string]int,
	maDays int, minVol, maxVol float64) *breakResult {
	i, ok := pos[tD]
	if !ok || i < maDays+5 {
		return nil
	}
	cur, prev := kl[i], kl[i-1]
	curClose := kfloat(cur, "close")
	prevClose := kfloat(prev, "close")
	if prevClose <= 0 {
		return nil
	}
	pct := dayPctOf(cur, curClose, prevClose)
	lmt := sbase.LimitPct(code, "")
	if pct < lmt-0.4 {
		return nil
	}

	closes := make([]float64, 0, i+1)
	for _, r := range kl[:i+1] {
		closes = append(closes, kfloat(r, "close"))
	}
	maPre := avg(closes[i-maDays : i])
	maNow := avg(closes[i-maDays+1 : i+1])
	if !(prevClose < maPre && curClose >= maNow) {
		return nil
	}

	vols := make([]float64, 0, 5)
	allNonZero := true
	for _, r := range kl[i-5 : i] {
		v := kfloat(r, "volume")
		vols = append(vols, v)
		if v == 0 {
			allNonZero = false
		}
	}
	avg5 := 0.0
	if allNonZero {
		avg5 = avg(vols)
	}
	curVol := kfloat(cur, "volume")
	if avg5 <= 0 || curVol <= 0 {
		return nil
	}
	vr := curVol / avg5

	c20 := kfloat(kl[max(0, i-20)], "close")
	preGain := 0.0
	if c20 != 0 {
		preGain = (curClose/c20 - 1) * 100
	}
	side := "平地(前20平)"
	if preGain >= 5 {
		side = "右侧(前20涨)"
	}

	var (
		mode  string
		score float64
		trad  bool
	)
	switch {
	case vr < minVol:
		mode, score, trad = maModeWeak, 30.0, false
	case vr >= maxVol:
		mode, score, trad = maModeOver, 40.0, false
	case vr < 4.0:
		mode, score, trad = maModeBuy, 60.0, true
	default:
		mode, score, trad = maModeStrong, 64.0, true
	}
	if trad && side == "右侧(前20涨)" {
		score = numutil.Round(math.Min(100, score+8), 1)
	}
	return &breakResult{
		mode: mode, score: score, tradeable: trad,
		volRatio: vr, side: side, preGain: preGain,
	}
}

// isShrinkYang kl[i] 是否为「缩量小阳线」。
func isShrinkYang(kl []map[string]any, i int) bool {
	if i < 5 {
		return false
	}
	cur := kl[i]
	open := kfloat(cur, "open")
	if open <= 0 {
		return false
	}
	closePx := kfloat(cur, "close")
	yg := closePx/open - 1
	if closePx <= open || !(0.003 <= yg && yg <= 0.03) {
		return false
	}
	sum := 0.0
	for j := 0; j < 5; j++ {
		sum += kfloat(kl[i-5+j], "volume")
	}
	avg5 := sum / 5
	if avg5 <= 0 {
		return false
	}
	return kfloat(cur, "volume") <= avg5
}

func kfloat(row map[string]any, key string) float64 {
	return dbval.OrZero(dbval.AsFloat(row[key]))
}

func avg(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	return sum / float64(len(v))
}

func indexOf(list []string, want string) int {
	for i, v := range list {
		if v == want {
			return i
		}
	}
	return -1
}

// 确保接口实现。
var _ sbase.Strategy = (*MABreak)(nil)

// truncateSignals 按评分降序、日期升序排序，按 (date,code,mode) 去重，
// 并截断到 topN × 交易日数（topN=0 表示不截断）。
func truncateSignals(signals []sbase.Signal, topN, dateCount int) []sbase.Signal {
	if topN == 0 {
		return signals
	}
	sort.SliceStable(signals, func(i, j int) bool {
		if signals[i].Score != signals[j].Score {
			return signals[i].Score > signals[j].Score
		}
		return signals[i].Date < signals[j].Date
	})
	seen := make(map[string]bool, len(signals))
	out := make([]sbase.Signal, 0, len(signals))
	for _, sig := range signals {
		k := sig.Date + "|" + sig.Code + "|" + sig.Mode
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, sig)
	}
	limit := topN * max(1, dateCount)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
