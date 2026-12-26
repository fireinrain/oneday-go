package cbvolume

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

const (
	baseDays  = 10
	ratioMin  = 3.0
	amountMin = 1e8
	fetchDays = 130
	keepDays  = 90
	workers   = 12
)

// CBQuote 是活跃度过滤所需字段。
type CBQuote struct {
	Name string
	Time string
}

type (
	UniverseSource func(ctx context.Context) ([]map[string]any, error)
	KlineSource    func(ctx context.Context, symbol, beg string) ([]map[string]any, error)
	QuoteSource    func(ctx context.Context, codes []string) (map[string]CBQuote, error)
)

// WithSources 注入可转债列表、日 K 与行情源。
func (s *Service) WithSources(u UniverseSource, k KlineSource, q QuoteSource) *Service {
	s.universe, s.klines, s.quotes = u, k, q
	return s
}

// DetectVolume 扫全市场转债，返回窗口内所有「显著放量」日。
func (s *Service) DetectVolume(ctx context.Context, days int) ([]map[string]any, error) {
	if s.universe == nil || s.klines == nil {
		return nil, fmt.Errorf("可转债数据源未配置")
	}
	now := s.now().In(timeutil.CN)
	beg := now.AddDate(0, 0, -fetchDays).Format(timeutil.DateLayout)
	today := now.Format(timeutil.DateLayout)
	intraday := now.Hour() < 15

	universe, err := s.universe(ctx)
	if err != nil {
		return nil, err
	}
	if len(universe) == 0 {
		return nil, fmt.Errorf("可转债列表为空，拒绝写入空池")
	}
	universe = s.activeOnly(ctx, universe)

	events := make(map[string]map[string]any)
	var mu sync.Mutex
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for _, u := range universe {
		wg.Add(1)
		sem <- struct{}{}
		go func(u map[string]any) {
			defer wg.Done()
			defer func() { <-sem }()
			code := dbval.String(u, "code")
			market := dbval.Int(u, "market")
			if market == 0 {
				market = 1
			}
			symbol := "sz" + code
			if market == 1 {
				symbol = "sh" + code
			}
			rows, err := s.klines(ctx, symbol, beg)
			if err != nil || len(rows) <= baseDays {
				return
			}
			from := len(rows) - maxInt(1, days)
			if from < 0 {
				from = 0
			}
			found := make([]map[string]any, 0)
			for idx := from; idx < len(rows); idx++ {
				r := rows[idx]
				date := dbval.String(r, "date")
				if intraday && date >= today {
					continue
				}
				amount := dbval.AsFloat(r["amount"])
				if amount == nil || *amount < amountMin || idx < baseDays {
					continue
				}
				base, ok := medianAmount(rows[idx-baseDays : idx])
				if !ok || base <= 0 || *amount/base < ratioMin {
					continue
				}
				found = append(found, map[string]any{
					"date": date, "code": code, "name": dbval.String(u, "name"),
					"market": market, "stock_code": dbval.String(u, "stock_code"),
					"stock_name":   dbval.String(u, "stock_name"),
					"stock_market": dbval.Int(u, "stock_market"),
					"price":        r["close"], "pct": r["pct"],
					"amount": amount, "volume": r["volume"],
					"ratio": numutil.Round(*amount/base, 2),
				})
			}
			if len(found) == 0 {
				return
			}
			mu.Lock()
			for _, r := range found {
				events[dbval.String(r, "date")+"|"+code] = r
			}
			mu.Unlock()
		}(u)
	}
	wg.Wait()

	out := make([]map[string]any, 0, len(events))
	for _, r := range events {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		di, dj := dbval.String(out[i], "date"), dbval.String(out[j], "date")
		if di != dj {
			return di < dj
		}
		return dbval.String(out[i], "code") < dbval.String(out[j], "code")
	})
	return out, nil
}

// activeOnly 用行情时间过滤退市/未上市券（时间 < 09:15 视为占位）。
func (s *Service) activeOnly(ctx context.Context, rows []map[string]any) []map[string]any {
	if s.quotes == nil || len(rows) == 0 {
		return rows
	}
	codes := make([]string, 0, len(rows))
	for _, r := range rows {
		codes = append(codes, dbval.String(r, "code"))
	}
	quotes := make(map[string]CBQuote)
	failed := make(map[int]bool)
	for i := 0; i < len(codes); i += 100 {
		end := i + 100
		if end > len(codes) {
			end = len(codes)
		}
		got, err := s.quotes(ctx, codes[i:end])
		if err != nil || len(got) == 0 {
			failed[i] = true
			continue
		}
		for k, v := range got {
			quotes[k] = v
		}
	}
	out := make([]map[string]any, 0, len(rows))
	for idx, r := range rows {
		if failed[(idx/100)*100] {
			out = append(out, r)
			continue
		}
		q := quotes[dbval.String(r, "code")]
		if len(q.Time) < 14 || q.Time[8:] < "091500" {
			continue
		}
		if q.Name != "" {
			r["name"] = q.Name
		}
		out = append(out, r)
	}
	return out
}

// Rescan 凌晨重扫：检测 → 落库 → 清理，不读写日更 meta。
func (s *Service) Rescan(ctx context.Context, days int) (map[string]any, error) {
	rows, err := s.DetectVolume(ctx, days)
	if err != nil {
		return nil, err
	}
	saved, err := s.store.SaveCBVolumePool(ctx, rows)
	if err != nil {
		return nil, err
	}
	cutoff := s.now().In(timeutil.CN).AddDate(0, 0, -keepDays).Format(timeutil.DateLayout)
	pruned, err := s.store.PruneCBVolume(ctx, cutoff)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status": "ok", "detected": len(rows), "saved": saved, "pruned": pruned,
	}, nil
}

// medianAmount 返回中位数；任一缺失返回 ok=false（与原实现一致）。
func medianAmount(rows []map[string]any) (float64, bool) {
	vals := make([]float64, 0, len(rows))
	for _, r := range rows {
		v := dbval.AsFloat(r["amount"])
		if v == nil {
			return 0, false
		}
		vals = append(vals, *v)
	}
	if len(vals) == 0 {
		return 0, false
	}
	sort.Float64s(vals)
	mid := len(vals) / 2
	if len(vals)%2 == 1 {
		return vals[mid], true
	}
	return (vals[mid-1] + vals[mid]) / 2, true
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Backfill 手工补跑可转债放量检测并落库（days 夹取到 10~90）。
// force=false 时同一自然日已成功补过则直接返回 cached。
// 上游抓取失败返回 502；上游结果为空时返回 empty，不写正式日更标记。
func (s *Service) Backfill(ctx context.Context, days int, force bool) (map[string]any, error) {
	return s.backfill(ctx, days, force, false, true)
}

func (s *Service) backfill(ctx context.Context, days int, force, init, mapDetectErr bool) (map[string]any, error) {
	if days < 10 {
		days = 10
	} else if days > 90 {
		days = 90
	}
	today := s.now().In(timeutil.CN).Format(timeutil.DateLayout)
	kind := "cb_volume"
	if init {
		kind = "cb_volume_init"
	}
	if !force {
		v, ok, err := s.store.GetFetchMeta(ctx, today, kind)
		if err != nil {
			slog.Default().Warn("可转债放量: 读取抓取标记失败", "kind", kind, "error", err)
		}
		if ok && v != "" {
			return map[string]any{"status": "cached", "date": today}, nil
		}
	}

	rows, detectErr := s.DetectVolume(ctx, days)
	if detectErr != nil {
		if init {
			// 懒补失败也写标记，避免页面轮询反复打上游。
			if err := s.store.SetFetchMeta(ctx, today, kind); err != nil {
				slog.Default().Warn("可转债放量: 写入失败标记失败", "kind", kind, "error", err)
			}
		}
		if mapDetectErr {
			return nil, apperr.New(502, 502, "可转债数据源不可用: "+detectErr.Error())
		}
		return nil, detectErr
	}

	saved, err := s.store.SaveCBVolumePool(ctx, rows)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	cutoff := s.now().In(timeutil.CN).AddDate(0, 0, -keepDays).Format(timeutil.DateLayout)
	pruned, err := s.store.PruneCBVolume(ctx, cutoff)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	// init 懒补无条件盖标记；正式日更只在有数据时盖，空结果留给当天重试。
	if init || len(rows) > 0 {
		if err := s.store.SetFetchMeta(ctx, today, kind); err != nil {
			slog.Default().Warn("可转债放量: 写入抓取标记失败", "kind", kind, "error", err)
		}
	}
	if len(rows) == 0 {
		return map[string]any{"status": "empty", "date": today, "detected": 0, "saved": 0}, nil
	}
	return map[string]any{"status": "ok", "date": today, "detected": len(rows), "saved": saved, "pruned": pruned}, nil
}
