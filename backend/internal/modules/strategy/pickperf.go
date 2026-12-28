package strategy

import (
	"context"
	"sort"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	sbase "github.com/fireinrain/oneday-go/backend/internal/strategy"
)

// maxPickPerfRows 是单个 (日期, 策略) 读取上限。
const maxPickPerfRows = 1000

// PickPerfFilter 是选股历史筛选条件（与 store.PickPerfFilter 字段一致，供 HTTP 层使用）。
type PickPerfFilter = store.PickPerfFilter

// PickPerfRows 返回分页明细，并附加语义化收益字段。
func (s *Service) PickPerfRows(ctx context.Context, f PickPerfFilter, page, pageSize int) (
	[]map[string]any, int, int, error) {
	if pageSize < 1 {
		pageSize = 1
	}
	if pageSize > 200 {
		pageSize = 200
	}
	total, err := s.store.CountPickPerf(ctx, f)
	if err != nil {
		return nil, 0, 0, apperr.Internal(err)
	}
	pages := (total + pageSize - 1) / pageSize
	if pages < 1 {
		pages = 1
	}
	if page < 1 {
		page = 1
	}
	if page > pages {
		page = pages
	}
	rows, err := s.store.ListPickPerf(ctx, f, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, 0, apperr.Internal(err)
	}

	// 存量行可能 name 为空，按页补一次股票池（只影响展示）。
	missing := make([]string, 0)
	for _, r := range rows {
		if dbval.String(r, "name") == "" {
			missing = append(missing, dbval.String(r, "code"))
		}
	}
	if len(missing) > 0 {
		if names, err := s.store.StockNames(ctx); err == nil {
			for _, r := range rows {
				if dbval.String(r, "name") == "" {
					if n := names[dbval.String(r, "code")]; n != "" {
						r["name"] = n
					}
				}
			}
		}
	}

	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if stockcode.IsExcludedCode(dbval.String(r, "code")) {
			continue
		}
		item := make(map[string]any, len(r)+4)
		for k, v := range r {
			item[k] = v
		}
		item["ret_auction_auction"] = r["r_oo"]
		item["ret_auction_close"] = r["r_oc"]
		item["ret_close_auction"] = r["r_co"]
		item["ret_close_close"] = r["r_cc"]
		out = append(out, item)
	}
	return out, total, pages, nil
}

// PickPerfSignals 读取 15:25 跑批快照并装配选股清单（不重跑策略）。
func (s *Service) PickPerfSignals(ctx context.Context, date, strategyName, buyTiming string, includeAvoid bool) (map[string]any, error) {
	snaps, err := s.store.PickPerfSnapshots(ctx, date)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	ran := make([]string, 0, len(snaps))
	for k := range snaps {
		ran = append(ran, k)
	}
	sort.Strings(ran)

	snap, ok := snaps[strategyName]
	if !ok {
		return map[string]any{
			"date": date, "strategy": strategyName, "source": "none",
			"ran_strategies": ran, "picks": []map[string]any{},
			"count": 0, "empty_reason": "",
		}, nil
	}

	rows, err := s.store.ListPickPerf(ctx,
		store.PickPerfFilter{SignalDate: date, Strategy: strategyName}, maxPickPerfRows, 0)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	sigs := make([]sbase.Signal, 0, len(rows))
	for _, r := range rows {
		if stockcode.IsExcludedCode(dbval.String(r, "code")) {
			continue
		}
		sigs = append(sigs, sbase.Signal{
			Date: date, Code: dbval.String(r, "code"), Name: dbval.String(r, "name"),
			Strategy: strategyName, Mode: dbval.String(r, "mode"),
			Score: dbval.OrZero(dbval.AsFloat(r["score"])), MetaJSON: dbval.String(r, "meta_json"),
		})
	}

	out, err := s.BuildPicks(ctx, strategyName, date, sigs, buyTiming, includeAvoid)
	if err != nil {
		return nil, err
	}
	out["source"] = "snapshot"
	if v := snap["updated_at"]; v != nil {
		out["snapshot_at"] = v
	} else {
		out["snapshot_at"] = snap["created_at"]
	}

	picks := out["picks"].([]map[string]any)
	allAvoid := true
	for _, p := range picks {
		if b, ok := p["tradeable"].(bool); ok && b {
			allAvoid = false
			break
		}
	}
	if len(picks) == 0 || allAvoid {
		if dbval.String(out, "empty_reason") == "" {
			out["empty_reason"] = dbval.String(snap, "empty_reason")
		}
	} else {
		out["empty_reason"] = ""
	}
	out["ran_strategies"] = ran
	return out, nil
}

// PickPerfSummary 返回分策略汇总、重叠度、日期与计数。
func (s *Service) PickPerfSummary(ctx context.Context, start, end string, includeAvoid bool) (map[string]any, error) {
	onlyTradeable := !includeAvoid
	rows, err := s.store.PickPerfSummary(ctx, start, end, onlyTradeable)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	byName := make(map[string]map[string]any, len(rows))
	for _, r := range rows {
		byName[dbval.String(r, "strategy")] = r
	}
	// 0 样本策略也要出现，否则「当天无信号」与「策略没配」看起来一样。
	for _, meta := range defaultRegistry {
		if _, ok := byName[meta.Name]; ok {
			continue
		}
		empty := map[string]any{
			"strategy": meta.Name, "total_rows": 0, "unique_pairs": 0,
			"days": 0, "sample_ok": false,
		}
		for _, c := range []string{"r_oo", "r_oc", "r_co", "r_cc"} {
			empty[c] = map[string]any{"n": 0, "avg": nil, "net": nil, "win_rate": nil, "best": nil, "worst": nil}
		}
		byName[meta.Name] = empty
	}

	ordered := make([]map[string]any, 0, len(byName))
	inRegistry := make(map[string]bool, len(defaultRegistry))
	for _, meta := range defaultRegistry {
		inRegistry[meta.Name] = true
		if v, ok := byName[meta.Name]; ok {
			ordered = append(ordered, v)
		}
	}
	extra := make([]string, 0)
	for name := range byName {
		if !inRegistry[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	for _, name := range extra {
		ordered = append(ordered, byName[name])
	}

	labels := map[string]string{
		"r_oo": "竞价买→竞价卖", "r_oc": "竞价买→尾盘卖",
		"r_co": "尾盘买→竞价卖", "r_cc": "尾盘买→尾盘卖",
	}
	for _, r := range ordered {
		r["combo_labels"] = labels
	}

	overlap, err := s.store.PickPerfOverlap(ctx, start, end)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	dates, err := s.store.PickPerfDates(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	counts, err := s.store.PickPerfCounts(ctx, start, end, onlyTradeable)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	pending, err := s.store.PendingPickPerfReasonCounts(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	return map[string]any{
		"start": start, "end": end, "include_avoid": includeAvoid,
		"strategies": ordered, "overlap": overlap, "dates": dates,
		"counts": counts, "pending": pending,
	}, nil
}
