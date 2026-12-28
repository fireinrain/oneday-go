package auction

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

const (
	quoteWindowLow  = "0925"
	quoteWindowHigh = "0929"
	minCoverage     = 0.97
	retrySec        = 30
	maxAttempts     = 4
)

// SpotSource 抓取全市场竞价报价。
type SpotSource func(ctx context.Context) (raw []map[string]any, dead []string, total int, err error)

// WithSpotSource 注入竞价行情源。
func (s *Service) WithSpotSource(f SpotSource) *Service {
	s.spot = f
	return s
}

// WithCache 注入缓存（采集成功后失效 api:auction 前缀）。
func (s *Service) WithCache(c *cache.Cache) *Service {
	s.cache = c
	return s
}

// WithFreeFloatShares 注入自由流通股本抓取器（按日进程内缓存）。
func (s *Service) WithFreeFloatShares(f func(ctx context.Context) (map[string]float64, error)) *Service {
	s.freeFFS = f
	return s
}

// freeFloatSharesOf 返回当日自由流通股本映射（成功时缓存到当天）。
func (s *Service) freeFloatSharesOf(ctx context.Context, d string) map[string]float64 {
	s.ffsMu.Lock()
	defer s.ffsMu.Unlock()
	if s.ffsDate == d && len(s.ffsCache) > 0 {
		return s.ffsCache
	}
	if s.freeFFS == nil {
		return map[string]float64{}
	}
	got, err := s.freeFFS(ctx)
	if err != nil || len(got) == 0 {
		return map[string]float64{}
	}
	s.ffsDate, s.ffsCache = d, got
	return got
}

// NewTencentSpotSource 用腾讯批量行情构造竞价源。
// symbols 返回带市场前缀的代码；batch 返回 code → 原始字段。
func NewTencentSpotSource(
	batch func(ctx context.Context, symbols []string) (map[string][]string, error),
	symbols func(ctx context.Context) ([]string, error),
	workers int,
) SpotSource {
	if workers < 1 {
		workers = 1
	}
	return func(ctx context.Context) ([]map[string]any, []string, int, error) {
		syms, err := symbols(ctx)
		if err != nil {
			return nil, nil, 0, err
		}
		filtered := syms[:0]
		for _, sym := range syms {
			if stockcode.IsExcludedCode(sym) || strings.HasPrefix(strings.ToLower(sym), "bj") {
				continue
			}
			filtered = append(filtered, sym)
		}
		syms = filtered
		if len(syms) == 0 {
			return nil, nil, 0, nil
		}
		const chunk = 400
		batches := make([][]string, 0, len(syms)/chunk+1)
		for i := 0; i < len(syms); i += chunk {
			end := i + chunk
			if end > len(syms) {
				end = len(syms)
			}
			batches = append(batches, syms[i:end])
		}

		type result struct {
			rows   []map[string]any
			errMsg string
		}
		results := make([]result, len(batches))
		sem := make(chan struct{}, workers)
		var wg sync.WaitGroup
		for i, b := range batches {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int, b []string) {
				defer wg.Done()
				defer func() { <-sem }()
				raw, err := batch(ctx, b)
				if err != nil {
					slog.Default().Warn("竞价行情批次抓取失败", "batch_start", i*chunk, "error", err)
					results[i] = result{errMsg: "行情批次抓取失败"}
					return
				}
				rows := make([]map[string]any, 0, len(raw))
				for _, f := range raw {
					if row, ok := spotRow(f); ok {
						code, _ := row["code"].(string)
						if stockcode.IsExcludedCode(code) {
							continue
						}
						rows = append(rows, row)
					}
				}
				results[i] = result{rows: rows}
			}(i, b)
		}
		wg.Wait()

		out := make([]map[string]any, 0)
		dead := make([]string, 0)
		for i, r := range results {
			out = append(out, r.rows...)
			if r.errMsg != "" {
				dead = append(dead, fmt.Sprintf("[%d:%d](%s)", i*chunk, i*chunk+len(batches[i]), r.errMsg))
			}
		}
		return out, dead, len(syms), nil
	}
}

// spotRow 按原实现字段下标解析一行腾讯行情。
func spotRow(f []string) (map[string]any, bool) {
	if len(f) < 50 {
		return nil, false
	}
	num := func(i int, mult float64) *float64 {
		if i >= len(f) || f[i] == "" {
			return nil
		}
		v, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return nil
		}
		v *= mult
		return &v
	}
	pre, open := num(4, 1), num(5, 1)
	if pre == nil || open == nil || *pre <= 0 || *open <= 0 {
		return nil, false
	}
	amount := num(37, 1e4)
	if stockcode.IsExcludedCode(f[2]) {
		return nil, false
	}
	return map[string]any{
		"code": f[2], "name": f[1], "price": num(3, 1),
		"pre_close": pre, "open": open,
		"gap_pct":      numutil.Round((*open/(*pre)-1)*100, 2),
		"vol":          num(6, 1),
		"amount":       amount,
		"float_mv":     num(44, 1e8),
		"turnover":     num(38, 1),
		"volume_ratio": num(49, 1),
		"ts":           f[30],
	}, true
}

// FilterKept 挑出当日 9:25~9:29 的有效行。
func FilterKept(raw []map[string]any, d string, low, high string) (kept []map[string]any, stale, outside int) {
	kept = make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		if stockcode.IsExcludedCode(dbval.AsString(r["code"])) {
			continue
		}
		ts := dbval.AsString(r["ts"])
		if len(ts) < 12 || !isDigits(ts[:8]) || !isDigits(ts[8:12]) {
			stale++
			continue
		}
		if ts[:8] != d {
			stale++
			continue
		}
		if ts[8:12] < low || ts[8:12] > high {
			outside++
			continue
		}
		row := make(map[string]any, len(r))
		for k, v := range r {
			if k == "ts" {
				continue
			}
			row[k] = v
		}
		row["date"] = d
		row["captured_at"] = ts
		row["price"] = r["open"] // 竞价成交价就是今开
		kept = append(kept, row)
	}
	return kept, stale, outside
}

// Coverage 覆盖率；总数未知返回 nil。
func Coverage(kept, total int) *float64 {
	if total <= 0 {
		return nil
	}
	v := numutil.Round(float64(kept)/float64(total), 4)
	return &v
}

// IsComplete 覆盖率是否达标。
func IsComplete(cov *float64, min float64) bool {
	return cov != nil && *cov >= min
}

// Capture 抓取当日竞价快照。
// force 只绕过时钟与幂等门禁，不绕过行情时间戳窗口。
func (s *Service) Capture(ctx context.Context, date string, force bool) (map[string]any, error) {
	now := s.now().In(timeutil.CN)
	today := now.Format(timeutil.DateLayout)
	d := date
	if d == "" {
		d = today
	}
	if d != today {
		return map[string]any{
			"date": d, "status": "unsupported", "count": 0,
			"message": "免费行情只有当下快照，历史日期无法补抓（需 Tushare 付费接口）",
		}, nil
	}
	if !force {
		if v, ok := readFetchMetaLog(ctx, s.store, d, "call_auction"); ok && v != "" {
			return map[string]any{"date": d, "status": "cached", "count": 0, "message": "今日已采集"}, nil
		}
		if until, ok := readMetaLog(ctx, s.store, "auction:retry:"+d); ok && until != "" {
			if t, err := time.Parse(time.RFC3339, until); err == nil && now.Before(t) {
				return map[string]any{"date": d, "status": "retry_later", "count": 0, "message": "上次采集不完整，冷却中"}, nil
			}
		}
	}

	attempts := metaInt(ctx, s.store, "auction:attempts:"+d) + 1
	writeMetaLog(ctx, s.store, "auction:attempts:"+d, strconv.Itoa(attempts))
	started := time.Now()

	if s.spot == nil {
		return nil, apperr.New(502, 502, "竞价行情源未配置")
	}
	raw, dead, total, err := s.spot(ctx)
	if err != nil {
		return nil, apperr.Upstream("竞价行情抓取失败", err)
	}
	kept, stale, outside := FilterKept(raw, d, quoteWindowLow, quoteWindowHigh)

	// 自由流通市值 = 自由流通股本 × 竞价价；缺股本的票保留 None，
	// 绝不用流通市值顶替（两个口径不能混用）。
	ffs := map[string]float64{}
	if len(kept) > 0 {
		ffs = s.freeFloatSharesOf(ctx, d)
	}
	nFFMV := 0
	for _, r := range kept {
		shares, ok := ffs[dbval.AsString(r["code"])]
		price := dbval.AsFloat(r["price"])
		if ok && shares > 0 && price != nil && *price > 0 {
			r["free_float_mv"] = shares * (*price)
			nFFMV++
		} else {
			r["free_float_mv"] = nil
		}
	}

	stamps := make([]string, 0, len(kept))
	for _, r := range kept {
		stamps = append(stamps, dbval.AsString(r["captured_at"]))
	}
	sortStrings(stamps)

	cov := Coverage(len(kept), total)
	stats := map[string]any{
		"fetched": len(raw), "kept": len(kept), "total": total,
		"coverage": cov, "stale_date": stale, "outside_window": outside,
		"dead_batches": len(dead), "free_float_mv": nFFMV,
		"fetch_sec": numutil.Round(time.Since(started).Seconds(), 1),
		"attempt":   attempts,
	}
	if len(stamps) > 0 {
		stats["ts_min"], stats["ts_max"] = stamps[0], stamps[len(stamps)-1]
	} else {
		stats["ts_min"], stats["ts_max"] = nil, nil
	}

	n := 0
	if len(kept) > 0 {
		n, err = s.store.UpsertCallAuctionSnapshot(ctx, kept)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		if _, err := s.store.RebuildCallAuctionDailyStats(ctx, []string{d}); err != nil {
			return nil, apperr.Internal(err)
		}
		if s.cache != nil {
			for _, prefix := range []string{"api:auction", auctionDayKey(d), auctionSnapshotPrefix(d)} {
				if _, err := s.cache.InvalidatePrefix(ctx, prefix); err != nil {
					slog.Default().Warn("竞价缓存失效失败", "prefix", prefix, "error", err)
				}
			}
		}
	}
	if quality, jerr := json.Marshal(stats); jerr != nil {
		slog.Default().Warn("竞价质量统计序列化失败", "date", d, "error", jerr)
	} else {
		writeMetaLog(ctx, s.store, "auction:quality:"+d, string(quality))
	}
	if s.cache != nil && len(kept) > 0 {
		// 采集结束后一次性构建完整快照（含 AQS 与列表）并缓存 23h30m，
		// 页面查看时只做排序/截断，不再反复查库与计算。
		if _, err := s.daySnapshot(ctx, d); err != nil {
			slog.Default().Warn("竞价快照构建失败", "date", d, "error", err)
		}
	}

	out := map[string]any{"date": d, "count": n}
	for k, v := range stats {
		out[k] = v
	}

	if len(kept) > 0 && IsComplete(cov, minCoverage) {
		writeFetchMetaLog(ctx, s.store, d, "call_auction")
		writeMetaLog(ctx, s.store, "auction:retry:"+d, "")
		writeMetaLog(ctx, s.store, "auction:attempts:"+d, "0")
		out["status"] = "ok"
		return out, nil
	}

	status := "empty"
	if len(kept) > 0 {
		status = "degraded"
	}
	if attempts >= maxAttempts {
		writeFetchMetaLog(ctx, s.store, d, "call_auction")
		writeMetaLog(ctx, s.store, "auction:retry:"+d, "")
		out["message"] = "已达重试上限，今日快照不完整（见覆盖率）"
	} else {
		delay := retrySec * minInt(attempts, 3)
		retryAt := now.Add(time.Duration(delay) * time.Second).Format(time.RFC3339)
		writeMetaLog(ctx, s.store, "auction:retry:"+d, retryAt)
		if len(kept) > 0 {
			out["message"] = "覆盖率不足 97%"
		} else {
			out["message"] = "行情时间戳不在 9:25~9:30 窗口，或全部停牌/无竞价成交"
		}
	}
	out["status"] = status
	return out, nil
}

func metaInt(ctx context.Context, st interface {
	GetMeta(context.Context, string) (string, bool, error)
}, key string) int {
	raw, ok, err := st.GetMeta(ctx, key)
	if err != nil || !ok {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return n
}

func sortStrings(v []string) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j] < v[j-1]; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// metaStore 是竞价采集用来记录重试/抓取标记的最小存储接口。
type metaStore interface {
	GetMeta(context.Context, string) (string, bool, error)
	SetMeta(context.Context, string, string) error
	GetFetchMeta(context.Context, string, string) (string, bool, error)
	SetFetchMeta(context.Context, string, string) error
}

// 元数据/抓取标记读写失败不阻断采集主流程（下次仍会重试或重采），
// 但必须记录告警，避免重试冷却、尝试次数等状态静默丢失。
func readMetaLog(ctx context.Context, st metaStore, key string) (string, bool) {
	v, ok, err := st.GetMeta(ctx, key)
	if err != nil && ctx.Err() == nil {
		slog.Default().Warn("竞价采集: 读取元数据失败", "key", key, "error", err)
	}
	return v, ok
}

func writeMetaLog(ctx context.Context, st metaStore, key, val string) {
	if err := st.SetMeta(ctx, key, val); err != nil && ctx.Err() == nil {
		slog.Default().Warn("竞价采集: 写入元数据失败", "key", key, "error", err)
	}
}

func readFetchMetaLog(ctx context.Context, st metaStore, date, kind string) (string, bool) {
	v, ok, err := st.GetFetchMeta(ctx, date, kind)
	if err != nil && ctx.Err() == nil {
		slog.Default().Warn("竞价采集: 读取抓取标记失败", "date", date, "kind", kind, "error", err)
	}
	return v, ok
}

func writeFetchMetaLog(ctx context.Context, st metaStore, date, kind string) {
	if err := st.SetFetchMeta(ctx, date, kind); err != nil && ctx.Err() == nil {
		slog.Default().Warn("竞价采集: 写入抓取标记失败", "date", date, "kind", kind, "error", err)
	}
}
