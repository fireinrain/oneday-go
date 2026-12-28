package xuanxue

import (
	"context"
	"sort"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// WxSet 是五行展示顺序。
var WxSet = []string{"金", "木", "水", "火", "土"}

// DailySignal 把涨停池行业、行业五行、日建除/月令旺相合成为当日五行盘局。
func (s *Service) DailySignal(ctx context.Context, date string, limitUpRows []map[string]any) (map[string]any, error) {
	cal, err := Daily(date)
	if err != nil {
		return nil, apperr.BadRequest(err.Error())
	}

	wxCount := make(map[string]int)
	for _, r := range limitUpRows {
		if wx := IndustryWX(dbval.String(r, "industry")); wx != "" {
			wxCount[wx]++
		}
	}
	total := 0
	for _, n := range wxCount {
		total += n
	}

	ratio := make(map[string]any, len(WxSet))
	for _, wx := range WxSet {
		if total > 0 {
			ratio[wx] = numutil.Round(float64(wxCount[wx])/float64(total), 3)
		} else {
			ratio[wx] = nil
		}
	}

	attack := cal["attack_wx"].([]string)
	avoid := cal["avoid_wx"].([]string)
	attackPool := 0
	for _, w := range attack {
		if wxCount[w] > 0 {
			attackPool += wxCount[w]
		}
	}
	var attackPct any
	if total > 0 {
		attackPct = numutil.Round(float64(attackPool)/float64(total), 3)
	}

	cap := cal["jianchu_cap"].(float64)
	holidayDays := 0
	if s.store != nil {
		if v, err := s.store.HolidayLengthWithin(ctx, 2, date); err == nil {
			holidayDays = v
		}
	}
	holidaySoon := holidayDays > 0
	if holidaySoon {
		lim := 0.5
		switch {
		case holidayDays >= 7:
			lim = 1.0 / 3
		case holidayDays >= 4:
			lim = 0.4
		}
		if cap > lim {
			cap = lim
		}
	}

	strong := make([]string, 0, len(WxSet))
	for _, wx := range WxSet {
		if ratioValue(ratio[wx]) > 0.2 {
			strong = append(strong, wx)
		}
	}
	sort.SliceStable(strong, func(i, j int) bool {
		return ratioValue(ratio[strong[i]]) > ratioValue(ratio[strong[j]])
	})

	return map[string]any{
		"date":          date,
		"day_ganzhi":    cal["day_ganzhi"],
		"day_wx":        cal["day_wx"],
		"month_ling_wx": cal["month_ling_wx"],
		"wx_count":      wxCount,
		"wx_ratio":      ratio,
		"zt_total":      total,
		"attack_wx":     attack,
		"avoid_wx":      avoid,
		"attack_pct":    attackPct,
		"strong_wx":     strong,
		"jianchu":       cal["jianchu"],
		"jianchu_grade": cal["jianchu_grade"],
		"jianchu_cap":   cap,
		"holiday_soon":  holidaySoon,
		"holiday_days":  holidayDays,
		"day_nayin":     cal["day_nayin"],
		"day_nayin_wx":  cal["day_nayin_wx"],
	}, nil
}

// DailyByDate 读取涨停池并生成当日盘局。
func (s *Service) DailyByDate(ctx context.Context, date string) (map[string]any, error) {
	if !isYMD(date) {
		return nil, apperr.Validation("date: 必须是 8 位日期 YYYYMMDD")
	}
	if s.store == nil {
		return nil, apperr.New(502, 502, "数据库未配置")
	}
	pool, err := s.store.GetPool(ctx, store.PoolLimitUp, date, date)
	if err != nil {
		return nil, apperr.New(502, 502, "涨停池读取失败: "+err.Error())
	}
	if len(pool) == 0 {
		return nil, apperr.NotFound(date + " 无涨停池数据")
	}
	return s.DailySignal(ctx, date, pool)
}

// Industries 返回行业五行总表，可按五行过滤。
func (s *Service) Industries(wx string) (map[string]any, error) {
	if wx != "" {
		valid := false
		for _, w := range WxSet {
			if w == wx {
				valid = true
				break
			}
		}
		if !valid {
			return nil, apperr.Validation("wx: 必须是 金|木|水|火|土")
		}
	}
	table := make(map[string]string, len(IndustryWXMap))
	for ind, w := range IndustryWXMap {
		if wx == "" || w == wx {
			table[ind] = w
		}
	}
	return map[string]any{"total": len(table), "indices": table}, nil
}

func ratioValue(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

// StockByDate 返回当日涨停池按五行分组的个股，附量比与 5 日涨幅。
func (s *Service) StockByDate(ctx context.Context, date, wx string) (map[string]any, error) {
	if s.store == nil {
		return nil, apperr.New(502, 502, "数据库未配置")
	}
	pool, err := s.store.GetPool(ctx, store.PoolLimitUp, date, date)
	if err != nil {
		return nil, apperr.New(502, 502, "涨停池读取失败: "+err.Error())
	}
	if len(pool) == 0 {
		return nil, apperr.NotFound(date + " 无涨停池数据")
	}

	codes := make([]string, 0, len(pool))
	seen := make(map[string]bool, len(pool))
	for _, r := range pool {
		c := dbval.String(r, "code")
		if c != "" && !seen[c] {
			seen[c] = true
			codes = append(codes, c)
		}
	}
	metrics, err := s.kline5d(ctx, codes, date)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	groups := map[string][]map[string]any{"金": {}, "木": {}, "水": {}, "火": {}, "土": {}}
	for _, r := range pool {
		w := IndustryWX(dbval.String(r, "industry"))
		if w == "" {
			continue
		}
		m := metrics[dbval.String(r, "code")]
		var volRatio, chg5 any
		if m != nil {
			volRatio, chg5 = m["vol_ratio"], m["chg5"]
		}
		groups[w] = append(groups[w], map[string]any{
			"code":        r["code"],
			"name":        r["name"],
			"pct":         r["pct"],
			"consecutive": r["consecutive"],
			"industry":    r["industry"],
			"vol_ratio":   volRatio,
			"chg5":        chg5,
		})
	}
	for w := range groups {
		list := groups[w]
		sort.SliceStable(list, func(i, j int) bool {
			return dbval.Int(list[i], "consecutive") > dbval.Int(list[j], "consecutive")
		})
	}

	payload := map[string]any{"date": date, "groups": groups}
	if wx != "" && strings.Contains("金木水火土", wx) {
		payload["total"] = len(groups[wx])
		payload["wx"] = groups[wx]
	} else {
		total := 0
		for _, v := range groups {
			total += len(v)
		}
		payload["total"] = total
	}
	return payload, nil
}

// kline5d 计算量比与 5 日涨幅（全本地日 K）。
//
// 量比 = date 当日成交量 / date 之前 5 个交易日均量（不含 date）；
// 5 日涨幅 = date 收盘 / 5 个交易日前收盘 - 1。
func (s *Service) kline5d(ctx context.Context, codes []string, date string) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any)
	if len(codes) == 0 {
		return out, nil
	}
	prev, err := s.store.DistinctKlineDatesBefore(ctx, date, 5)
	if err != nil {
		return nil, err
	}
	if len(prev) < 5 {
		return out, nil
	}
	dates := make([]string, 0, len(prev)+1)
	dates = append(dates, prev...)
	dates = append(dates, date)

	rows, err := s.store.KlinePoints(ctx, codes, dates)
	if err != nil {
		return nil, err
	}
	adjustEvents, err := s.store.AdjustEventsMany(ctx, codes)
	if err != nil {
		return nil, err
	}
	type cv struct {
		close *float64
		vol   *float64
	}
	byCode := make(map[string]map[string]cv)
	for _, p := range rows {
		if byCode[p.Code] == nil {
			byCode[p.Code] = make(map[string]cv)
		}
		byCode[p.Code][p.Date] = cv{close: p.Close, vol: p.Volume}
	}
	baseDay := prev[len(prev)-1]

	for code, m := range byCode {
		cur, ok := m[date]
		if !ok || cur.close == nil || *cur.close == 0 {
			continue
		}
		vols := make([]float64, 0, 5)
		for _, d := range prev {
			if v, ok := m[d]; ok && v.vol != nil && *v.vol != 0 {
				vols = append(vols, *v.vol)
			}
		}
		mean := 0.0
		if len(vols) > 0 {
			sum := 0.0
			for _, v := range vols {
				sum += v
			}
			mean = sum / float64(len(vols))
		}

		var volRatio any
		if mean > 0 && cur.vol != nil && *cur.vol != 0 {
			volRatio = numutil.Round(*cur.vol/mean, 2)
		}
		var chg5 any
		if base, ok := m[baseDay]; ok && base.close != nil && *base.close > 0 {
			// 5 日前收盘换算到当日价格基准；若区间内有除权，避免假跌/假涨。
			baseClose := klineadjust.QFQ(*base.close, baseDay, adjustEvents[code], date)
			chg5 = numutil.Round((*cur.close/baseClose-1)*100, 2)
		}
		out[code] = map[string]any{"vol_ratio": volRatio, "chg5": chg5}
	}
	return out, nil
}

// Backtest 逐交易日回测宜攻/宜避五行的涨停强度。
// days 必须夹在 1~250（原实现为参数层约束）。
func (s *Service) Backtest(ctx context.Context, days int, end string) (map[string]any, error) {
	if days < 1 || days > 250 {
		return nil, apperr.Validation("days: 必须在 1-250 之间")
	}
	if s.store == nil {
		return nil, apperr.New(502, 502, "数据库未配置")
	}
	dates, err := s.store.PoolDates(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(dates) == 0 {
		return nil, apperr.NotFound("无交易日数据")
	}
	if end == "" {
		end = dates[len(dates)-1]
	}
	window := make([]string, 0, len(dates))
	for _, d := range dates {
		if d <= end {
			window = append(window, d)
		}
	}
	if len(window) > days {
		window = window[len(window)-days:]
	}
	if len(window) == 0 {
		return nil, apperr.NotFound("无交易日数据")
	}
	start := window[0]

	pool, err := s.store.GetPool(ctx, store.PoolLimitUp, start, end)
	if err != nil {
		return nil, apperr.New(502, 502, "涨停池读取失败: "+err.Error())
	}
	byDate := make(map[string][]map[string]any)
	for _, r := range pool {
		d := dbval.String(r, "date")
		byDate[d] = append(byDate[d], r)
	}

	rows := make([]map[string]any, 0, len(window))
	for _, d := range window {
		dayPool := byDate[d]
		sig, err := s.DailySignal(ctx, d, dayPool)
		if err != nil {
			return nil, err
		}
		rows = append(rows, map[string]any{
			"date":       d,
			"ganzhi":     sig["day_ganzhi"],
			"wx":         sig["day_wx"],
			"jianchu":    sig["jianchu"],
			"jc_grade":   sig["jianchu_grade"],
			"zt_total":   len(dayPool),
			"attack":     sig["attack_wx"],
			"avoid":      sig["avoid_wx"],
			"attack_pct": sig["attack_pct"],
			"wx_count":   wxCounterOf(dayPool),
		})
	}
	return map[string]any{"start": start, "end": end, "rows": rows}, nil
}

// wxCounterOf 把涨停池行业聚合到五行，固定返回金木水火土五个键。
func wxCounterOf(pool []map[string]any) map[string]int {
	out := make(map[string]int, 5)
	for _, wx := range WxSet {
		out[wx] = 0
	}
	for _, r := range pool {
		if wx := IndustryWX(dbval.String(r, "industry")); wx != "" {
			out[wx]++
		}
	}
	return out
}
