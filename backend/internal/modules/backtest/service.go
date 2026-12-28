// Package backtest 迁移事件驱动回测引擎。
//
// 流程：T 日收盘出信号 → T+1 开盘验证买入（弱转强要求高开、低吸类要求区间、
// 其他要求不深低开）→ T+2（或 hold_days 后）开盘卖出。
// 信号 K 线在缺失时可按需补拉（需注入 KlineEnsurer）。
package backtest

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/strategy"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	sbase "github.com/fireinrain/oneday-go/backend/internal/strategy"
)

// KlineEnsurer 按需补齐个股日线；force=true 时无视本地最新日期重拉。
type KlineEnsurer func(ctx context.Context, code, start, end string, force bool) error

// Service 是回测业务逻辑。
type Service struct {
	store  Store
	ensure KlineEnsurer
}

// NewService 创建服务。
func NewService(st Store) *Service { return &Service{store: st} }

// WithKlineEnsurer 注入日线补抓器（信号窗口覆盖不足时使用）。
func (s *Service) WithKlineEnsurer(f KlineEnsurer) *Service {
	s.ensure = f
	return s
}

const (
	klineSpanDays   = 45
	klineCoverRatio = 0.8
)

// ensureKlines 按信号窗口检查覆盖并补拉日线；单票失败不阻断整体回测。
// 与 Python 一致的三条判定：末尾覆盖、该票信号日齐全、行数不低于交易日历期望的 80%。
// 有意修正：信号日按个股分组（Python 误用全市场信号日），拉取窗口取 max(最晚信号+20, need_cover)。
func (s *Service) ensureKlines(ctx context.Context, datesByCode map[string][]string, spanDays, holdDays int) {
	if s.ensure == nil || len(datesByCode) == 0 {
		return
	}
	codes := make([]string, 0, len(datesByCode))
	for code := range datesByCode {
		if stockcode.IsExcludedCode(code) {
			continue
		}
		codes = append(codes, code)
	}
	sort.Strings(codes)

	for _, code := range codes {
		dates := append([]string(nil), datesByCode[code]...)
		if len(dates) == 0 {
			continue
		}
		sort.Strings(dates)
		start := shiftDate(dates[0], -spanDays)
		needCover := shiftDate(dates[len(dates)-1], holdDays+2)
		end := shiftDate(dates[len(dates)-1], 20)
		if needCover > end {
			end = needCover
		}

		want := 0
		if days, err := s.store.TradingDaysBetween(ctx, start, needCover); err == nil {
			want = len(days) + 1
		}
		rows, err := s.store.KlineRange(ctx, code, start, end)
		if err == nil && coversKlines(rows, dates, needCover, want) {
			continue
		}
		if err := s.ensure(ctx, code, start, end, len(rows) > 0); err != nil {
			slog.Default().Warn("回测: 补齐日线失败，使用本地已有数据", "code", code, "error", err)
		}
	}
}

// coversKlines 判断已有日线是否够用：末尾覆盖、信号日齐全、行数 ≥ 期望的 80%。
func coversKlines(rows []map[string]any, needDates []string, needCover string, want int) bool {
	if len(rows) == 0 {
		return false
	}
	have := make(map[string]bool, len(rows))
	maxDate := ""
	for _, r := range rows {
		d := dbval.String(r, "date")
		have[d] = true
		if d > maxDate {
			maxDate = d
		}
	}
	if maxDate < needCover {
		return false
	}
	for _, d := range needDates {
		if !have[d] {
			return false
		}
	}
	if want > 0 && len(rows) < int(float64(want)*klineCoverRatio) {
		return false
	}
	return true
}

// shiftDate 对 YYYYMMDD 日期加减自然日；解析失败时原样返回。
func shiftDate(date string, days int) string {
	d, err := time.ParseInLocation("20060102", date, timeutil.CN)
	if err != nil {
		return date
	}
	return d.AddDate(0, 0, days).Format("20060102")
}

// SaveRun 持久化一次回测结果并返回 run_id。
// params 为回测参数摘要；metrics 取自 result["metrics"]。
func (s *Service) SaveRun(ctx context.Context, strategy, from, to string, params map[string]any, result map[string]any) (int64, error) {
	metrics, _ := result["metrics"].(map[string]any)
	return s.store.SaveBacktestRun(ctx, strategy, from, to, params, metrics)
}

// RecentRuns 返回最近的回测运行记录。
func (s *Service) RecentRuns(ctx context.Context, limit int) ([]map[string]any, error) {
	return s.store.RecentBacktestRuns(ctx, limit)
}

// Run 执行回测。buyRule: confirm；holdDays 默认 1。
func (s *Service) Run(ctx context.Context, strategyName, from, to string,
	params map[string]any, buyRule string, holdDays int) (map[string]any, error) {
	if params == nil {
		params = map[string]any{}
	}
	if buyRule == "" {
		buyRule = "confirm"
	}
	if holdDays <= 0 {
		holdDays = 1
	}

	raw, err := strategy.NewService(s.store).RunStrategy(ctx, strategyName, from, to, params)
	if err != nil {
		return nil, err
	}
	tradable := make([]sbase.Signal, 0, len(raw))
	for _, sig := range raw {
		if stockcode.IsExcludedCode(sig.Code) {
			continue
		}
		if !strings.Contains(sig.Mode, "回避") {
			tradable = append(tradable, sig)
		}
	}

	highOpen := sbase.ParamFloat(params, "high_open_pct", 2.0)
	lowOpenFloor := sbase.ParamFloat(params, "low_open_floor", -1.0)
	dipLowFloor := sbase.ParamFloat(params, "dip_low_floor", -7.0)
	dipHighCeil := sbase.ParamFloat(params, "dip_high_ceil", 3.0)
	buyOn := "open"
	if v, ok := params["buy_on"].(string); ok && v != "" {
		buyOn = v
	}

	stopLoss := -5.0
	hasStop := true
	if v, present := params["stop_loss_pct"]; present {
		if v == nil {
			hasStop = false
		} else if f := dbval.AsFloat(v); f != nil {
			stopLoss = *f
		}
	}

	codes := make([]string, 0)
	seenCodes := make(map[string]bool)
	for _, sig := range tradable {
		if !seenCodes[sig.Code] {
			seenCodes[sig.Code] = true
			codes = append(codes, sig.Code)
		}
	}
	sort.Strings(codes)
	datesByCode := make(map[string][]string)
	for _, sig := range tradable {
		datesByCode[sig.Code] = append(datesByCode[sig.Code], sig.Date)
	}
	spanDays := klineSpanDays
	if v := dbval.AsFloat(params["kline_span"]); v != nil {
		spanDays = int(*v)
	}
	s.ensureKlines(ctx, datesByCode, spanDays, holdDays)
	lo, hi := klineWindow(from, to, holdDays)

	slices, err := s.store.KlineSeriesMany(ctx, codes, lo, hi)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	adjustEvents, err := s.store.AdjustEventsMany(ctx, codes)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	byCode := make(map[string]map[string]map[string]any)
	for code, rows := range slices {
		m := make(map[string]map[string]any, len(rows))
		for _, r := range rows {
			m[dbval.String(r, "date")] = r
		}
		byCode[code] = m
	}
	seqByCode := make(map[string][]string)
	posByCode := make(map[string]map[string]int)

	index := func(code, d0 string) ([]string, map[string]int) {
		if pos, ok := posByCode[code]; ok {
			return seqByCode[code], pos
		}
		m := byCode[code]
		if m == nil {
			m = map[string]map[string]any{}
		}
		if _, ok := m[d0]; !ok {
			rows, err := s.store.KlineRange(ctx, code, lo, hi)
			if err == nil {
				m = make(map[string]map[string]any, len(rows))
				for _, r := range rows {
					m[dbval.String(r, "date")] = r
				}
				byCode[code] = m
			}
		}
		seq := make([]string, 0, len(m))
		for d := range m {
			seq = append(seq, d)
		}
		sort.Strings(seq)
		pos := make(map[string]int, len(seq))
		for i, d := range seq {
			pos[d] = i
		}
		seqByCode[code], posByCode[code] = seq, pos
		return seq, pos
	}

	trades := make([]map[string]any, 0)
	skipped := make([]map[string]any, 0)

	for _, sig := range tradable {
		d, code, mode := sig.Date, sig.Code, sig.Mode
		seq, pos := index(code, d)
		i, ok := pos[d]
		if !ok {
			skipped = append(skipped, signalMap(sig, "T 日无个股日线"))
			continue
		}
		nxt := ""
		if i+1 < len(seq) {
			nxt = seq[i+1]
		}
		t2 := ""
		if i+1+holdDays < len(seq) {
			t2 = seq[i+1+holdDays]
		}
		if nxt == "" {
			skipped = append(skipped, signalMap(sig, "无次日交易日"))
			continue
		}
		km := byCode[code]
		k1 := km[nxt]
		if k1 == nil {
			skipped = append(skipped, signalMap(sig, "T+1 无日线"))
			continue
		}
		evs := adjustEvents[code]
		openPx := dbval.OrZero(dbval.Float(k1, "open"))
		// sig.Price 来自策略的前复权序列，锚定日可能是回测末日/未来窗口，不能直接当 T 日原始收盘。
		// 回测只认原始日线收盘；仅当原始 K 缺失时才退回信号价（兼容无日线的旧数据）。
		rawPrev := rawSignalClose(km, sig.Price, d)
		// 竞价缺口按 T 日收盘到 T+1 的除权参考昨收计算，避免除权日被误判为低开。
		var prevClose *float64
		if rawPrev != nil {
			v := klineadjust.ReferenceClose(*rawPrev, d, nxt, evs)
			prevClose = &v
		}

		var gap *float64
		if prevClose != nil && *prevClose != 0 {
			v := numutil.Round((openPx/(*prevClose)-1)*100, 2)
			gap = &v
		}

		isWeak := strings.Contains(mode, "弱转强")
		isDip := strings.Contains(mode, "低吸")
		if buyRule == "confirm" {
			switch {
			case isWeak:
				if gap == nil || *gap < highOpen {
					skipped = append(skipped, signalMap(sig, fmt.Sprintf("竞价未达高开阈值(%v%%<%v%%)", gapVal(gap), highOpen)))
					continue
				}
			case isDip:
				if gap == nil || *gap < dipLowFloor || *gap > dipHighCeil {
					skipped = append(skipped, signalMap(sig, fmt.Sprintf("低吸窗口未满足(%v%%)", gapVal(gap))))
					continue
				}
			default:
				if gap != nil && *gap < lowOpenFloor {
					skipped = append(skipped, signalMap(sig, fmt.Sprintf("低开超限(%v%%)", *gap)))
					continue
				}
			}
		}

		entry := openPx
		if buyOn == "close" {
			if v := dbval.Float(k1, "close"); v != nil {
				entry = *v
			}
		}

		// 原始 K 线 + 除权参考昨收，精确判断 T+1 是否封死涨停。
		sealedBase := prevClose
		limit := sbase.LimitPct(code, sig.Name)
		if buyOn == "open" && sealedBase != nil &&
			sbase.IsSealedLimitUp(k1, *sealedBase, &limit) {
			skipped = append(skipped, signalMap(sig, "T+1 封死涨停，无法买入"))
			continue
		}

		var k2 map[string]any
		if t2 != "" {
			k2 = km[t2]
		}
		exitReason := "次日卖出"
		var exitPx *float64
		k1Low := dbval.Float(k1, "low")
		if buyOn == "open" && hasStop && k1Low != nil && entry != 0 &&
			*k1Low <= entry*(1+stopLoss/100) {
			stopPx := entry * (1 + stopLoss/100)
			px, why := sbase.SellFillPrice(k1, entry, stopPx, &stopLoss)
			exitPx = &px
			exitReason = fmt.Sprintf("盘中止损(%s%%)", numutil.PyFloat(stopLoss))
			if strings.Contains(why, "跳空") || strings.Contains(why, "一字") {
				exitReason += "·" + why
			}
		} else if k2 != nil && dbval.Float(k2, "open") != nil {
			// 卖出日可能在买入日之后发生除权，价格换算到买入日基准再算收益。
			v := klineadjust.InBasis(dbval.OrZero(dbval.Float(k2, "open")), nxt, t2, evs)
			exitPx = &v
		} else if v := dbval.Float(k1, "close"); v != nil {
			exitPx = v
		} else {
			v := entry
			exitPx = &v
		}

		pnl := 0.0
		if entry != 0 {
			pnl = numutil.Round((*exitPx/entry-1)*100, 2)
		}
		pnlNet := sbase.NetPnLPct(entry, *exitPx)

		d1High, d1Low := 0.0, 0.0
		if v := dbval.Float(k1, "high"); v != nil && entry != 0 {
			d1High = numutil.Round((*v/entry-1)*100, 2)
		}
		if v := dbval.Float(k1, "low"); v != nil && entry != 0 {
			d1Low = numutil.Round((*v/entry-1)*100, 2)
		}

		var t2Any any
		if t2 != "" {
			t2Any = t2
		}
		trades = append(trades, map[string]any{
			"date": d, "t1": nxt, "t2": t2Any, "code": code, "name": sig.Name,
			"mode": mode, "score": sig.Score, "gap": gap, "entry": entry,
			"exit": *exitPx, "exit_reason": exitReason, "pnl": pnl, "pnl_net": pnlNet,
			"d1_high_pct": d1High, "d1_low_pct": d1Low, "strategy": strategyName,
		})
	}

	metrics := ComputeMetrics(trades)
	outParams := map[string]any{
		"high_open_pct": highOpen, "low_open_floor": lowOpenFloor,
		"dip_low_floor": dipLowFloor, "dip_high_ceil": dipHighCeil,
		"hold_days": holdDays,
	}
	for k, v := range params {
		outParams[k] = v
	}
	return map[string]any{
		"strategy": strategyName, "date_from": from, "date_to": to,
		"params": outParams, "metrics": metrics, "trades": trades,
		"skipped": skipped, "signal_count": len(tradable), "trade_count": len(trades),
	}, nil
}

func signalMap(sig sbase.Signal, reason string) map[string]any {
	return map[string]any{
		"date": sig.Date, "code": sig.Code, "name": sig.Name, "strategy": sig.Strategy,
		"mode": sig.Mode, "price": sig.Price, "score": sig.Score,
		"meta_json": sig.MetaJSON, "tradeable": sig.Tradeable, "reason": reason,
	}
}

// rawSignalClose 返回信号日 T 的原始收盘价；优先读原始日线，避免把策略前复权价误当原始价。
func rawSignalClose(km map[string]map[string]any, sigPrice float64, date string) *float64 {
	if k := km[date]; k != nil {
		if v := dbval.Float(k, "close"); v != nil {
			return v
		}
	}
	if sigPrice != 0 {
		v := sigPrice
		return &v
	}
	return nil
}

func gapVal(g *float64) any {
	if g == nil {
		return nil
	}
	return *g
}

// klineWindow 返回信号区间两侧留白后的日历窗口。
func klineWindow(from, to string, holdDays int) (string, string) {
	f, err1 := timeutil.ParseDate(from)
	tt, err2 := timeutil.ParseDate(to)
	if err1 != nil || err2 != nil {
		return from, to
	}
	lo := f.AddDate(0, 0, -30).Format(timeutil.DateLayout)
	hi := tt.AddDate(0, 0, 30+(holdDays+1)*15).Format(timeutil.DateLayout)
	return lo, hi
}

// ComputeMetrics 计算汇总指标（毛收益 + 成本后净收益）。
func ComputeMetrics(trades []map[string]any) map[string]any {
	n := len(trades)
	if n == 0 {
		return map[string]any{
			"n": 0, "win_n": 0, "loss_n": 0, "win_rate": 0.0,
			"avg_pnl": 0.0, "total_pnl": 0.0, "profit_factor": 0.0,
			"max_drawdown": 0.0, "final_equity": 100.0,
			"avg_win": 0.0, "avg_loss": 0.0, "best": 0.0, "worst": 0.0,
			"cum_curve": []map[string]any{{"x": "0", "y": 100.0}},
		}
	}

	pnls := make([]float64, 0, n)
	for _, tr := range trades {
		pnls = append(pnls, dbval.OrZero(dbval.AsFloat(tr["pnl"])))
	}
	wins := make([]float64, 0)
	losses := make([]float64, 0)
	for _, v := range pnls {
		if v > 0 {
			wins = append(wins, v)
		} else if v < 0 {
			losses = append(losses, v)
		}
	}
	avgWin, avgLoss := 0.0, 0.0
	if len(wins) > 0 {
		avgWin = numutil.Round(sum(wins)/float64(len(wins)), 2)
	}
	if len(losses) > 0 {
		avgLoss = numutil.Round(sum(losses)/float64(len(losses)), 2)
	}
	total := numutil.Round(sum(pnls), 2)

	sorted := make([]map[string]any, len(trades))
	copy(sorted, trades)
	sort.SliceStable(sorted, func(i, j int) bool {
		return tradeDay(sorted[i]) < tradeDay(sorted[j])
	})
	byDay := make(map[string][]float64)
	dayOrder := make([]string, 0)
	for _, tr := range sorted {
		day := tradeDay(tr)
		if _, ok := byDay[day]; !ok {
			dayOrder = append(dayOrder, day)
		}
		byDay[day] = append(byDay[day], dbval.OrZero(dbval.AsFloat(tr["pnl"])))
	}

	series := make([]map[string]any, 0, len(dayOrder))
	equity, peak, mdd := 100.0, 100.0, 0.0
	for _, day := range dayOrder {
		list := byDay[day]
		dayPnl := sum(list) / float64(len(list))
		equity = numutil.Round(equity*(1+dayPnl/100), 4)
		if equity > peak {
			peak = equity
		}
		if dd := numutil.Round((peak-equity)/peak*100, 2); dd > mdd {
			mdd = dd
		}
		series = append(series, map[string]any{"x": day, "y": numutil.Round(equity, 2)})
	}

	profitFactor := 999.0
	if len(losses) > 0 && sum(losses) != 0 {
		profitFactor = numutil.Round(sum(wins)/math.Abs(sum(losses)), 2)
	}

	metrics := map[string]any{
		"n": n, "win_n": len(wins), "loss_n": len(losses),
		"win_rate":      numutil.Round(float64(len(wins))/float64(n)*100, 1),
		"avg_pnl":       numutil.Round(sum(pnls)/float64(n), 2),
		"total_pnl":     total,
		"profit_factor": profitFactor,
		"max_drawdown":  mdd,
		"final_equity":  numutil.Round(equity, 2),
		"avg_win":       avgWin,
		"avg_loss":      avgLoss,
		"best":          numutil.Round(maxOf(pnls), 2),
		"worst":         numutil.Round(minOf(pnls), 2),
		"cum_curve":     series,
	}

	// 成本后口径。
	nets := make([]float64, 0, n)
	for _, tr := range trades {
		if v := dbval.AsFloat(tr["pnl_net"]); v != nil {
			nets = append(nets, *v)
		}
	}
	if len(nets) > 0 {
		nwins, nlosses := 0, 0
		for _, v := range nets {
			if v > 0 {
				nwins++
			} else if v < 0 {
				nlosses++
			}
		}
		equityN, peakN, mddN := 100.0, 100.0, 0.0
		for _, day := range dayOrder {
			dayNets := make([]float64, 0)
			for _, tr := range trades {
				if tradeDay(tr) != day {
					continue
				}
				if v := dbval.AsFloat(tr["pnl_net"]); v != nil {
					dayNets = append(dayNets, *v)
				}
			}
			if len(dayNets) == 0 {
				continue
			}
			equityN = numutil.Round(equityN*(1+(sum(dayNets)/float64(len(dayNets)))/100), 4)
			if equityN > peakN {
				peakN = equityN
			}
			if dd := numutil.Round((peakN-equityN)/peakN*100, 2); dd > mddN {
				mddN = dd
			}
		}
		metrics["net"] = map[string]any{
			"n":            len(nets),
			"win_rate":     numutil.Round(float64(nwins)/float64(len(nets))*100, 1),
			"avg_pnl":      numutil.Round(sum(nets)/float64(len(nets)), 3),
			"total_pnl":    numutil.Round(sum(nets), 2),
			"max_drawdown": mddN,
			"final_equity": numutil.Round(equityN, 2),
		}
	}
	return metrics
}

func tradeDay(tr map[string]any) string {
	if d := dbval.AsString(tr["t1"]); d != "" {
		return d
	}
	return dbval.AsString(tr["date"])
}

func sum(v []float64) float64 {
	total := 0.0
	for _, x := range v {
		total += x
	}
	return total
}

func maxOf(v []float64) float64 {
	m := v[0]
	for _, x := range v[1:] {
		if x > m {
			m = x
		}
	}
	return m
}

func minOf(v []float64) float64 {
	m := v[0]
	for _, x := range v[1:] {
		if x < m {
			m = x
		}
	}
	return m
}
