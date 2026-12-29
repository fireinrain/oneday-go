package auction

import (
	"context"
	"log/slog"
	"math"
	"sort"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	sbase "github.com/fireinrain/oneday-go/backend/internal/strategy"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// ValidationMethod 说明历史验证的成交与成本口径。
type ValidationMethod struct {
	Entry            string   `json:"entry"`
	Exit             string   `json:"exit"`
	CostRoundtripPct float64  `json:"cost_roundtrip_pct"`
	Assumptions      []string `json:"assumptions"`
}

// ValidationIC 是某个交易日的横截面秩相关（Spearman IC）。
type ValidationIC struct {
	Date string  `json:"date"`
	N    int     `json:"n"`
	IC   float64 `json:"ic"`
}

// ValidationGroup 是一组样本的表现统计。
type ValidationGroup struct {
	N         int      `json:"n"`
	AvgRet    *float64 `json:"avg_ret"`
	MedianRet *float64 `json:"median_ret"`
	WinRate   *float64 `json:"win_rate"`
	AvgMFE    *float64 `json:"avg_mfe"`
	AvgMAE    *float64 `json:"avg_mae"`
}

// ValidationSummary 是验证汇总（字段与 Python validation_summary 一致）。
type ValidationSummary struct {
	Days           int                        `json:"days"`
	Samples        int                        `json:"samples"`
	From           *string                    `json:"from"`
	To             *string                    `json:"to"`
	DailyIC        []ValidationIC             `json:"daily_ic"`
	ICMean         *float64                   `json:"ic_mean"`
	ICPositiveRate *float64                   `json:"ic_positive_rate"`
	Groups         map[string]ValidationGroup `json:"groups"`
	All            ValidationGroup            `json:"all"`
	Candidates     ValidationGroup            `json:"candidates"`
	SmallSample    bool                       `json:"small_sample"`
	Notes          []string                   `json:"notes"`
}

// ValidationResult 是 GET /api/auction/validation 的响应数据。
type ValidationResult struct {
	Method         ValidationMethod `json:"method"`
	Dates          []string         `json:"dates"`
	UsedDates      []string         `json:"used_dates"`
	SnapshotsTotal int              `json:"snapshots_total"`
	Excluded       map[string]int   `json:"excluded"`
	ValidationSummary
	// GeneratedAt 是持久化结果的生成时间（RFC3339，北京时间）；纯计算函数不填充。
	GeneratedAt string `json:"generated_at,omitempty"`
	// MaxDates 是生成时请求的验证日期上限（规范化后的 1..240）。
	MaxDates int `json:"max_dates,omitempty"`
}

type validationRow struct {
	date      string
	code      string
	score     float64
	decile    any
	candidate bool
	ret       float64
	mfe       *float64
	mae       *float64
}

// limitDownPriceOf 按昨收与板块幅度计算跌停价（分）。
func limitDownPriceOf(preClose any, code string) *float64 {
	p := finite(preClose)
	if p == nil || *p <= 0 {
		return nil
	}
	raw := *p * (1 - LimitPctOf(code)/100)
	v := math.Floor(raw*100+0.5) / 100
	return &v
}

func barOHLC(bar map[string]any) (o, h, l, c *float64) {
	if bar == nil {
		return nil, nil, nil, nil
	}
	return finite(bar["open"]), finite(bar["high"]), finite(bar["low"]), finite(bar["close"])
}

// barInBasis 返回换算到 baseDate 价格基准的 OHLC 副本，用于跨除权日的 MFE/MAE。
func barInBasis(bar map[string]any, baseDate, date string, events []klineadjust.Event) map[string]any {
	if bar == nil {
		return nil
	}
	out := make(map[string]any, 4)
	for _, key := range []string{"open", "high", "low", "close"} {
		if v := finite(bar[key]); v != nil {
			out[key] = klineadjust.InBasis(*v, baseDate, date, events)
		}
	}
	return out
}

// LimitUpLocked 判断 T 日是否一字涨停封死（买不进）：全天无波动且收在涨停价。
func LimitUpLocked(code string, bar map[string]any, preClose any) bool {
	o, h, l, c := barOHLC(bar)
	if o == nil || h == nil || l == nil || c == nil {
		return false
	}
	mx := math.Max(math.Max(*o, *h), math.Max(*l, *c))
	mn := math.Min(math.Min(*o, *h), math.Min(*l, *c))
	if mx-mn > 1e-6 {
		return false
	}
	lp := LimitUpPriceOf(preClose, code)
	return lp != nil && math.Abs(*c-*lp) <= 0.02
}

// LimitDownLocked 判断 T+1 是否一字跌停封死（卖不出）：全天无波动且收在跌停价。
func LimitDownLocked(code string, bar map[string]any, preClose any) bool {
	o, h, l, c := barOHLC(bar)
	if o == nil || h == nil || l == nil || c == nil {
		return false
	}
	mx := math.Max(math.Max(*o, *h), math.Max(*l, *c))
	mn := math.Min(math.Min(*o, *h), math.Min(*l, *c))
	if mx-mn > 1e-6 {
		return false
	}
	lp := limitDownPriceOf(preClose, code)
	return lp != nil && math.Abs(*c-*lp) <= 0.02
}

// mfeMaePct 计算持仓期间最大有利/不利波动（%），基于给定日线的高/低价。
func mfeMaePct(entry *float64, bars []map[string]any) (*float64, *float64) {
	if entry == nil || *entry <= 0 {
		return nil, nil
	}
	highs := make([]float64, 0, len(bars))
	lows := make([]float64, 0, len(bars))
	for _, b := range bars {
		if h := finite(b["high"]); h != nil && *h > 0 {
			highs = append(highs, *h)
		}
		if l := finite(b["low"]); l != nil && *l > 0 {
			lows = append(lows, *l)
		}
	}
	if len(highs) == 0 || len(lows) == 0 {
		return nil, nil
	}
	maxH, minL := highs[0], lows[0]
	for _, h := range highs {
		if h > maxH {
			maxH = h
		}
	}
	for _, l := range lows {
		if l < minL {
			minL = l
		}
	}
	mfe := numutil.Round((maxH / *entry - 1)*100, 3)
	mae := numutil.Round((minL / *entry - 1)*100, 3)
	return &mfe, &mae
}

// validationLimitUpLookbackDays 是历史验证股票池的涨停回看窗口（自然日，含最新快照日）。
const validationLimitUpLookbackDays = 30

// Validation 计算历史 AQS v2 得分与 T+1 可成交收益的验证（方向性检查，不是收益承诺）。
//
// 严格口径（与 Python auction.validation 一致）：
//   - 信号日 T 的 AQS 用该日 9:25 快照与早于 T 的日 K 计算，与实时快照共用 assembleItems；
//   - 入场：T 日收盘价；出场：T+1 收盘价；成本：strategy/execution 同一套费率；
//   - 剔除：不可 rankable / 不可交易 / 缺日线 / T 日一字涨停买不进 /
//     T+1 一字跌停卖不出 / 价格异常；
//   - MFE/MAE 为 T+1 日相对 T 收盘入场价的高/低点波动（%）。
func (s *Service) Validation(ctx context.Context, maxDates int) (*ValidationResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	allDates, err := s.store.CallAuctionDates(ctx)
	if err != nil {
		return nil, err
	}
	allDates = uniqueSorted(allDates)
	// 保留完整日期序列：assembleItems 计算前 5 日均量需要当日之前的快照，
	// 不能因为本次只验证最近 N 天就丢掉更早的历史日期。
	fullDates := allDates
	n := NormalizeValidationMaxDates(maxDates)
	if len(allDates) > n {
		allDates = allDates[len(allDates)-n:]
	}
	dates := uniqueSorted(allDates)

	method := ValidationMethod{
		Entry:            "T 收盘",
		Exit:             "T+1 收盘",
		CostRoundtripPct: numutil.Round(sbase.CostBuyPct+sbase.CostSellPct, 3),
		Assumptions: []string{
			"T 日 9:25 信号产生后不以竞价成交价回填买入，按 T 日收盘价入场",
			"严格 T+1：T+1 日收盘价卖出，成本用 strategy/execution.py 同一套费率",
			"剔除不可交易/一字涨停买不进/一字跌停卖不出/缺日线样本",
		},
	}
	if len(dates) == 0 {
		summary := validationSummary(nil, 20, 200)
		return &ValidationResult{
			Method: method, Dates: []string{}, UsedDates: []string{},
			SnapshotsTotal: 0, Excluded: map[string]int{},
			ValidationSummary: summary,
		}, nil
	}

	counted := map[string]int{
		"snapshot_rows": 0, "no_score": 0, "not_rankable": 0,
		"not_tradable": 0, "no_next_trading_day": 0,
		"missing_kline_t": 0, "missing_kline_t1": 0,
		"limit_up_locked_t": 0, "limit_down_locked_t1": 0,
		"bad_price": 0, "used": 0,
	}

	// 股票池收口：只验证最近 30 个自然日（截至最新快照日）内出现过涨停的股票。
	// 其余股票不参与计算，既符合业务目标，也避免全市场历史数据同时驻留。
	latestDate := dates[len(dates)-1]
	latest, err := timeutil.ParseDate(latestDate)
	if err != nil {
		return nil, err
	}
	limitUpStart := latest.AddDate(0, 0, -(validationLimitUpLookbackDays - 1)).Format(timeutil.DateLayout)
	universeCodes, err := s.store.LimitUpCodes(ctx, limitUpStart, latestDate)
	if err != nil {
		return nil, err
	}
	universeSet := make(map[string]bool, len(universeCodes))
	codes := make([]string, 0, len(universeCodes))
	for _, c := range universeCodes {
		if c == "" || stockcode.IsExcludedCode(c) || universeSet[c] {
			continue
		}
		universeSet[c] = true
		codes = append(codes, c)
	}
	sort.Strings(codes)
	if len(codes) == 0 {
		summary := validationSummary(nil, 20, 200)
		return &ValidationResult{
			Method: method, Dates: dates, UsedDates: []string{},
			SnapshotsTotal: 0, Excluded: counted,
			ValidationSummary: summary,
		}, nil
	}

	industryMap, err := s.store.IndustryMapFor(ctx, codes)
	if err != nil {
		slog.Default().Warn("竞价验证: 行业映射读取失败，降级为无行业", "error", err)
	}

	klineDates, err := s.store.KlineDatesRecent(ctx, 240)
	if err != nil {
		return nil, err
	}
	before := make([]string, 0)
	inSpan := make([]string, 0)
	after := make([]string, 0)
	for _, x := range klineDates {
		switch {
		case x < dates[0]:
			before = append(before, x)
		case x >= dates[0] && x <= latestDate:
			inSpan = append(inSpan, x)
		case x > latestDate:
			after = append(after, x)
		}
	}
	if len(before) > 30 {
		before = before[len(before)-30:]
	}
	if len(after) > 3 {
		after = after[:3]
	}
	span := uniqueSorted(append(append(append([]string{}, before...), inSpan...), after...))

	barMaps := make(map[string]map[string]map[string]any, len(codes))
	var adjustEvents map[string][]klineadjust.Event
	if len(codes) > 0 && len(span) > 0 {
		klinesByCode, err := s.store.KlineSeriesMany(ctx, codes, span[0], span[len(span)-1])
		if err != nil {
			return nil, err
		}
		adjustEvents, err = s.store.AdjustEventsMany(ctx, codes)
		if err != nil {
			return nil, err
		}
		for code, rows := range klinesByCode {
			m := make(map[string]map[string]any, len(rows))
			for _, r := range rows {
				m[dbval.AsString(r["date"])] = r
			}
			barMaps[code] = m
		}
	}

	// 逐日读取并过滤竞价快照，仅保留股票池内的行和当前日所需的近 6 日窗口。
	// 这样 120 日历史验证不会把全市场所有日期的快照同时放进内存。
	snapCache := make(map[string][]map[string]any, 6)
	loadSnap := func(day string) ([]map[string]any, error) {
		if rows, ok := snapCache[day]; ok {
			return rows, nil
		}
		all, err := s.store.CallAuctionRows(ctx, day)
		if err != nil {
			return nil, err
		}
		rows := make([]map[string]any, 0, len(all))
		for _, r := range all {
			if universeSet[dbval.AsString(r["code"])] {
				rows = append(rows, r)
			}
		}
		snapCache[day] = rows
		return rows, nil
	}

	// 批量推导每个日期的下一交易日（等价逐日 NextOpenDays(d, 1)）。
	nextDays, err := s.store.NextOpenDaysMap(ctx, dates)
	if err != nil {
		return nil, err
	}
	rowsOut := make([]validationRow, 0)
	usedDates := make(map[string]bool)
	for _, d := range dates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		histDays := historyDays(fullDates, d, 5)
		window := make(map[string][]map[string]any, len(histDays)+1)
		for _, hd := range histDays {
			rows, err := loadSnap(hd)
			if err != nil {
				return nil, err
			}
			window[hd] = rows
		}
		cur, err := loadSnap(d)
		if err != nil {
			return nil, err
		}
		window[d] = cur
		needed := make(map[string]bool, len(window))
		for day := range window {
			needed[day] = true
		}
		for day := range snapCache {
			if !needed[day] {
				delete(snapCache, day)
			}
		}

		counted["snapshot_rows"] += len(cur)
		if len(cur) == 0 {
			continue
		}
		t1 := nextDays[d]
		if t1 == "" {
			counted["no_next_trading_day"] += len(cur)
			continue
		}

		// 历史特征只能用严格早于当日的日 K（最多最近 21 根，与 Python 一致）。
		featKlines := make(map[string][]map[string]any, len(cur))
		for _, r := range cur {
			code := dbval.AsString(r["code"])
			if code == "" {
				continue
			}
			bm := barMaps[code]
			if bm == nil {
				featKlines[code] = nil
				continue
			}
			list := make([]map[string]any, 0, 21)
			ds := make([]string, 0, len(bm))
			for k := range bm {
				if k < d {
					ds = append(ds, k)
				}
			}
			sort.Strings(ds)
			if len(ds) > 21 {
				ds = ds[len(ds)-21:]
			}
			for _, k := range ds {
				list = append(list, bm[k])
			}
			featKlines[code] = list
		}

		items, _, _, err := s.assembleItemsWithHistory(ctx, d, cur, industryMap, featKlines, fullDates, window)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			score := finite(it["aqs_score"])
			if score == nil {
				counted["no_score"]++
				continue
			}
			if b, _ := it["aqs_rankable"].(bool); !b {
				counted["not_rankable"]++
				continue
			}
			if b, _ := it["aqs_tradable"].(bool); !b {
				counted["not_tradable"]++
				continue
			}
			code := toString(it["code"])
			bm := barMaps[code]
			var barT, barT1 map[string]any
			if bm != nil {
				barT, barT1 = bm[d], bm[t1]
			}
			if barT == nil {
				counted["missing_kline_t"]++
				continue
			}
			if barT1 == nil {
				counted["missing_kline_t1"]++
				continue
			}
			entry := finite(barT["close"])
			exitPx := finite(barT1["close"])
			if entry == nil || *entry <= 0 || exitPx == nil || *exitPx <= 0 {
				counted["bad_price"]++
				continue
			}
			if LimitUpLocked(code, barT, it["pre_close"]) {
				counted["limit_up_locked_t"]++
				continue
			}
			evs := adjustEvents[code]
			// T+1 若发生除权，跌停判断使用除权参考昨收，收益和 MFE/MAE 统一换算到 T 日基准。
			refPrev := klineadjust.ReferenceClose(*entry, d, t1, evs)
			if LimitDownLocked(code, barT1, refPrev) {
				counted["limit_down_locked_t1"]++
				continue
			}
			adjExit := klineadjust.InBasis(*exitPx, d, t1, evs)
			ret := sbase.NetPnLPct(*entry, adjExit)
			if ret == nil {
				counted["bad_price"]++
				continue
			}
			mfe, mae := mfeMaePct(entry, []map[string]any{barInBasis(barT1, d, t1, evs)})
			cand, _ := it["aqs_candidate"].(bool)
			rowsOut = append(rowsOut, validationRow{
				date: d, code: code, score: *score, decile: it["aqs_decile"],
				candidate: cand, ret: *ret, mfe: mfe, mae: mae,
			})
			counted["used"]++
			usedDates[d] = true
		}
	}

	summary := validationSummary(rowsOut, 20, 200)
	used := make([]string, 0, len(usedDates))
	for d := range usedDates {
		used = append(used, d)
	}
	sort.Strings(used)
	return &ValidationResult{
		Method: method, Dates: dates, UsedDates: used,
		SnapshotsTotal: counted["snapshot_rows"], Excluded: counted,
		ValidationSummary: summary,
	}, nil
}

func uniqueSorted(ss []string) []string {
	if len(ss) == 0 {
		return []string{}
	}
	set := make(map[string]bool, len(ss))
	out := make([]string, 0, len(ss))
	for _, x := range ss {
		if !set[x] {
			set[x] = true
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

// validationSummary 按日 IC / 分位组合 / 候选表现汇总，与 Python validation_summary 一致。
func validationSummary(rows []validationRow, smallDays, smallSamples int) ValidationSummary {
	valid := make([]validationRow, 0, len(rows))
	for _, r := range rows {
		if math.IsNaN(r.score) || math.IsInf(r.score, 0) || math.IsNaN(r.ret) || math.IsInf(r.ret, 0) {
			continue
		}
		valid = append(valid, r)
	}
	byDay := make(map[string][]validationRow)
	for _, r := range valid {
		byDay[r.date] = append(byDay[r.date], r)
	}
	dayKeys := make([]string, 0, len(byDay))
	for d := range byDay {
		dayKeys = append(dayKeys, d)
	}
	sort.Strings(dayKeys)

	dailyIC := make([]ValidationIC, 0)
	ics := make([]float64, 0)
	for _, d := range dayKeys {
		xs := byDay[d]
		if len(xs) < 3 {
			continue
		}
		scores := make([]float64, len(xs))
		rets := make([]float64, len(xs))
		for i, r := range xs {
			scores[i], rets[i] = r.score, r.ret
		}
		if ic := spearmanIC(scores, rets); ic != nil {
			dailyIC = append(dailyIC, ValidationIC{Date: d, N: len(xs), IC: *ic})
			ics = append(ics, *ic)
		}
	}

	groups := make(map[string]ValidationGroup)
	for dec := 1; dec <= 10; dec++ {
		subset := make([]validationRow, 0)
		for _, r := range valid {
			if decileOf(r.decile) == dec {
				subset = append(subset, r)
			}
		}
		g := validationGroupStats(subset)
		if g.N > 0 {
			groups[itoa(dec)] = g
		}
	}
	cands := make([]validationRow, 0)
	for _, r := range valid {
		if r.candidate {
			cands = append(cands, r)
		}
	}
	allG := validationGroupStats(valid)
	candG := validationGroupStats(cands)

	days := len(byDay)
	small := days < smallDays || len(valid) < smallSamples
	notes := make([]string, 0, 3)
	if small {
		notes = append(notes, "样本偏少（"+itoa(days)+" 个交易日 / "+itoa(len(valid))+" 条），只适合方向性检查，不能据此调参")
	}
	notes = append(notes,
		"权重为文档中的第一版研究假设，未用本验证结果拟合，避免过拟合",
		"竞价价已是 9:25 撮合结果：验证按 T 日收盘价买入（涨停开/一字板视为买不进），T+1 卖出并扣除交易成本")

	var icMean, icPos *float64
	if len(ics) > 0 {
		sum := 0.0
		pos := 0
		for _, x := range ics {
			sum += x
			if x > 0 {
				pos++
			}
		}
		m := numutil.Round(sum/float64(len(ics)), 4)
		p := numutil.Round(float64(pos)/float64(len(ics))*100, 1)
		icMean, icPos = &m, &p
	}
	var from, to *string
	if len(dayKeys) > 0 {
		a, b := dayKeys[0], dayKeys[len(dayKeys)-1]
		from, to = &a, &b
	}
	return ValidationSummary{
		Days: days, Samples: len(valid), From: from, To: to,
		DailyIC: dailyIC, ICMean: icMean, ICPositiveRate: icPos,
		Groups: groups, All: allG, Candidates: candG,
		SmallSample: small, Notes: notes,
	}
}

func decileOf(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	default:
		return 0
	}
}

func validationGroupStats(xs []validationRow) ValidationGroup {
	n := len(xs)
	if n == 0 {
		return ValidationGroup{}
	}
	rets := make([]float64, 0, n)
	mfes := make([]float64, 0, n)
	maes := make([]float64, 0, n)
	for _, r := range xs {
		if !math.IsNaN(r.ret) && !math.IsInf(r.ret, 0) {
			rets = append(rets, r.ret)
		}
		if r.mfe != nil && !math.IsNaN(*r.mfe) && !math.IsInf(*r.mfe, 0) {
			mfes = append(mfes, *r.mfe)
		}
		if r.mae != nil && !math.IsNaN(*r.mae) && !math.IsInf(*r.mae, 0) {
			maes = append(maes, *r.mae)
		}
	}
	if len(rets) == 0 {
		return ValidationGroup{N: n}
	}
	sorted := append([]float64(nil), rets...)
	sort.Float64s(sorted)
	sum := 0.0
	win := 0
	for _, x := range rets {
		sum += x
		if x > 0 {
			win++
		}
	}
	avg := numutil.Round(sum/float64(len(rets)), 3)
	med := numutil.Round(*medianOf(sorted), 3)
	wr := numutil.Round(float64(win)/float64(len(rets))*100, 1)
	g := ValidationGroup{N: len(rets), AvgRet: &avg, MedianRet: &med, WinRate: &wr}
	if len(mfes) > 0 {
		v := 0.0
		for _, x := range mfes {
			v += x
		}
		r := numutil.Round(v/float64(len(mfes)), 3)
		g.AvgMFE = &r
	}
	if len(maes) > 0 {
		v := 0.0
		for _, x := range maes {
			v += x
		}
		r := numutil.Round(v/float64(len(maes)), 3)
		g.AvgMAE = &r
	}
	return g
}

func averageRanks(xs []float64) []float64 {
	idx := make([]int, len(xs))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool { return xs[idx[i]] < xs[idx[j]] })
	ranks := make([]float64, len(xs))
	for i := 0; i < len(idx); {
		j := i
		for j+1 < len(idx) && xs[idx[j+1]] == xs[idx[i]] {
			j++
		}
		avg := float64(i+j)/2.0 + 1.0
		for k := i; k <= j; k++ {
			ranks[idx[k]] = avg
		}
		i = j + 1
	}
	return ranks
}

// spearmanIC 秩相关（Spearman）；样本 < 3 或任一侧全同值返回 nil。
func spearmanIC(xs, ys []float64) *float64 {
	if len(xs) != len(ys) || len(xs) < 3 {
		return nil
	}
	rx, ry := averageRanks(xs), averageRanks(ys)
	mx, my := 0.0, 0.0
	for i := range rx {
		mx += rx[i]
		my += ry[i]
	}
	mx /= float64(len(rx))
	my /= float64(len(ry))
	vx, vy, cov := 0.0, 0.0, 0.0
	for i := range rx {
		vx += (rx[i] - mx) * (rx[i] - mx)
		vy += (ry[i] - my) * (ry[i] - my)
		cov += (rx[i] - mx) * (ry[i] - my)
	}
	if vx <= 0 || vy <= 0 {
		return nil
	}
	v := numutil.Round(cov/math.Sqrt(vx*vy), 4)
	return &v
}
