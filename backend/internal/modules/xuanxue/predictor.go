package xuanxue

import (
	"context"
	"sort"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

const (
	kVolRat = 1.2
	kTop    = 12
	kOnlyZT = true
)

var tierNames = []string{"共振", "宜攻", "盘面强", "随缘"}

// Predict 返回预测日 date 的五行候选池（date 须为有日 K 的交易日）。
func (s *Service) Predict(ctx context.Context, date string) (map[string]any, error) {
	if s.store == nil {
		return nil, apperr.New(502, 502, "数据库未配置")
	}
	ds, err := s.store.KlineDatesBefore(ctx, date, 1, true)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(ds) == 0 {
		return map[string]any{"date": date, "error": "无前一日行情", "total": 0, "candidates": []map[string]any{}}, nil
	}
	base := ds[0]
	prevDates, err := s.store.KlineDatesBefore(ctx, base, 6, false)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(prevDates) < 2 {
		return map[string]any{"date": date, "base": base, "error": "基准不足", "total": 0, "candidates": []map[string]any{}}, nil
	}
	yPrev := prevDates[1]
	avgDates := prevDates[1:]

	kline, err := s.store.DayKlines(ctx, prevDates)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	baseRows := kline[base]
	baseCodes := make([]string, 0, len(baseRows))
	for code := range baseRows {
		baseCodes = append(baseCodes, code)
	}
	sort.Strings(baseCodes)
	adjustEvents, err := s.store.AdjustEventsMany(ctx, baseCodes)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	yPrevClose := make(map[string]float64)
	for code, v := range kline[yPrev] {
		if v.Close != nil {
			// 昨收换算为基准日的除权参考价，避免除权日被误判为弱势/强势。
			yPrevClose[code] = klineadjust.ReferenceClose(*v.Close, yPrev, base, adjustEvents[code])
		}
	}
	avgVol := make(map[string][]float64)
	for _, d := range avgDates {
		for code, v := range kline[d] {
			if v.Volume != nil {
				avgVol[code] = append(avgVol[code], *v.Volume)
			}
		}
	}

	ztRows, err := s.store.GetPool(ctx, store.PoolLimitUp, base, base)
	if err != nil {
		return nil, apperr.New(502, 502, "涨停池读取失败: "+err.Error())
	}
	ztMeta := make(map[string]map[string]any)
	for _, r := range ztRows {
		code := dbval.String(r, "code")
		if stockcode.IsExcludedCode(code) {
			continue
		}
		if _, ok := ztMeta[code]; !ok {
			ztMeta[code] = r
		}
	}

	// 候选池 ②：昨日收盘 ≥5% 且未涨停。
	strongRows := make(map[string]map[string]any)
	for code, v := range baseRows {
		if stockcode.IsExcludedCode(code) {
			continue
		}
		yc, ok := yPrevClose[code]
		if !ok || yc <= 0 || v.Close == nil {
			continue
		}
		pct := (*v.Close - yc) / yc * 100
		if pct < 5.0 {
			continue
		}
		if _, isZT := ztMeta[code]; isZT {
			continue
		}
		mean := avgOf(avgVol[code])
		vr := 0.0
		if mean > 0 && v.Volume != nil {
			vr = *v.Volume / mean
		}
		strongRows[code] = map[string]any{
			"code": code, "pct": numutil.Round(pct, 2), "close": v.Close,
			"vol_ratio": numutil.Round(vr, 2), "turnover": v.Turnover, "amount": v.Amount,
			"name": "", "industry": "", "wx": "", "tier": 3,
			"consecutive": nil, "src": "strong",
		}
	}

	cands := make([]map[string]any, 0, len(ztMeta)+len(strongRows))
	seen := make(map[string]bool)
	// 原实现遍历 zt_meta（由 ORDER BY date, code 的池行构建），顺序为代码升序；
	// Go map 无序，这里显式排序以保持 dropped / candidates 的稳定顺序。
	ztCodes := make([]string, 0, len(ztMeta))
	for code := range ztMeta {
		ztCodes = append(ztCodes, code)
	}
	sort.Strings(ztCodes)
	for _, code := range ztCodes {
		meta := ztMeta[code]
		kv, ok := baseRows[code]
		if !ok {
			continue
		}
		mean := avgOf(avgVol[code])
		vr := 0.0
		if mean > 0 && kv.Volume != nil {
			vr = *kv.Volume / mean
		}
		cands = append(cands, map[string]any{
			"code": code, "name": dbval.String(meta, "name"),
			// 原实现用 meta.get("industry","")：列存在但为 NULL 时值是 None。
			"industry":    meta["industry"],
			"pct":         numutil.Round(dbval.OrZero(dbval.Float(meta, "pct")), 2),
			"close":       kv.Close,
			"vol_ratio":   numutil.Round(vr, 2),
			"turnover":    meta["turnover"],
			"amount":      meta["amount"],
			"consecutive": meta["consecutive"],
			"wx":          "", "tier": 3, "src": "zt",
		})
		seen[code] = true
	}
	for code, item := range strongRows {
		if !seen[code] {
			cands = append(cands, item)
		}
	}

	// 量比过滤。
	filtered := cands[:0]
	for _, c1 := range cands {
		if vr, ok := c1["vol_ratio"].(float64); ok && vr >= kVolRat {
			filtered = append(filtered, c1)
		}
	}
	cands = filtered

	if kOnlyZT {
		ztOnly := cands[:0]
		for _, c1 := range cands {
			if c1["src"] == "zt" {
				ztOnly = append(ztOnly, c1)
			}
		}
		cands = ztOnly
	}

	names, err := s.store.StockNames(ctx)
	if err != nil {
		names = map[string]string{}
	}
	codes := make([]string, 0, len(cands))
	for _, c1 := range cands {
		code := dbval.String(c1, "code")
		if stockcode.IsExcludedCode(code) {
			continue
		}
		codes = append(codes, code)
		if dbval.String(c1, "name") == "" {
			if n, ok := names[code]; ok {
				c1["name"] = n
			} else {
				c1["name"] = code
			}
		}
		if wx := IndustryWX(dbval.String(c1, "industry")); wx != "" {
			c1["wx"] = wx
		} else {
			c1["wx"] = ""
		}
	}

	tech, err := s.techMetrics(ctx, codes, base)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	dropped := make([]map[string]any, 0)
	keep := make([]map[string]any, 0, len(cands))
	for _, c1 := range cands {
		tm := tech[dbval.String(c1, "code")]
		if tm != nil {
			c1["pos60"], c1["ma20_slope"], c1["h60"] = tm["pos60"], tm["ma20_slope"], tm["h60"]
		} else {
			c1["pos60"], c1["ma20_slope"], c1["h60"] = nil, nil, nil
		}
		if hi, ok := c1["pos60"].(float64); ok && hi >= 96.0 && dbval.OrZero(dbval.AsFloat(c1["pct"])) < 9.5 {
			c1["dropped"] = true
			c1["drop_reason"] = "高位滞涨: 60日高点内96%+且昨日未封板，疑似反抽出货"
			dropped = append(dropped, c1)
			continue
		}
		keep = append(keep, c1)
	}
	cands = keep

	cal, err := Daily(date)
	if err != nil {
		return nil, apperr.BadRequest(err.Error())
	}
	attack := cal["attack_wx"].([]string)
	avoid := cal["avoid_wx"].([]string)

	wxCnt := make(map[string]int)
	for _, r := range ztRows {
		if w := IndustryWX(dbval.String(r, "industry")); w != "" {
			wxCnt[w]++
		}
	}
	tot := 0
	for _, n := range wxCnt {
		tot += n
	}
	strong := make([]string, 0, 5)
	for _, w := range WxSet {
		if tot > 0 && float64(wxCnt[w])/float64(tot) > 0.2 {
			strong = append(strong, w)
		}
	}
	sort.SliceStable(strong, func(i, j int) bool { return wxCnt[strong[i]] > wxCnt[strong[j]] })

	for _, c1 := range cands {
		wx := dbval.String(c1, "wx")
		inAttack := containsString(attack, wx)
		inStrong := containsString(strong, wx)
		switch {
		case wx == "":
			c1["tier"] = 3
		case inAttack && inStrong:
			c1["tier"] = 0
		case inAttack:
			c1["tier"] = 1
		case inStrong:
			c1["tier"] = 2
		default:
			c1["tier"] = 3
		}
		vrd := dbval.OrZero(dbval.AsFloat(c1["vol_ratio"]))
		if vrd > 8 {
			vrd = 8
		}
		c1["vr_disp"] = vrd
	}

	sort.SliceStable(cands, func(i, j int) bool {
		ti, tj := dbval.Int(cands[i], "tier"), dbval.Int(cands[j], "tier")
		if ti != tj {
			return ti < tj
		}
		vi, vj := dbval.OrZero(dbval.AsFloat(cands[i]["vr_disp"])), dbval.OrZero(dbval.AsFloat(cands[j]["vr_disp"]))
		if vi != vj {
			return vi > vj
		}
		return dbval.OrZero(dbval.AsFloat(cands[i]["pct"])) > dbval.OrZero(dbval.AsFloat(cands[j]["pct"]))
	})

	groups := map[string][]map[string]any{"共振": {}, "宜攻": {}, "盘面强": {}, "随缘": {}}
	cut := kTop * 3
	if len(cands) < cut {
		cut = len(cands)
	}
	for _, c1 := range cands[:cut] {
		name := tierNames[dbval.Int(c1, "tier")]
		groups[name] = append(groups[name], c1)
	}

	top := make([]map[string]any, 0, 6)
	for _, c1 := range cands {
		if dbval.Int(c1, "tier") <= 1 {
			top = append(top, c1)
			if len(top) >= 6 {
				break
			}
		}
	}

	limit := func(list []map[string]any, n int) []map[string]any {
		if len(list) > n {
			return list[:n]
		}
		return list
	}
	return map[string]any{
		"date": date, "base": base, "attack": attack, "avoid": avoid, "strong": strong,
		"day_ganzhi": cal["day_ganzhi"], "day_wx": cal["day_wx"],
		"jianchu": cal["jianchu"], "jianchu_grade": cal["jianchu_grade"],
		"zt_total": len(ztRows), "total": len(cands),
		"dropped_total": len(dropped), "dropped": limit(dropped, kTop),
		"candidates": limit(cands, kTop), "top": top, "all": cands, "groups": groups,
	}, nil
}

// PredictDefault 在 date 为空时取最新有池数据的交易日。
func (s *Service) PredictDefault(ctx context.Context, date string) (map[string]any, error) {
	if date == "" {
		if s.store == nil {
			return nil, apperr.New(502, 502, "数据库未配置")
		}
		dates, err := s.store.PoolDates(ctx)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		if len(dates) == 0 {
			return nil, apperr.NotFound("无数据")
		}
		date = dates[len(dates)-1]
	}
	return s.Predict(ctx, date)
}

// SettleDefault 预测某日候选并结算该日实际表现。
func (s *Service) SettleDefault(ctx context.Context, date string) (map[string]any, error) {
	p, err := s.PredictDefault(ctx, date)
	if err != nil {
		return nil, err
	}
	if date == "" {
		date = dbval.String(p, "date")
	}
	base := dbval.String(p, "base")
	all, _ := p["all"].([]map[string]any)
	if all == nil {
		all, _ = p["candidates"].([]map[string]any)
	}
	cands := make([]map[string]any, 0, len(all))
	for _, c := range all {
		clone := make(map[string]any, len(c)+2)
		for k, v := range c {
			clone[k] = v
		}
		clone["date"] = date
		clone["base"] = base
		cands = append(cands, clone)
	}
	return s.Settle(ctx, date, cands)
}

// Settle 结算候选在 date 当天的表现（分母 = 基日收盘）。
func (s *Service) Settle(ctx context.Context, date string, cands []map[string]any) (map[string]any, error) {
	if len(cands) == 0 {
		return map[string]any{"date": date, "rows": []map[string]any{}, "hits": 0, "total": 0, "hit_rate": 0.0}, nil
	}
	if s.store == nil {
		return nil, apperr.New(502, 502, "数据库未配置")
	}
	names, err := s.store.StockNames(ctx)
	if err != nil {
		names = map[string]string{}
	}

	baseSet := make(map[string]bool)
	codes := make([]string, 0, len(cands))
	for _, c1 := range cands {
		if b := dbval.String(c1, "base"); b != "" {
			baseSet[b] = true
		}
		codes = append(codes, dbval.String(c1, "code"))
	}
	bases := make([]string, 0, len(baseSet))
	for b := range baseSet {
		bases = append(bases, b)
	}
	sort.Strings(bases)

	baseK, err := s.store.DayKlines(ctx, bases)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	baseClose := make(map[string]float64)
	for d, m := range baseK {
		for code, v := range m {
			if v.Close != nil {
				baseClose[code+"|"+d] = *v.Close
			}
		}
	}
	adjustEvents, err := s.store.AdjustEventsMany(ctx, codes)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	kd, err := s.store.KlinesOnDate(ctx, date, codes)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	out := make([]map[string]any, 0, len(cands))
	hits := 0
	for _, c1 := range cands {
		code := dbval.String(c1, "code")
		if stockcode.IsExcludedCode(code) {
			continue
		}
		v, ok := kd[code]
		if !ok {
			continue
		}
		baseDate := dbval.String(c1, "base")
		yc, ok := baseClose[code+"|"+baseDate]
		if !ok || yc <= 0 {
			continue
		}
		// 基准日昨收换算到结算日价格基准（含区间内除权事件）。
		yc = klineadjust.QFQ(yc, baseDate, adjustEvents[code], date)
		o, h, l, cl := dbval.OrZero(v.Open), dbval.OrZero(v.High), dbval.OrZero(v.Low), dbval.OrZero(v.Close)
		name := dbval.String(c1, "name")
		if name == "" {
			if n, ok := names[code]; ok {
				name = n
			} else {
				name = code
			}
		}
		row := map[string]any{
			"code": code, "name": name, "wx": c1["wx"], "tier": c1["tier"], "src": c1["src"],
			"open_pct":  numutil.Round((o-yc)/yc*100, 2),
			"low_pct":   numutil.Round((l-yc)/yc*100, 2),
			"high_pct":  numutil.Round((h-yc)/yc*100, 2),
			"close_pct": numutil.Round((cl-yc)/yc*100, 2),
		}
		if cl > yc {
			hits++
		}
		out = append(out, row)
	}

	sort.SliceStable(out, func(i, j int) bool {
		return dbval.OrZero(dbval.AsFloat(out[i]["close_pct"])) > dbval.OrZero(dbval.AsFloat(out[j]["close_pct"]))
	})
	hitRate := 0.0
	if len(out) > 0 {
		hitRate = numutil.Round(float64(hits)/float64(len(out)), 3)
	}
	return map[string]any{
		"date": date, "rows": out, "hits": hits, "total": len(out), "hit_rate": hitRate,
	}, nil
}

// techMetrics 批量计算 60 日高点位置与 MA20 斜率。
func (s *Service) techMetrics(ctx context.Context, codes []string, end string) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any)
	if len(codes) == 0 {
		return out, nil
	}
	dates, err := s.store.KlineDatesBefore(ctx, end, 120, false)
	if err != nil {
		return nil, err
	}
	if len(dates) == 0 {
		return out, nil
	}
	st := dates[len(dates)-1]

	rows, err := s.store.KlinesBetween(ctx, codes, st, end)
	if err != nil {
		return nil, err
	}
	adjustEvents, err := s.store.AdjustEventsMany(ctx, codes)
	if err != nil {
		return nil, err
	}
	byCode := make(map[string][]store.KlineLite)
	for _, k := range rows {
		byCode[k.Code] = append(byCode[k.Code], k)
	}

	for code, list := range byCode {
		if len(list) < 21 {
			continue
		}
		closes := make([]float64, 0, len(list))
		highs := make([]float64, 0, len(list))
		for _, x := range list {
			// 技术指标统一换算到查询基准日 end 的前复权价格轴。
			closes = append(closes, klineadjust.QFQ(dbval.OrZero(x.Close), x.Date, adjustEvents[code], end))
			highs = append(highs, klineadjust.QFQ(dbval.OrZero(x.High), x.Date, adjustEvents[code], end))
		}
		cur := closes[len(closes)-1]

		hiSlice := highs
		if len(list) >= 20 {
			start := len(highs) - 60
			if start < 0 {
				start = 0
			}
			hiSlice = highs[start:]
		}
		hi60 := 0.0
		for _, v := range hiSlice {
			if v > hi60 {
				hi60 = v
			}
		}

		ma20 := sumSlice(closes[len(closes)-20:]) / 20
		var ma20Prev float64
		if len(closes) >= 23 {
			ma20Prev = sumSlice(closes[len(closes)-23:len(closes)-3]) / 20
		} else {
			start, endIdx := 3, 23
			if endIdx > len(closes) {
				endIdx = len(closes)
			}
			if start > endIdx {
				start = endIdx
			}
			ma20Prev = sumSlice(closes[start:endIdx]) / 20
		}

		pos60 := 0.0
		if hi60 > 0 {
			pos60 = cur / hi60 * 100
		}
		slope := 0.0
		if ma20Prev > 0 {
			slope = (ma20 - ma20Prev) / ma20Prev * 100
		}
		out[code] = map[string]any{
			"pos60":      numutil.Round(pos60, 1),
			"ma20_slope": numutil.Round(slope, 2),
			"h60":        numutil.Round(hi60, 2),
		}
	}
	return out, nil
}

func avgOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	return sumSlice(v) / float64(len(v))
}

func sumSlice(v []float64) float64 {
	total := 0.0
	for _, x := range v {
		total += x
	}
	return total
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
