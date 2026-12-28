// Package auction 迁移集合竞价的只读接口。
//
// 已迁移：日期列表、快照（非 AQS 字段）、历史走势。
// 未迁移：AQS v2 评分与价格特征（依赖 auction_logic），以及手动采集。
package auction

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/review"
	"github.com/fireinrain/oneday-go/backend/internal/modules/review/storeadapter"
	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	sbase "github.com/fireinrain/oneday-go/backend/internal/strategy"
)

// Service 是竞价业务逻辑。
type Service struct {
	store Store
	now   func() time.Time
	spot  SpotSource
	cache *cache.Cache

	ffsMu    sync.Mutex
	ffsDate  string
	ffsCache map[string]float64
	freeFFS  func(ctx context.Context) (map[string]float64, error)

	validationMu sync.Mutex // 串行化历史验证重算，避免点击与定时任务重复占用 CPU
}

// NewService 创建服务。
func NewService(st Store) *Service { return &Service{store: st, now: time.Now} }

// Dates 返回有快照的日期。
func (s *Service) Dates(ctx context.Context) (map[string]any, error) {
	ds, err := s.store.CallAuctionDates(ctx)
	if err != nil {
		return nil, err
	}
	var latest any
	if len(ds) > 0 {
		latest = ds[len(ds)-1]
	}
	return map[string]any{"dates": ds, "latest": latest}, nil
}

// History 返回按日汇总的最近 N 天（缺汇总的日期先用明细回补）。
func (s *Service) History(ctx context.Context, limit int) (map[string]any, error) {
	cap := limit
	if cap < 1 {
		cap = 1
	}
	if cap > 500 {
		cap = 500
	}
	dates, err := s.store.CallAuctionDates(ctx)
	if err != nil {
		return nil, err
	}
	have, err := s.store.CallAuctionDailyStatDates(ctx)
	if err != nil {
		return nil, err
	}
	haveSet := make(map[string]bool, len(have))
	for _, d := range have {
		haveSet[d] = true
	}
	missing := make([]string, 0)
	for _, d := range dates {
		if !haveSet[d] {
			missing = append(missing, d)
		}
	}
	if len(missing) > 0 {
		if _, err := s.store.RebuildCallAuctionDailyStats(ctx, missing); err != nil {
			return nil, err
		}
	}
	rows, err := s.store.CallAuctionDailyStats(ctx, cap)
	if err != nil {
		return nil, err
	}
	var latest any
	if len(rows) > 0 {
		latest = rows[len(rows)-1]["date"]
	}
	return map[string]any{"items": rows, "latest": latest}, nil
}

// sortKeys 必须全部包含在 snapshotItemFields 白名单中（见 snapshot_fields_test.go）。
var sortKeys = map[string]bool{
	"code": true, "name": true, "price": true, "gap_pct": true, "vol": true,
	"amount": true, "amount_mv_pct": true, "turnover": true,
	"vol_chg_pct": true, "amount_chg_pct": true,
	"gap_chg_pp": true, "vol_vs5": true, "vol_vs5_n": true,
	"vol_vs5_shrunk": true, "aqs_score": true, "aqs_pct": true, "aqs_rank": true,
	"aqs_decile": true, "aqs_signal": true, "aqs_history": true, "aqs_risk": true,
	"aqs_max": true, "aqs_coverage": true, "gap_norm_pct": true,
	"excess_ret_5d": true, "ret_3d": true, "ret_5d": true, "ret_10d": true,
	"volatility_20d": true, "board_gap_pct": true, "industry_gap_pct": true,
}

// recentKlineDates 返回 d 之前最近 n 个日线日期（升序）。
func recentKlineDates(ctx context.Context, st Store, d string, n int) []string {
	desc, err := st.KlineDatesBefore(ctx, d, n, true)
	if err != nil || len(desc) == 0 {
		return nil
	}
	out := make([]string, len(desc))
	for i, x := range desc {
		out[len(desc)-1-i] = x
	}
	return out
}

func codesOf(rows []map[string]any) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if c := dbval.AsString(r["code"]); c != "" && !stockcode.IsExcludedCode(c) {
			out = append(out, c)
		}
	}
	return out
}

// 缓存 key 带 v2 版本：旧版本缓存的是未精简的完整条目，升级后直接旁路旧缓存，
// 不再反序列化大对象；旧 key 按原 TTL 自然过期。
const auctionCacheVersion = "v2"

// auctionDayTTL 是当日竞价精简快照的缓存时长：23h30m，次日开盘前自然过期。
const auctionDayTTL = 23*time.Hour + 30*time.Minute

func auctionDayKey(d string) string { return "auction:day:" + auctionCacheVersion + ":" + d }

// auctionSnapshotPrefix 是某日全部排序响应缓存的公共前缀。
// 注意不要带结尾冒号：InvalidatePrefix 会校验前缀后的第一个字符必须是 '/' 或 ':'。
func auctionSnapshotPrefix(d string) string {
	return "auction:snap:" + auctionCacheVersion + ":" + d
}

// Snapshot 返回某日竞价快照（附上一日环比与 5 日均量对比）。
// 当日精简结果（含 AQS 与列表展示字段）缓存在 Redis，只在采集后重建一次。
func (s *Service) Snapshot(ctx context.Context, date, sortKey string, limit int, order string) (map[string]any, error) {
	d := date
	if d == "" {
		allDates, err := s.store.CallAuctionDates(ctx)
		if err != nil {
			return nil, err
		}
		if len(allDates) > 0 {
			d = allDates[len(allDates)-1]
		} else {
			d = s.now().In(timeutil.CN).Format(timeutil.DateLayout)
		}
	}

	key := sortKey
	if !sortKeys[key] {
		key = "gap_pct"
	}
	desc := true
	if key == "code" || key == "name" {
		desc = false
	}
	if order == "asc" {
		desc = false
	}

	capN := limit
	if capN < 1 {
		capN = 300
	}
	if capN > 6000 {
		capN = 6000
	}

	// 先查「排序+截断后的完整响应」缓存（ttl=60s），命中时不再读取/反序列化
	// 当日全量快照，也不用为了解析日期先查一次数据库。
	respKey := auctionSnapshotKey(d, key, desc, capN)
	if s.cache != nil && s.cache.Available() {
		var cached map[string]any
		if s.cache.GetJSON(ctx, respKey, &cached) {
			// 命中后 items 是 JSON 反序列化的 []any，统一还原为 []map[string]any，
			// 保证对外返回类型与未命中路径一致。
			cached["items"] = itemMaps(cached["items"])
			return cached, nil
		}
	}

	full, err := s.daySnapshot(ctx, d)
	if err != nil {
		return nil, err
	}

	items := itemMaps(full["items"])
	sortItems(items, key, desc)

	short := make([]map[string]any, 0, capN)
	for i, it := range items {
		if i >= capN {
			break
		}
		short = append(short, it)
	}
	out := make(map[string]any, len(full))
	for k, v := range full {
		out[k] = v
	}
	out["items"] = short
	if s.cache != nil && s.cache.Available() {
		s.cache.SetJSON(ctx, respKey, out, auctionSnapshotTTL)
	}
	return out, nil
}

// auctionSnapshotTTL 是「排序后完整响应」的缓存时长，与 Python 版一致（60s）。
// 采集成功后 capture 会主动失效当日快照与排序响应缓存，避免窗口内轮询读到旧排序结果。
const auctionSnapshotTTL = 60 * time.Second

// auctionSnapshotKey 是「某日某排序键某方向某 limit」的完整响应缓存 key。
func auctionSnapshotKey(d, key string, desc bool, n int) string {
	dir := "asc"
	if desc {
		dir = "desc"
	}
	return fmt.Sprintf("auction:snap:%s:%s:%s:%s:%d", auctionCacheVersion, d, key, dir, n)
}

// daySnapshot 读取或构建某日的完整竞价结果并写入缓存（23h30m）。
func (s *Service) daySnapshot(ctx context.Context, d string) (map[string]any, error) {
	if s.cache != nil {
		var cached map[string]any
		if s.cache.GetJSON(ctx, auctionDayKey(d), &cached) {
			return cached, nil
		}
	}
	full, err := s.buildSnapshot(ctx, d)
	if err != nil {
		return nil, err
	}
	if s.cache != nil {
		s.cache.SetJSON(ctx, auctionDayKey(d), full, auctionDayTTL)
	}
	return full, nil
}

// itemMaps 兼容 JSON 反序列化后的 []any 与内存中的 []map[string]any。
func itemMaps(v any) []map[string]any {
	switch rows := v.(type) {
	case []map[string]any:
		return rows
	case []any:
		out := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			if m, ok := r.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

// buildSnapshot 构建某日完整快照（不排序、不截断）。
func (s *Service) buildSnapshot(ctx context.Context, d string) (map[string]any, error) {
	cur, err := s.store.CallAuctionRows(ctx, d)
	if err != nil {
		return nil, err
	}

	quality := s.quality(ctx, d)
	stamps := make([]string, 0)
	for _, r := range cur {
		if ts := dbval.AsString(r["captured_at"]); ts != "" {
			stamps = append(stamps, ts)
		}
	}
	sort.Strings(stamps)

	out := map[string]any{
		"date": d, "quality": quality,
		"ts_min": nil, "ts_max": nil,
	}
	if len(stamps) > 0 {
		out["ts_min"], out["ts_max"] = stamps[0], stamps[len(stamps)-1]
	}

	emptyStats := map[string]any{
		"count": 0, "avg_gap": nil, "gap_up": 0, "gap_down": 0,
		"total_amount": 0.0, "total_vol": 0.0,
	}
	if len(cur) == 0 {
		out["prev_date"] = nil
		out["avg5_dates"] = []string{}
		out["captured_at"] = nil
		out["items"] = []map[string]any{}
		out["total"] = 0
		out["source"] = "none"
		out["stats"] = emptyStats
		out["market_env"] = s.marketEnv(ctx, d)
		return out, nil
	}

	items, prevDate, histDays, err := s.assembleItems(ctx, d, cur, nil, nil)
	if err != nil {
		return nil, err
	}
	// 展示接口只返回白名单字段；day 缓存保存的也是这份精简条目。
	items = slimSnapshotItems(items)

	gaps := make([]float64, 0, len(cur))
	for _, r := range cur {
		if g := dbval.AsFloat(r["gap_pct"]); g != nil {
			gaps = append(gaps, *g)
		}
	}
	totalAmount, totalVol := 0.0, 0.0
	for _, r := range cur {
		totalAmount += dbval.OrZero(dbval.AsFloat(r["amount"]))
		totalVol += dbval.OrZero(dbval.AsFloat(r["vol"]))
	}
	stats := map[string]any{"count": len(cur), "avg_gap": nil, "gap_up": 0, "gap_down": 0,
		"total_amount": totalAmount, "total_vol": totalVol}
	if len(gaps) > 0 {
		sum := 0.0
		up, down := 0, 0
		for _, g := range gaps {
			sum += g
			if g > 0 {
				up++
			} else if g < 0 {
				down++
			}
		}
		stats["avg_gap"] = numutil.Round(sum/float64(len(gaps)), 2)
		stats["gap_up"] = up
		stats["gap_down"] = down
	}

	out["prev_date"] = nilIfEmpty(prevDate)
	reversed := make([]string, 0, len(histDays))
	for i := len(histDays) - 1; i >= 0; i-- {
		reversed = append(reversed, histDays[i])
	}
	out["avg5_dates"] = reversed
	out["captured_at"] = nil
	if len(stamps) > 0 {
		out["captured_at"] = stamps[len(stamps)-1]
	}
	out["items"] = items
	out["total"] = len(items)
	out["source"] = "snapshot"
	out["stats"] = stats
	out["market_env"] = s.marketEnv(ctx, d)
	return out, nil
}

// assembleItems 构建某日竞价条目（含上一日环比、5 日均量、AQS v2 等），
// 是快照与历史验证共用的唯一口径（对应 Python 的 _assemble_items + aqs_v2_batch）。
// industryMap / klines 为 nil 时自行从数据库读取；历史验证可传入全局预取结果。
func (s *Service) assembleItems(ctx context.Context, d string, cur []map[string]any,
	industryMap map[string]string, klines map[string][]map[string]any) (
	[]map[string]any, string, []string, error) {
	return s.assembleItemsWithHistory(ctx, d, cur, industryMap, klines, nil, nil)
}

// assembleItemsWithHistory 是 assembleItems 的可复用版本：历史验证会把所有日期快照
// 一次性取回，这里直接按日期取前一天与前 5 日均量数据，避免逐日重复全表查询。
// allDates/rowsByDate 为 nil 时保持原行为（自行查询 store）。
func (s *Service) assembleItemsWithHistory(ctx context.Context, d string, cur []map[string]any,
	industryMap map[string]string, klines map[string][]map[string]any,
	allDates []string, rowsByDate map[string][]map[string]any) (
	[]map[string]any, string, []string, error) {
	cleanCur := make([]map[string]any, 0, len(cur))
	for _, r := range cur {
		if stockcode.IsExcludedCode(dbval.AsString(r["code"])) {
			continue
		}
		cleanCur = append(cleanCur, r)
	}
	cur = cleanCur
	if rowsByDate == nil {
		var err error
		allDates, err = s.store.CallAuctionDates(ctx)
		if err != nil {
			return nil, "", nil, err
		}
	}
	histDays := historyDays(allDates, d, 5)
	var hist []map[string]any
	var err error
	if rowsByDate == nil {
		hist, err = s.store.CallAuctionRowsForDates(ctx, histDays)
		if err != nil {
			return nil, "", nil, err
		}
	} else {
		for _, hd := range histDays {
			hist = append(hist, rowsByDate[hd]...)
		}
	}
	prevDate := ""
	if len(histDays) > 0 {
		prevDate = histDays[0]
	}
	prevMap := make(map[string]map[string]any)
	sum5 := make(map[string]*volSum)
	for _, r := range hist {
		code := dbval.AsString(r["code"])
		if stockcode.IsExcludedCode(code) {
			continue
		}
		if dbval.AsString(r["date"]) == prevDate {
			prevMap[code] = r
		}
		a := sum5[code]
		if a == nil {
			a = &volSum{}
			sum5[code] = a
		}
		if v := dbval.AsFloat(r["vol"]); v != nil {
			a.vol += *v
			a.n++
		}
	}

	if industryMap == nil {
		var err error
		industryMap, err = s.store.IndustryMapFor(ctx, codesOf(cur))
		if err != nil {
			slog.Default().Warn("竞价概览: 行业映射读取失败，降级为无行业", "error", err)
		}
	}
	boardGaps := make(map[string][]float64)
	industryGaps := make(map[string][]float64)
	for _, r := range cur {
		gap := dbval.AsFloat(r["gap_pct"])
		if gap == nil {
			continue
		}
		code := dbval.AsString(r["code"])
		b := boardOf(code)
		boardGaps[b] = append(boardGaps[b], *gap)
		if ind := industryMap[code]; ind != "" {
			industryGaps[ind] = append(industryGaps[ind], *gap)
		}
	}
	// 历史特征只能用严格早于当日的日 K（与 AQS 文档一致）。
	if klines == nil {
		klines = map[string][]map[string]any{}
		recentDates := recentKlineDates(ctx, s.store, d, 30)
		if len(recentDates) > 0 {
			lite, err := s.store.KlinesBetween(ctx, codesOf(cur), recentDates[0], recentDates[len(recentDates)-1])
			if err == nil {
				for _, k := range lite {
					klines[k.Code] = append(klines[k.Code], map[string]any{
						"date": k.Date, "close": k.Close, "high": k.High,
					})
				}
			}
		}
	}

	boardGapMed := make(map[string]*float64, len(boardGaps))
	for b, vs := range boardGaps {
		boardGapMed[b] = medianOf(vs)
	}
	industryGapMed := make(map[string]*float64)
	for ind, vs := range industryGaps {
		if len(vs) >= 3 {
			industryGapMed[ind] = medianOf(vs)
		}
	}

	items := make([]map[string]any, 0, len(cur))
	for _, r := range cur {
		code := dbval.AsString(r["code"])
		p := prevMap[code]
		a := sum5[code]
		vol := dbval.AsFloat(r["vol"])

		var avg5 *float64
		if a != nil && a.n > 0 && a.vol > 0 {
			v := a.vol / float64(a.n)
			avg5 = &v
		}
		amt := dbval.AsFloat(r["amount"])
		fmv := dbval.AsFloat(r["float_mv"])
		ffmv := dbval.AsFloat(r["free_float_mv"])

		item := make(map[string]any, len(r)+18)
		for k, v := range r {
			item[k] = v
		}
		item["amount_mv_pct"] = ratioPct(amt, fmv, 4)
		item["amount_ffmv_pct"] = ratioPct(amt, ffmv, 4)
		item["prev_date"] = nilIfEmpty(prevDate)
		item["prev_gap_pct"] = rawField(p, "gap_pct")
		item["prev_vol"] = rawField(p, "vol")
		item["prev_amount"] = rawField(p, "amount")
		item["vol_chg_pct"] = ptrAny(chg(vol, fieldFloat(p, "vol")))
		item["amount_chg_pct"] = ptrAny(chg(amt, fieldFloat(p, "amount")))
		item["gap_chg_pp"] = gapChg(dbval.AsFloat(r["gap_pct"]), fieldFloat(p, "gap_pct"))
		var volVs5 *float64
		if vol != nil && avg5 != nil && *avg5 != 0 {
			v := numutil.Round(*vol / *avg5, 2)
			volVs5 = &v
		}
		item["vol_vs5"] = ptrAny(volVs5)
		item["vol_vs5_n"] = 0
		if a != nil {
			item["vol_vs5_n"] = a.n
		}
		item["board_gap_pct"] = ptrAny(boardGapMed[boardOf(code)])
		var ind any
		if v := industryMap[code]; v != "" {
			ind = v
		}
		item["industry"] = ind
		item["industry_gap_pct"] = ptrAny(industryGapMed[dbval.AsString(ind)])
		for k, v := range PriceFeatures(code, klines[code], d) {
			item[k] = v
		}
		items = append(items, item)
	}

	// 相对同板/同行业强度，需要所有票的 ret_5d 都算完。
	boardRets := make(map[string][]float64)
	indRets := make(map[string][]float64)
	for _, it := range items {
		r5 := itemFloat(it, "ret_5d")
		if r5 == nil {
			continue
		}
		b := boardOf(toString(it["code"]))
		boardRets[b] = append(boardRets[b], *r5)
		if ind := toString(it["industry"]); ind != "" {
			indRets[ind] = append(indRets[ind], *r5)
		}
	}
	boardRetMed := make(map[string]*float64, len(boardRets))
	for b, vs := range boardRets {
		boardRetMed[b] = medianOf(vs)
	}
	indRetMed := make(map[string]*float64)
	for ind, vs := range indRets {
		if len(vs) >= 3 {
			indRetMed[ind] = medianOf(vs)
		}
	}
	for _, it := range items {
		r5 := itemFloat(it, "ret_5d")
		if r5 == nil {
			it["excess_ret_5d"] = nil
			continue
		}
		var med *float64
		if ind := toString(it["industry"]); ind != "" && indRetMed[ind] != nil {
			med = indRetMed[ind]
		} else {
			med = boardRetMed[boardOf(toString(it["code"]))]
		}
		if med != nil {
			it["excess_ret_5d"] = numutil.Round(*r5-*med, 4)
		} else {
			it["excess_ret_5d"] = nil
		}
	}
	AQSV2Batch(items, neutralFill)

	return items, prevDate, histDays, nil
}

type volSum struct {
	n   int
	vol float64
}

func historyDays(allDates []string, d string, n int) []string {
	set := make(map[string]bool)
	for _, x := range allDates {
		if len(x) == 8 && isDigits(x) && x < d {
			set[x] = true
		}
	}
	out := make([]string, 0, len(set))
	for x := range set {
		out = append(out, x)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func (s *Service) quality(ctx context.Context, d string) any {
	raw, ok, err := s.store.GetMeta(ctx, "auction:quality:"+d)
	if err != nil || !ok || raw == "" {
		return nil
	}
	var v map[string]any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return nil
	}
	return v
}

// marketEnv 返回前一交易日复盘环境；缺失返回 nil。
func (s *Service) marketEnv(ctx context.Context, d string) any {
	prev, err := s.store.PrevTradingDay(ctx, d)
	if err != nil || prev == "" {
		return nil
	}
	ov, err := review.NewService(storeadapter.NewFromSource(s.store), nil).DailyOverview(ctx, prev)
	if err != nil {
		return nil
	}
	return map[string]any{
		"date": prev, "cycle": sbase.ClassifyCycle(ov.ZTCount, ov.DTCount, ov.SealRate, ov.MaxHeight, ov.AmountChg),
		"zt_count": ov.ZTCount, "zb_count": ov.ZBCount, "dt_count": ov.DTCount,
		"seal_rate": ov.SealRate, "break_rate": ov.BreakRate, "max_height": ov.MaxHeight,
		"promotion_rate": ov.PromotionRate, "amount": ov.Amount, "amount_chg": ov.AmountChg,
	}
}

func sortItems(items []map[string]any, key string, desc bool) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i][key], items[j][key]
		if key == "code" || key == "name" {
			as, bs := dbval.AsString(a), dbval.AsString(b)
			if as == bs {
				return false
			}
			if desc {
				return as > bs
			}
			return as < bs
		}
		af, bf := dbval.AsFloat(a), dbval.AsFloat(b)
		if af == nil && bf == nil {
			return false
		}
		if af == nil {
			return false
		}
		if bf == nil {
			return true
		}
		if *af == *bf {
			return false
		}
		if desc {
			return *af > *bf
		}
		return *af < *bf
	})
}

func boardOf(code string) string {
	switch {
	case hasPrefix(code, "688", "689"):
		return "star"
	case hasPrefix(code, "300", "301"):
		return "gem"
	default:
		return "main"
	}
}

func medianOf(vs []float64) *float64 {
	if len(vs) == 0 {
		return nil
	}
	xs := append([]float64(nil), vs...)
	sort.Float64s(xs)
	var m float64
	if len(xs)%2 == 1 {
		m = xs[len(xs)/2]
	} else {
		m = (xs[len(xs)/2-1] + xs[len(xs)/2]) / 2
	}
	return &m
}

func chg(cur, prev *float64) *float64 {
	if cur == nil || prev == nil || *prev == 0 {
		return nil
	}
	v := numutil.Round((*cur/(*prev)-1)*100, 2)
	return &v
}

func gapChg(cur, prev *float64) any {
	if cur == nil || prev == nil {
		return nil
	}
	return numutil.Round(*cur-*prev, 2)
}

func ratioPct(a, b *float64, digits int) any {
	if a == nil || b == nil || *b <= 0 {
		return nil
	}
	return numutil.Round(*a/(*b)*100, digits)
}

func fieldFloat(m map[string]any, key string) *float64 {
	if m == nil {
		return nil
	}
	return dbval.AsFloat(m[key])
}

func rawField(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

func ptrAny(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func hasPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if len(s) >= len(p) && s[:len(p)] == p {
			return true
		}
	}
	return false
}
