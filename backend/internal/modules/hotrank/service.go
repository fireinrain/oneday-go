// Package hotrank 迁移全网热榜的数据库类只读端点。
//
// 端点：/snapshots、/history、/trend、/evolution、/live、/intraday、/capture。
package hotrank

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// 三平台来源。
const (
	SourceTHS  = "ths"
	SourceDFCF = "dfcf"
	SourceTGB  = "tgb"
)

// Sources 是固定平台顺序。
var Sources = []string{SourceTHS, SourceDFCF, SourceTGB}

// SourceLabels 是平台中文名。
var SourceLabels = map[string]string{
	SourceTHS:  "同花顺",
	SourceDFCF: "东方财富",
	SourceTGB:  "淘股吧",
}

const nameCacheTTL = 5 * time.Minute

// liveCacheTTL 是实时榜单的进程内缓存时长（对齐原实现的 60s 语义）。
//
// 命中时直接返回，避免每次请求都去抓三个外部平台。
const liveCacheTTL = 60 * time.Second

// Live 结果缓存键前缀（用于抓取后失效）。
const liveCachePrefix = "api:hotrank"

// Service 是热榜业务逻辑。
type Service struct {
	store    Store
	fetcher  *Fetcher
	intraday *marketdata.IntradayCoordinator
	cache    *cache.Cache
	now      func() time.Time

	nameMu  sync.Mutex
	nameAt  time.Time
	nameMap map[string]string

	liveMu     sync.Mutex
	liveAt     time.Time
	liveLimit  int
	liveResult map[string]any

	captureMu sync.Mutex
}

// NewService 创建服务；fetcher 可为 nil（只使用数据库类端点时）。
func NewService(st Store, f *Fetcher) *Service {
	return &Service{store: st, fetcher: f, now: time.Now}
}

// WithCache 注入缓存（抓取成功后失效实时榜单缓存）。
func (s *Service) WithCache(c *cache.Cache) *Service {
	s.cache = c
	return s
}

// WithIntraday 注入分时数据源（按顺序降级）。
// 名称按顺序为 source-1、source-2…；需要来源名称时使用 WithIntradayCoordinator。
func (s *Service) WithIntraday(providers ...IntradayProvider) *Service {
	sources := make([]marketdata.NamedIntradaySource, 0, len(providers))
	for i, p := range providers {
		sources = append(sources, marketdata.NamedIntradaySource{
			Name:  fmt.Sprintf("source-%d", i+1),
			Fetch: p,
		})
	}
	s.intraday = marketdata.NewIntradayCoordinator(nil, sources...)
	return s
}

// WithIntradayCoordinator 注入分时组合器（bootstrap 装配带名称的来源）。
func (s *Service) WithIntradayCoordinator(c *marketdata.IntradayCoordinator) *Service {
	s.intraday = c
	return s
}

// IntradayProvider 提供个股分时。
type IntradayProvider func(ctx context.Context, code string) (marketdata.IntradayTrend, error)

// Intraday 返回个股分时：由分时组合器按优先级尝试，空结果继续降级。
func (s *Service) Intraday(ctx context.Context, code string) (map[string]any, error) {
	if code == "" {
		return nil, apperr.BadRequest("需要 code 参数")
	}
	if stockcode.IsExcludedCode(code) {
		return nil, apperr.BadRequest("已按规则排除北交所/北证/新三板股票")
	}
	if s.intraday == nil {
		return nil, apperr.New(502, 502, "分时拉取失败: 未配置分时数据源")
	}
	res, err := s.intraday.Intraday(ctx, code)
	if err != nil {
		if errors.Is(err, marketdata.ErrNoData) {
			return nil, apperr.New(502, 502, "分时数据为空: "+code+" (非交易日或接口无返回)")
		}
		return nil, apperr.New(502, 502, "分时拉取失败: "+err.Error())
	}
	tr := res.Trend
	points := make([]map[string]any, 0, len(tr.Points))
	for _, pt := range tr.Points {
		points = append(points, map[string]any{
			"time": pt.Time, "open": pt.Open, "price": pt.Price,
			"high": pt.High, "low": pt.Low, "volume": pt.Volume,
			"amount": pt.Amount, "avg": pt.Avg,
		})
	}
	return map[string]any{"date": tr.Date, "pre_price": tr.PrePrice, "points": points}, nil
}

// SnapshotTS 返回 25 分钟粒度的快照戳（与原实现一致）。
func SnapshotTS(now time.Time) string {
	t := now.In(timeutil.CN)
	t = t.Add(-time.Duration(t.Minute()%25) * time.Minute)
	return t.Format("200601021504")
}

// Capture 抓取三平台最新热榜并落库为当前 25 分钟档，返回各平台条数。
func (s *Service) Capture(ctx context.Context, limit int) (map[string]any, error) {
	if s.fetcher == nil {
		return nil, apperr.New(502, 502, "热榜抓取未配置")
	}
	ts := SnapshotTS(s.now())
	s.captureMu.Lock()
	defer s.captureMu.Unlock()
	fetched := s.fetcher.All(ctx, limit)

	rows := make([]store.HotRankRow, 0, len(Sources)*limit)
	counts := make(map[string]int, len(Sources))
	for _, src := range Sources {
		items := fetched[src]
		counts[src] = len(items)
		for _, r := range items {
			if stockcode.IsExcludedCode(r.Code) {
				continue
			}
			rank := r.Rank
			rows = append(rows, store.HotRankRow{
				SnapTS: ts, Source: src, Code: r.Code,
				Rank: &rank, Name: r.Name, Rate: r.Rate,
				Price: r.Price, Pct: r.Pct, RankChg: r.RankChg, HotRankChg: r.HotRankChg,
			})
		}
	}
	if _, err := s.store.SaveHotRankSnapshot(ctx, rows); err != nil {
		return nil, apperr.Internal(err)
	}
	s.invalidateLive(ctx)
	return map[string]any{
		"ts":   ts,
		"time": s.now().In(timeutil.CN).Format("2006-01-02 15:04"),
		"ths":  counts[SourceTHS],
		"dfcf": counts[SourceDFCF],
		"tgb":  counts[SourceTGB],
	}, nil
}

// Live 返回三平台当前实时热榜。
//
// 若当前 25 分钟档已有入库快照，优先读库（from_db=true）；
// 否则实时抓取三平台并补全行情，并把结果补落库（下一档之前都走读库）。
// 附较上一档的名次变化。
//
// 为消除重复抓取，结果依次经过：进程内短缓存 -> Redis 缓存（单飞）。
func (s *Service) Live(ctx context.Context, limit int) (map[string]any, error) {
	ts := SnapshotTS(s.now())

	if v, ok := s.liveFromLocal(ts, limit); ok {
		return v, nil
	}

	v, err := s.liveCached(ctx, ts, limit)
	if err != nil {
		return nil, err
	}
	s.liveStoreLocal(ts, limit, v)
	return v, nil
}

// liveCached 依次尝试：读库快照（from_db） -> Redis 单飞（仅覆盖「无快照需抓取」的路径）。
//
// 先读库再读缓存，是为了让刚补落库的档立即按 from_db 生效，
// 不被缓存里残留的抓取快照旧值遮蔽；缓存 key 只承载抓取结果兜底。
func (s *Service) liveCached(ctx context.Context, ts string, limit int) (map[string]any, error) {
	cached, prevTS, err := s.liveDBState(ctx, ts)
	if err != nil {
		return nil, err
	}
	if len(cached) > 0 {
		return s.buildLive(ctx, cached, prevTS, ts, limit, nil, true)
	}

	loader := func(loadCtx context.Context) (any, error) {
		// 复用单飞内的最新数据库状态，避免等待期间别的请求已补落库却仍去抓取。
		rows, prev, err := s.liveDBState(loadCtx, ts)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			return s.buildLive(loadCtx, rows, prev, ts, limit, nil, true)
		}
		return s.liveFetch(loadCtx, ts, limit)
	}

	if s.cache != nil && s.cache.Available() {
		anyV, err := s.cache.GetOrSet(ctx, cache.Key(liveCachePrefix, "live", limit), liveCacheTTL, loader)
		if err == nil {
			if m, ok := anyV.(map[string]any); ok {
				return m, nil
			}
		}
		if ctx.Err() != nil {
			return nil, apperr.Internal(ctx.Err())
		}
	}

	anyV, err := loader(ctx)
	if err != nil {
		return nil, err
	}
	m, ok := anyV.(map[string]any)
	if !ok {
		return nil, apperr.Internal(errors.New("热榜结果类型异常"))
	}
	return m, nil
}

// liveFetch 实时抓取三平台并补落库（抓取失败时不影响响应）。
func (s *Service) liveFetch(ctx context.Context, ts string, limit int) (map[string]any, error) {
	if s.fetcher == nil {
		return nil, apperr.New(502, 502, "热榜抓取未配置")
	}
	prevTS, err := s.store.HotRankPrevTS(ctx, ts)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	fetched := s.fetcher.All(ctx, limit)
	s.saveFetched(ctx, ts, fetched)
	return s.buildLive(ctx, nil, prevTS, ts, limit, fetched, false)
}

// liveDBState 读取当前档已落库的快照与其上一档。
func (s *Service) liveDBState(ctx context.Context, ts string) ([]map[string]any, string, error) {
	cached, err := s.store.HotRankSnapshot(ctx, ts)
	if err != nil {
		return nil, "", apperr.Internal(err)
	}
	prevTS, err := s.store.HotRankPrevTS(ctx, ts)
	if err != nil {
		return nil, "", apperr.Internal(err)
	}
	return cached, prevTS, nil
}

// buildLive 组装实时榜单响应：from_db 时用库内快照，否则用抓取结果。
func (s *Service) buildLive(ctx context.Context, cached []map[string]any, prevTS, ts string, limit int,
	fetched map[string][]RankRow, fromDB bool) (map[string]any, error) {
	sources := make([]map[string]any, 0, len(Sources))
	for _, src := range Sources {
		prevMap := map[string]int{}
		if prevTS != "" {
			prevRows, err := s.store.HotRankRange(ctx, prevTS, prevTS, src)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			prevMap = prevRankMap(prevRows)
		}

		var rows []map[string]any
		if fromDB {
			rr := filterSource(cached, src)
			sort.SliceStable(rr, func(i, j int) bool { return rankOr999(rr[i]) < rankOr999(rr[j]) })
			rows = rr
		} else {
			for _, r := range fetched[src] {
				rows = append(rows, r.Map())
			}
		}

		sources = append(sources, map[string]any{
			"source":  src,
			"label":   SourceLabels[src],
			"rows":    s.decorate(ctx, rows, prevMap),
			"from_db": fromDB,
		})
	}

	var prev any
	if prevTS != "" {
		prev = prevTS
	}
	return map[string]any{
		"ts":      ts,
		"prev_ts": prev,
		"time":    s.now().In(timeutil.CN).Format("2006-01-02 15:04"),
		"sources": sources,
	}, nil
}

// log 返回日志器（优先复用 fetcher 的，未配置时用默认）。
func (s *Service) log() *slog.Logger {
	if s.fetcher != nil && s.fetcher.log != nil {
		return s.fetcher.log
	}
	return slog.Default()
}

// saveFetched 把实时抓取结果补落库为当前档（失败只记日志，不影响响应）。
func (s *Service) saveFetched(ctx context.Context, ts string, fetched map[string][]RankRow) {
	rows := make([]store.HotRankRow, 0, len(Sources)*16)
	for _, src := range Sources {
		for _, r := range fetched[src] {
			rank := r.Rank
			rows = append(rows, store.HotRankRow{
				SnapTS: ts, Source: src, Code: r.Code,
				Rank: &rank, Name: r.Name, Rate: r.Rate,
				Price: r.Price, Pct: r.Pct, RankChg: r.RankChg, HotRankChg: r.HotRankChg,
			})
		}
	}
	if len(rows) == 0 {
		return
	}
	if _, err := s.store.SaveHotRankSnapshot(ctx, rows); err != nil {
		s.log().Warn("热榜补落库失败", "ts", ts, "error", err)
	}
}

// invalidateLive 失效实时榜单的进程内与 Redis 缓存。
func (s *Service) invalidateLive(ctx context.Context) {
	s.liveMu.Lock()
	s.liveAt, s.liveLimit, s.liveResult = time.Time{}, 0, nil
	s.liveMu.Unlock()
	if s.cache != nil && s.cache.Available() {
		if _, err := s.cache.InvalidatePrefix(ctx, liveCachePrefix); err != nil {
			s.log().Warn("热榜缓存失效失败", "error", err)
		}
	}
}

// liveFromLocal 读进程内短缓存（同一档 + 同 limit 且未过期）。
func (s *Service) liveFromLocal(ts string, limit int) (map[string]any, bool) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveAt.IsZero() || s.liveLimit != limit || s.liveResult == nil {
		return nil, false
	}
	if s.now().Sub(s.liveAt) > liveCacheTTL {
		return nil, false
	}
	if s.liveResult["ts"] != ts {
		return nil, false
	}
	return s.liveResult, true
}

// liveStoreLocal 写进程内短缓存。
func (s *Service) liveStoreLocal(ts string, limit int, v map[string]any) {
	if v == nil || v["ts"] != ts {
		return
	}
	s.liveMu.Lock()
	s.liveAt, s.liveLimit, s.liveResult = s.now(), limit, v
	s.liveMu.Unlock()
}

// Snapshots 返回全部快照小时（倒序）。
func (s *Service) Snapshots(ctx context.Context) (map[string]any, error) {
	times, err := s.store.HotRankSnapshotTimes(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"times": times}, nil
}

// History 返回某时点三平台完整榜单，附较上一档名次变化。
func (s *Service) History(ctx context.Context, ts string) (map[string]any, error) {
	times, err := s.store.HotRankSnapshotTimes(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(times) == 0 {
		return nil, apperr.NotFound("暂无热榜快照，请先抓取")
	}
	t := ts
	if t == "" {
		t = times[0]
	}
	found := false
	for _, x := range times {
		if x == t {
			found = true
			break
		}
	}
	if !found {
		return nil, apperr.NotFound(fmt.Sprintf("无 %s 时段的快照", t))
	}

	rows, err := s.store.HotRankSnapshot(ctx, t)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	prevTS, err := s.store.HotRankPrevTS(ctx, t)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	sources := make([]map[string]any, 0, len(Sources))
	for _, src := range Sources {
		prevMap := map[string]int{}
		if prevTS != "" {
			prevRows, err := s.store.HotRankRange(ctx, prevTS, prevTS, src)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			prevMap = prevRankMap(prevRows)
		}
		rr := filterSource(rows, src)
		sort.SliceStable(rr, func(i, j int) bool { return rankOr999(rr[i]) < rankOr999(rr[j]) })
		sources = append(sources, map[string]any{
			"source":  src,
			"label":   SourceLabels[src],
			"rows":    s.decorate(ctx, rr, prevMap),
			"from_db": true,
		})
	}

	timeStr := t
	if parsed, err := time.ParseInLocation("200601021504", t, timeutil.CN); err == nil {
		timeStr = parsed.Format("2006-01-02 15:04")
	}
	var prev any
	if prevTS != "" {
		prev = prevTS
	}
	return map[string]any{"ts": t, "prev_ts": prev, "time": timeStr, "sources": sources}, nil
}

// Trend 返回某票在指定平台近 days 天的名次/热度轨迹。
func (s *Service) Trend(ctx context.Context, code, source string, days int) (map[string]any, error) {
	if code == "" {
		return nil, apperr.BadRequest("需要 code 参数")
	}
	if stockcode.IsExcludedCode(code) {
		return nil, apperr.BadRequest("已按规则排除北交所/北证/新三板股票")
	}
	if source != "" && !validSource(source) {
		return nil, apperr.BadRequest("source 必须为 ths|dfcf|tgb")
	}
	now := s.now().In(timeutil.CN)
	endTS := SnapshotTS(now)
	startTS := now.AddDate(0, 0, -days).Format("2006010215") + "00"

	rows, err := s.store.HotRankTrend(ctx, code, source, startTS, endTS)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	timeSet := make(map[string]struct{}, len(rows))
	points := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		ts := dbval.String(r, "snap_ts")
		timeSet[ts] = struct{}{}
		points = append(points, map[string]any{
			"ts":   ts,
			"time": formatShortTS(ts),
			"rank": r["rank"],
			"rate": r["rate"],
			"pct":  r["pct"],
		})
	}
	times := make([]string, 0, len(timeSet))
	for ts := range timeSet {
		times = append(times, ts)
	}
	sort.Strings(times)

	return map[string]any{"code": code, "source": source, "points": points, "times": times}, nil
}

// Evolution 返回某平台近 hours 小时的完整名次演化（最多 60 只股票）。
func (s *Service) Evolution(ctx context.Context, source string, hours int) (map[string]any, error) {
	if !validSource(source) {
		return nil, apperr.BadRequest("source 必须为 ths|dfcf|tgb")
	}
	times, err := s.store.HotRankSnapshotTimes(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(times) == 0 {
		return nil, apperr.NotFound("暂无热榜快照，请先抓取")
	}
	if hours > len(times) {
		hours = len(times)
	}
	window := times[:hours]
	rows, err := s.store.HotRankRange(ctx, window[len(window)-1], window[0], source)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	type cell = hotCell

	perCode := make(map[string]map[string]cell)
	order := make([]string, 0)
	for _, r := range rows {
		code := dbval.String(r, "code")
		if stockcode.IsExcludedCode(code) {
			continue
		}
		if _, ok := perCode[code]; !ok {
			perCode[code] = make(map[string]cell)
			order = append(order, code)
		}
		perCode[code][dbval.String(r, "snap_ts")] = cell{rank: r["rank"], rate: r["rate"], pct: r["pct"]}
	}

	sort.SliceStable(order, func(i, j int) bool {
		ri := rankAt(perCode[order[i]], window[0])
		rj := rankAt(perCode[order[j]], window[0])
		if ri != rj {
			return ri < rj
		}
		return order[i] < order[j]
	})
	if len(order) > 60 {
		order = order[:60]
	}

	stocks := make([]map[string]any, 0, len(order))
	for _, code := range order {
		series := make([]map[string]any, 0, hours)
		for _, ts := range window {
			if pt, ok := perCode[code][ts]; ok {
				series = append(series, map[string]any{"ts": ts, "rank": pt.rank, "rate": pt.rate})
			} else {
				series = append(series, map[string]any{"ts": ts, "rank": nil, "rate": nil})
			}
		}
		stocks = append(stocks, map[string]any{
			"code":   code,
			"name":   s.stockName(ctx, code),
			"series": series,
		})
	}

	return map[string]any{
		"source": source,
		"label":  SourceLabels[source],
		"times":  window,
		"stocks": stocks,
	}, nil
}

func (s *Service) decorate(ctx context.Context, rows []map[string]any, prevRank map[string]int) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		code := dbval.String(r, "code")
		if stockcode.IsExcludedCode(code) {
			continue
		}
		name := dbval.String(r, "name")
		if name == "" {
			name = s.stockName(ctx, code)
		}

		_, hasCur := r["rank"]
		cur := dbval.Int(r, "rank")
		prev, hasPrev := prevRank[code]

		var prevAny any
		if hasPrev {
			prevAny = prev
		}
		var delta any
		if hasCur && hasPrev {
			delta = cur - prev
		}
		out = append(out, map[string]any{
			"rank":       r["rank"],
			"code":       code,
			"name":       name,
			"rate":       r["rate"],
			"price":      r["price"],
			"pct":        r["pct"],
			"rank_chg":   r["rank_chg"],
			"prev_rank":  prevAny,
			"rank_delta": delta,
		})
	}
	return out
}

// stockName 从本地股票池补全名称，5 分钟进程内缓存。
func (s *Service) stockName(ctx context.Context, code string) string {
	if stockcode.IsExcludedCode(code) {
		return ""
	}
	s.nameMu.Lock()
	defer s.nameMu.Unlock()

	now := s.now()
	if s.nameMap == nil || now.Sub(s.nameAt) > nameCacheTTL {
		m, err := s.store.StockNameMap(ctx)
		if err != nil {
			return ""
		}
		s.nameMap = m
		s.nameAt = now
	}
	return s.nameMap[code]
}

func validSource(src string) bool {
	for _, s := range Sources {
		if s == src {
			return true
		}
	}
	return false
}

func filterSource(rows []map[string]any, source string) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if dbval.String(r, "source") == source && !stockcode.IsExcludedCode(dbval.String(r, "code")) {
			out = append(out, r)
		}
	}
	return out
}

func prevRankMap(rows []map[string]any) map[string]int {
	out := make(map[string]int)
	for _, r := range rows {
		if stockcode.IsExcludedCode(dbval.String(r, "code")) {
			continue
		}
		if _, ok := r["rank"]; ok {
			out[dbval.String(r, "code")] = dbval.Int(r, "rank")
		}
	}
	return out
}

func rankOr999(row map[string]any) int {
	if r := dbval.Int(row, "rank"); r != 0 {
		return r
	}
	return 999
}

func rankAt(cells map[string]hotCell, ts string) int {
	if c, ok := cells[ts]; ok {
		if r := dbval.AsInt(c.rank); r != 0 {
			return r
		}
	}
	return 999
}

// hotCell 是某票某小时的展示字段。
type hotCell struct {
	rank any
	rate any
	pct  any
}

func formatShortTS(ts string) string {
	t, err := time.ParseInLocation("200601021504", ts, timeutil.CN)
	if err != nil {
		return ts
	}
	return t.Format("01-02 15:04")
}
