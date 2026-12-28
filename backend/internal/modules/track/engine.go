package track

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/review"
	"github.com/fireinrain/oneday-go/backend/internal/modules/review/storeadapter"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// 跟踪常量（与原实现一致）。
const (
	MaxTrackDays     = 7
	VolShrink        = 0.65
	AvgVolThreshold  = 0.85
	MaxPullPct       = -15.0
	MinAmount        = 2e8
	BoardMax         = 2
	StopLossPct      = -5.0
	TakeProfitRatio  = 2.0
	TrailingActivate = 0.08
	TrailingStep     = 0.03
	RewrapMaxGap     = 3
	CatchUpLookback  = 20
)

// shiftDate 平移自然日；解析失败原样返回。
func shiftDate(date string, days int) string {
	t, err := timeutil.ParseDate(date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format(timeutil.DateLayout)
}

// PoolFromLimitUp 把某日涨停池中的合格标的加入跟踪池，返回新增数量。
//
// 过滤：科创板/北交所/老三板、ST/退市、成交额不足、连板过高、已存在。
// 已入池集合与日线均批量查询，最后一次性批量插入。
func (s *Service) PoolFromLimitUp(ctx context.Context, date string) (int, error) {
	rows, err := s.store.GetPool(ctx, store.PoolLimitUp, date, date)
	if err != nil {
		return 0, err
	}
	existingCodes, err := s.store.TrackExistingCodes(ctx, date)
	if err != nil {
		return 0, err
	}

	// 先完成纯内存过滤，收集需要拉日线的候选代码。
	candidates := make([]map[string]any, 0, len(rows))
	codes := make([]string, 0, len(rows))
	seenCode := make(map[string]bool, len(rows))
	for _, r := range rows {
		code := dbval.String(r, "code")
		if strings.HasPrefix(code, "688") || stockcode.IsExcludedCode(code) {
			continue
		}
		name := dbval.String(r, "name")
		if strings.Contains(name, "ST") || strings.Contains(name, "退") {
			continue
		}
		amount := dbval.OrZero(dbval.Float(r, "amount"))
		if amount < MinAmount {
			continue
		}
		cons := dbval.Int(r, "consecutive")
		if cons == 0 {
			cons = 1
		}
		if cons > BoardMax+1 {
			continue
		}
		if existingCodes[code] {
			continue
		}
		if !seenCode[code] {
			seenCode[code] = true
			codes = append(codes, code)
		}
		candidates = append(candidates, r)
	}
	if len(candidates) == 0 {
		return 0, nil
	}

	klinesByCode, err := s.store.KlineSeriesMany(ctx, codes, shiftDate(date, -10), date)
	if err != nil {
		return 0, err
	}
	adjustEvents, err := s.store.AdjustEventsMany(ctx, codes)
	if err != nil {
		return 0, err
	}

	pending := make([]map[string]any, 0, len(candidates))
	for _, r := range candidates {
		code := dbval.String(r, "code")
		name := dbval.String(r, "name")
		amount := dbval.OrZero(dbval.Float(r, "amount"))
		cons := dbval.Int(r, "consecutive")
		if cons == 0 {
			cons = 1
		}

		ztClose := dbval.OrZero(dbval.Float(r, "price"))
		ztOpen, ztLow := ztClose, ztClose

		klines := rowsToBaseForward(klinesByCode[code], date, adjustEvents[code])
		var prevK map[string]any
		if len(klines) > 1 {
			prevK = klines[len(klines)-2]
		}
		if len(klines) > 0 {
			k := klines[len(klines)-1]
			if v := dbval.Float(k, "close"); v != nil {
				ztClose = *v
			}
			if v := dbval.Float(k, "open"); v != nil {
				ztOpen = *v
			} else {
				ztOpen = ztClose
			}
			if v := dbval.Float(k, "low"); v != nil {
				ztLow = *v
			} else {
				ztLow = ztClose
			}
		}
		if ztClose <= 0 {
			continue
		}

		var prevClose, prevLow *float64
		if prevK != nil {
			prevClose = dbval.Float(prevK, "close")
			prevLow = dbval.Float(prevK, "low")
		}
		supports := ComputeSupports(ztClose, ztOpen, ztLow, prevClose, prevLow)

		var ztVol *float64
		if len(klines) > 0 {
			ztVol = dbval.Float(klines[0], "volume")
		}
		if (ztVol == nil || *ztVol == 0) && amount != 0 && ztClose != 0 {
			pct := dbval.OrZero(dbval.Float(r, "pct"))
			if pct == 0 {
				pct = 10.0
			}
			v := amount / (ztClose / (1 + pct/100))
			ztVol = &v
		}

		row := map[string]any{
			"code": code, "name": name, "zt_date": date,
			"zt_close": ztClose, "zt_open": ztOpen, "zt_low": ztLow,
			"zt_volume":      ztVol,
			"zt_amount":      r["amount"],
			"zt_turnover":    r["turnover"],
			"zt_consecutive": cons,
			"zt_first_seal":  r["first_seal"],
			"zt_break_count": r["break_count"],
			"zt_industry":    r["industry"],
			"status":         "watching",
		}
		for k, v := range supports {
			row[k] = v
		}
		pending = append(pending, row)
	}
	if len(pending) == 0 {
		return 0, nil
	}
	added, err := s.store.AddTrackPools(ctx, pending)
	if err != nil {
		return 0, err
	}
	return added, nil
}

// AddManual 手动把一只票加入跟踪池；已存在或数据不足返回 0。
func (s *Service) AddManual(ctx context.Context, code, ztDate string) (int64, error) {
	if stockcode.IsExcludedCode(code) {
		return 0, apperr.BadRequest("已按规则排除北交所/北证/新三板股票")
	}
	if normalized := stockcode.Normalize(code); normalized != "" {
		code = normalized
	}
	existing, err := s.store.TrackByCodeZT(ctx, code, ztDate)
	if err != nil {
		return 0, err
	}
	if existing != nil {
		return 0, nil
	}

	pool, err := s.store.GetPool(ctx, store.PoolLimitUp, ztDate, ztDate)
	if err != nil {
		return 0, err
	}
	var poolInfo map[string]any
	for _, r := range pool {
		if dbval.String(r, "code") == code {
			poolInfo = r
			break
		}
	}

	klines, err := s.store.KlineRange(ctx, code, shiftDate(ztDate, -10), ztDate)
	if err != nil {
		return 0, err
	}
	adjustEvents, err := s.store.AdjustEvents(ctx, code)
	if err != nil {
		return 0, err
	}
	klines = rowsToBaseForward(klines, ztDate, adjustEvents)
	var prevK map[string]any
	if len(klines) > 1 {
		prevK = klines[len(klines)-2]
	}
	var k map[string]any
	if len(klines) > 0 {
		k = klines[len(klines)-1]
	}

	ztClose := 0.0
	if k != nil {
		ztClose = dbval.OrZero(dbval.Float(k, "close"))
	}
	if ztClose == 0 && poolInfo != nil {
		ztClose = dbval.OrZero(dbval.Float(poolInfo, "price"))
	}
	if ztClose <= 0 {
		return 0, nil
	}
	ztOpen := ztClose
	if k != nil {
		if v := dbval.Float(k, "open"); v != nil {
			ztOpen = *v
		}
	}
	ztLow := ztClose
	if k != nil {
		if v := dbval.Float(k, "low"); v != nil {
			ztLow = *v
		}
	}

	var prevClose, prevLow *float64
	if prevK != nil {
		prevClose = dbval.Float(prevK, "close")
		prevLow = dbval.Float(prevK, "low")
	}
	supports := ComputeSupports(ztClose, ztOpen, ztLow, prevClose, prevLow)

	var ztVol *float64
	if k != nil {
		ztVol = dbval.Float(k, "volume")
	}
	if (ztVol == nil || *ztVol == 0) && poolInfo != nil {
		if amt := dbval.OrZero(dbval.Float(poolInfo, "amount")); amt != 0 {
			pct := dbval.OrZero(dbval.Float(poolInfo, "pct"))
			if pct == 0 {
				pct = 10.0
			}
			v := amt / (ztClose / (1 + pct/100))
			ztVol = &v
		}
	}

	row := map[string]any{
		"code": code, "name": dbval.String(poolInfo, "name"), "zt_date": ztDate,
		"zt_close": ztClose, "zt_open": ztOpen, "zt_low": ztLow,
		"zt_volume":      ztVol,
		"zt_amount":      firstAny(k, "amount", poolInfo, "amount"),
		"zt_turnover":    firstAny(k, "turnover", poolInfo, "turnover"),
		"zt_consecutive": consOf(poolInfo),
		"zt_first_seal":  poolFirst(poolInfo, "first_seal"),
		"zt_break_count": poolFirst(poolInfo, "break_count"),
		"zt_industry":    poolFirst(poolInfo, "industry"),
		"status":         "watching",
	}
	for kk, v := range supports {
		row[kk] = v
	}
	return s.store.AddTrackPool(ctx, row)
}

// firstAny 复刻 `pool.get(k) or kline.get(k)`。
func firstAny(kline map[string]any, klKey string, poolInfo map[string]any, pKey string) any {
	if poolInfo != nil {
		if v := poolInfo[pKey]; v != nil {
			return v
		}
	}
	if kline != nil {
		return kline[klKey]
	}
	return nil
}

func poolFirst(poolInfo map[string]any, key string) any {
	if poolInfo == nil {
		return nil
	}
	return poolInfo[key]
}

func consOf(poolInfo map[string]any) int {
	if poolInfo != nil {
		if n := dbval.Int(poolInfo, "consecutive"); n != 0 {
			return n
		}
	}
	return 1
}

// ---- 状态流转 ----

var cnZone = timeutil.CN

// allTradingDates 带 30s 进程内缓存（原实现同样如此，避免每票重复查日历）。
func (s *Service) allTradingDates(ctx context.Context) ([]string, error) {
	s.datesMu.Lock()
	defer s.datesMu.Unlock()
	if s.datesCache != nil && time.Since(s.datesAt) < 30*time.Second {
		return s.datesCache, nil
	}
	dates, err := s.store.PoolDates(ctx)
	if err != nil {
		return nil, err
	}
	s.datesCache, s.datesAt = dates, time.Now()
	return dates, nil
}

func (s *Service) tradingDatesAfter(ctx context.Context, ztDate string) ([]string, error) {
	dates, err := s.allTradingDates(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(dates))
	for _, d := range dates {
		if d > ztDate {
			out = append(out, d)
		}
	}
	return out, nil
}

// marketCycle 计算情绪周期；失败退回「震荡」（与原实现一致）。
func (s *Service) marketCycle(ctx context.Context, date string) string {
	ov, err := review.NewService(storeadapter.NewFromSource(s.store), nil).DailyOverview(ctx, date)
	if err != nil {
		return "震荡"
	}
	return ClassifyCycle(ov.ZTCount, ov.DTCount, ov.SealRate, ov.MaxHeight, ov.AmountChg)
}

// sectorMomentum 返回行业资金动量 0~1。
func (s *Service) sectorMomentum(ctx context.Context, industry, date string) float64 {
	if industry == "" {
		return 0
	}
	flows, err := s.store.SectorFlow(ctx, date, "industry", store.FlowEM)
	if err != nil {
		return 0
	}
	for _, flow := range flows {
		if dbval.String(flow, "name") != industry {
			continue
		}
		mainNet := dbval.OrZero(dbval.Float(flow, "main_net"))
		mainRatio := dbval.OrZero(dbval.Float(flow, "main_ratio"))
		if mainNet > 0 && mainRatio > 0 {
			return math.Min(1, mainRatio/10)
		}
		return 0
	}
	return 0
}

// RefreshEntered 推进已入场记录的止损/止盈/移动止损。
func (s *Service) RefreshEntered(ctx context.Context, track map[string]any) (map[string]any, error) {
	tid := int64(dbval.Int(track, "id"))
	code := dbval.String(track, "code")
	meta := parseMeta(dbval.String(track, "meta_json"))

	entryPrice := firstTruthyAny(meta["entered_price"], track["entry_price"])
	entryStop := firstTruthyAny(meta["entered_stop"], track["entry_stop"])
	if entryPrice <= 0 {
		return map[string]any{"updated": false}, nil
	}
	basisDate := dbval.AsString(meta["basis_date"])
	enteredAt := dbval.AsString(meta["entered_at"])
	enteredDate := ""
	if enteredAt != "" {
		if len(enteredAt) >= 10 {
			enteredDate = strings.ReplaceAll(enteredAt[:10], "-", "")
		} else {
			enteredDate = strings.ReplaceAll(enteredAt, "-", "")
		}
	}
	today := s.now().In(cnZone).Format(timeutil.DateLayout)
	// 只读取入场日（未记录入场日时从头）到今天的日线，避免整段历史全量加载。
	start := "19000101"
	if enteredDate != "" {
		start = enteredDate
	}
	klines, err := s.store.KlineRange(ctx, code, start, today)
	if err != nil {
		return nil, err
	}
	if len(klines) == 0 {
		return map[string]any{"updated": false}, nil
	}
	sort.SliceStable(klines, func(i, j int) bool {
		return dbval.String(klines[i], "date") < dbval.String(klines[j], "date")
	})
	if basisDate != "" {
		// 新记录：后续日线还原到入场基准日价格轴；旧记录无 basis_date 仍按原始逻辑兼容。
		events, err := s.store.AdjustEvents(ctx, code)
		if err != nil {
			return nil, err
		}
		klines = rowsToBaseBackward(klines, basisDate, events)
	}
	skipDate := enteredDate
	if basisDate != "" {
		skipDate = basisDate
	}

	peak := firstTruthyAny(meta["peak_price"], entryPrice)
	trailingActive := false
	if b, ok := meta["trailing_active"].(bool); ok {
		trailingActive = b
	}

	closeExit := func(d, reason string, exitPrice float64, exitType string) (map[string]any, error) {
		meta["exit_price"] = exitPrice
		meta["exit_type"] = exitType
		if err := s.store.UpdateTrackPool(ctx, tid, map[string]any{
			"status": "exited", "exit_reason": reason, "exit_date": d,
			"meta_json": marshalMeta(meta),
		}); err != nil {
			return nil, err
		}
		return map[string]any{"updated": true}, nil
	}

	for _, k := range klines {
		d := dbval.String(k, "date")
		if skipDate != "" && d <= skipDate {
			continue
		}
		if d > today {
			break
		}
		c := dbval.OrZero(dbval.Float(k, "close"))
		h := dbval.OrZero(dbval.Float(k, "high"))
		lo := dbval.OrZero(dbval.Float(k, "low"))

		if h > peak {
			peak = h
		}
		if peak/entryPrice-1 >= TrailingActivate {
			trailingActive = true
		}
		if lo <= entryStop {
			return closeExit(d, "stop_loss", entryStop, "stop_loss")
		}
		risk := entryPrice - entryStop
		target := entryPrice + risk*TakeProfitRatio
		if h >= target {
			return closeExit(d, "take_profit", target, "take_profit")
		}
		if trailingActive {
			trailingStop := peak * (1 - TrailingStep)
			if c < trailingStop {
				return closeExit(d, "trailing_stop", numutil.Round(c, 3), "trailing_stop")
			}
		}
	}

	meta["peak_price"] = numutil.Round(peak, 3)
	meta["trailing_active"] = trailingActive
	if err := s.store.UpdateTrackPool(ctx, tid, map[string]any{"meta_json": marshalMeta(meta)}); err != nil {
		return nil, err
	}
	return map[string]any{"updated": true}, nil
}

// RefreshOne 推进一只未入场记录：写每日明细、判断过期/破位/深调/派发、
// 计算入场信号并更新状态。
func (s *Service) RefreshOne(ctx context.Context, track map[string]any) (map[string]any, error) {
	tid := int64(dbval.Int(track, "id"))
	code := dbval.String(track, "code")
	ztDate := dbval.String(track, "zt_date")
	ztClose := dbval.OrZero(dbval.Float(track, "zt_close"))
	ztVolume := dbval.OrZero(dbval.Float(track, "zt_volume"))
	if ztVolume == 0 {
		ztVolume = 1
	}
	supportClose := dbval.OrZero(dbval.Float(track, "support_close"))
	supportHalf := dbval.OrZero(dbval.Float(track, "support_half"))
	supportOpen := dbval.OrZero(dbval.Float(track, "support_open"))
	supportLow := dbval.OrZero(dbval.Float(track, "support_low"))

	datesAfter, err := s.tradingDatesAfter(ctx, ztDate)
	if err != nil {
		return nil, err
	}
	if len(datesAfter) == 0 {
		return map[string]any{"updated": false}, nil
	}
	today := s.now().In(cnZone).Format(timeutil.DateLayout)
	klinesAll, err := s.store.KlineRange(ctx, code, ztDate, today)
	if err != nil {
		return nil, err
	}
	if len(klinesAll) == 0 {
		return map[string]any{"updated": false}, nil
	}
	adjustEvents, err := s.store.AdjustEvents(ctx, code)
	if err != nil {
		return nil, err
	}
	klinesAll = rowsToBaseBackward(klinesAll, ztDate, adjustEvents)

	byDate := make(map[string]map[string]any, len(klinesAll))
	closes := make([]float64, 0, len(klinesAll))
	validDates := make([]string, 0, len(klinesAll))
	for _, k := range klinesAll {
		byDate[dbval.String(k, "date")] = k
		if v := dbval.Float(k, "close"); v != nil && *v != 0 {
			closes = append(closes, *v)
			validDates = append(validDates, dbval.String(k, "date"))
		}
	}
	ma5List := ComputeMA(closes, 5)
	ma10List := ComputeMA(closes, 10)
	dateToMA5 := make(map[string]float64)
	dateToMA10 := make(map[string]float64)
	for i, d := range validDates {
		if v, ok := ma5List[i].(float64); ok {
			dateToMA5[d] = v
		}
		if v, ok := ma10List[i].(float64); ok {
			dateToMA10[d] = v
		}
	}

	existing, err := s.store.TrackDaily(ctx, tid)
	if err != nil {
		return nil, err
	}
	existingDates := make(map[string]bool, len(existing))
	for _, d := range existing {
		existingDates[dbval.String(d, "date")] = true
	}

	dailyRows := make([]map[string]any, 0, len(datesAfter))
	prevClose := ztClose
	volSum := 0.0
	volCount := 0

	for dayIdx, d := range datesAfter {
		idx := dayIdx + 1
		if d > today {
			break
		}
		k, ok := byDate[d]
		if !ok {
			continue
		}
		c := dbval.OrZero(dbval.Float(k, "close"))
		o := dbval.OrZero(dbval.Float(k, "open"))
		h := dbval.OrZero(dbval.Float(k, "high"))
		lo := dbval.OrZero(dbval.Float(k, "low"))
		v := dbval.OrZero(dbval.Float(k, "volume"))
		amt := dbval.OrZero(dbval.Float(k, "amount"))
		to := dbval.OrZero(dbval.Float(k, "turnover"))

		pullPct := 0.0
		if ztClose != 0 {
			pullPct = numutil.Round((c/ztClose-1)*100, 2)
		}
		volRatio := 0.0
		if ztVolume != 0 {
			volRatio = numutil.Round(v/ztVolume, 3)
		}
		volSum += v
		volCount++

		aboveSup := NearestSupport(c, supportClose, supportHalf, supportOpen, supportLow)
		shadow := safeLowerShadow(o, c, h, lo)
		doji := boolInt(IsDoji(o, c, h, lo))
		staple := boolInt(IsStaple(c, &prevClose, o, h, lo))
		aboveMA5, aboveMA10 := 0, 0
		if ma5, ok := dateToMA5[d]; ok && c >= ma5 {
			aboveMA5 = 1
		}
		if ma10, ok := dateToMA10[d]; ok && c >= ma10 {
			aboveMA10 = 1
		}
		fib := 0
		if IsFibDay(idx) {
			fib = 1
		}

		dailyRows = append(dailyRows, map[string]any{
			"track_id": tid, "date": d, "day_index": idx,
			"open": o, "high": h, "low": lo, "close": c,
			"volume": v, "amount": amt, "turnover": to,
			"pull_pct": pullPct, "vol_ratio": volRatio,
			"above_support": aboveSup, "lower_shadow": shadow,
			"is_doji": doji, "is_staple": staple,
			"above_ma5": aboveMA5, "above_ma10": aboveMA10, "is_fib_window": fib,
		})
		prevClose = c
	}

	if len(dailyRows) == 0 {
		return map[string]any{"updated": false}, nil
	}
	newRows := make([]map[string]any, 0, len(dailyRows))
	for _, r := range dailyRows {
		if !existingDates[dbval.String(r, "date")] {
			newRows = append(newRows, r)
		}
	}
	if len(newRows) > 0 {
		if err := s.store.SaveTrackDaily(ctx, newRows); err != nil {
			return nil, err
		}
	}

	last := dailyRows[len(dailyRows)-1]
	latestDate := dbval.String(last, "date")
	latestClose := dbval.OrZero(dbval.AsFloat(last["close"]))
	daysSinceZT := dbval.Int(last, "day_index")
	pullPct := dbval.OrZero(dbval.AsFloat(last["pull_pct"]))
	volRatio := dbval.OrZero(dbval.AsFloat(last["vol_ratio"]))
	avgVR := 0.0
	if ztVolume != 0 && volCount > 0 {
		avgVR = numutil.Round((volSum/float64(volCount))/ztVolume, 3)
	}
	supportLevel := dbval.String(last, "above_support")

	update := map[string]any{
		"latest_date": latestDate, "latest_close": latestClose,
		"days_since_zt": daysSinceZT, "pull_pct": pullPct,
		"vol_ratio": volRatio, "avg_vol_ratio": avgVR,
		"support_level": supportLevel,
	}
	finish := func(extra map[string]any, ready bool) (map[string]any, error) {
		for k, v := range extra {
			update[k] = v
		}
		if err := s.store.UpdateTrackPool(ctx, tid, update); err != nil {
			return nil, err
		}
		return map[string]any{"updated": true, "ready": ready}, nil
	}

	if dbval.String(track, "status") == "watching" && daysSinceZT >= 2 && latestClose < ztClose {
		update["status"] = "pulling_back"
	}
	if daysSinceZT > MaxTrackDays {
		return finish(map[string]any{"status": "expired", "exit_reason": "max_days", "exit_date": latestDate}, false)
	}
	if supportLevel == "broken" {
		return finish(map[string]any{"status": "exited", "exit_reason": "broken_support", "exit_date": latestDate}, false)
	}
	if pullPct < MaxPullPct {
		return finish(map[string]any{"status": "exited", "exit_reason": "too_deep", "exit_date": latestDate}, false)
	}
	if CheckDistribution(dailyRows) {
		return finish(map[string]any{"status": "exited", "exit_reason": "distribution", "exit_date": latestDate}, false)
	}

	env := s.marketCycle(ctx, latestDate)
	momentum := s.sectorMomentum(ctx, dbval.String(track, "zt_industry"), latestDate)
	signal := DetectEntry(dailyRows, track, dateToMA5, env, momentum)

	status := dbval.String(track, "status")
	becameReady := false
	switch status {
	case "watching", "pulling_back":
		if signal != nil {
			update["status"] = "ready"
			update["entry_signal"] = signal["signal"]
			update["entry_score"] = signal["score"]
			update["entry_price"] = signal["price"]
			update["entry_stop"] = signal["stop"]
			update["entry_confirm"] = signal["confirm"]
			becameReady = true
		}
	case "ready":
		if signal != nil {
			update["entry_signal"] = signal["signal"]
			update["entry_score"] = signal["score"]
			update["entry_price"] = signal["price"]
			update["entry_stop"] = signal["stop"]
			update["entry_confirm"] = signal["confirm"]
		} else {
			update["status"] = "pulling_back"
			update["entry_signal"] = nil
			update["entry_score"] = nil
			update["entry_price"] = nil
			update["entry_stop"] = nil
			update["entry_confirm"] = nil
		}
	}
	return finish(nil, becameReady)
}

// RefreshAll 先补入池、再推进所有 active 记录。
func (s *Service) RefreshAll(ctx context.Context, lookback int) (map[string]any, error) {
	catch, err := s.CatchUpPool(ctx, "", "", lookback)
	if err != nil {
		return nil, err
	}
	// 原实现使用 get_track_pool() 默认参数（todo 视图）。
	tracks, err := s.store.TrackPool(ctx, store.TrackFilter{
		SortBy: "entry_score", SortDir: "desc", View: "todo",
	})
	if err != nil {
		return nil, err
	}
	active := make([]map[string]any, 0, len(tracks))
	for _, tr := range tracks {
		switch dbval.String(tr, "status") {
		case "watching", "pulling_back", "ready", "entered":
			active = append(active, tr)
		}
	}
	if len(active) == 0 {
		return map[string]any{"updated": 0, "ready": 0, "catch_up": catch}, nil
	}

	updated, readyCount := 0, 0
	for _, tr := range active {
		var res map[string]any
		if dbval.String(tr, "status") == "entered" {
			res, err = s.RefreshEntered(ctx, tr)
		} else {
			res, err = s.RefreshOne(ctx, tr)
		}
		if err != nil {
			return nil, err
		}
		if b, ok := res["updated"].(bool); ok && b {
			updated++
		}
		if b, ok := res["ready"].(bool); ok && b {
			readyCount++
		}
	}
	return map[string]any{"updated": updated, "ready": readyCount, "catch_up": catch}, nil
}

// CatchUpPool 补齐「涨停池有、但从未入池」的交易日。
func (s *Service) CatchUpPool(ctx context.Context, start, end string, lookback int) (map[string]any, error) {
	dates, err := s.allTradingDates(ctx)
	if err != nil {
		return nil, err
	}
	filtered := make([]string, 0, len(dates))
	for _, d := range dates {
		if end != "" && d > end {
			continue
		}
		if start != "" && d < start {
			continue
		}
		filtered = append(filtered, d)
	}
	if start == "" && lookback > 0 && len(filtered) > lookback {
		filtered = filtered[len(filtered)-lookback:]
	}
	if len(filtered) == 0 {
		return map[string]any{"scanned": 0, "missing": []string{}, "added": 0}, nil
	}

	admitted, err := s.store.DistinctTrackZTDates(ctx)
	if err != nil {
		return nil, err
	}
	admittedSet := make(map[string]bool, len(admitted))
	for _, d := range admitted {
		admittedSet[d] = true
	}
	gaps := make([]string, 0)
	for _, d := range filtered {
		if !admittedSet[d] {
			gaps = append(gaps, d)
		}
	}

	added := 0
	filled, empty := make([]string, 0), make([]string, 0)
	for _, d := range gaps {
		n, err := s.PoolFromLimitUp(ctx, d)
		if err != nil {
			continue // 逐日隔离：某天失败不中断整段补跑
		}
		added += n
		if n > 0 {
			filled = append(filled, d)
		} else {
			empty = append(empty, d)
		}
	}

	const cap = 20
	return map[string]any{
		"scanned":       len(filtered),
		"filled":        head(filled, cap),
		"filled_total":  len(filled),
		"empty":         head(empty, cap),
		"empty_total":   len(empty),
		"added":         added,
		"missing":       head(gaps, cap),
		"missing_total": len(gaps),
	}, nil
}

func head(list []string, n int) []string {
	if len(list) > n {
		return list[:n]
	}
	return list
}

func parseMeta(raw string) map[string]any {
	out := map[string]any{}
	if raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		slog.Default().Debug("涨停跟踪: meta_json 解析失败，按空元数据继续", "error", err)
	}
	return out
}

func marshalMeta(meta map[string]any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(meta); err != nil {
		return "{}"
	}
	return strings.TrimRight(b.String(), "\n")
}

func firstTruthyAny(values ...any) float64 {
	for _, v := range values {
		if f := dbval.AsFloat(v); f != nil && *f != 0 {
			return *f
		}
	}
	return 0
}

func safeLowerShadow(o, c, h, lo float64) float64 {
	rng := h - lo
	if rng <= 0 {
		return 0
	}
	return numutil.Round((math.Min(o, c)-lo)/rng, 3)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
