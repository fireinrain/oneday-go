// Package backfill 迁移 K 线历史回补管理。
//
// 包含状态/覆盖度查询、开关控制、整年删除、重建覆盖度、日更补跑与成交额导入；
// 按年回补 worker 在 internal/jobs。
package backfill

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// YearFrom 是支持的最早年份。
const YearFrom = 2008

// Config 是回补配置。
type Config struct {
	YearFrom int
}

// Service 是回补管理业务逻辑。
type Service struct {
	store Store
	cache *cache.Cache
	now   func() time.Time
	cfg   Config
}

// NewService 创建服务；cache 可为 nil。
func NewService(st Store, c *cache.Cache) *Service {
	return &Service{store: st, cache: c, now: time.Now, cfg: Config{YearFrom: YearFrom}}
}

// PendingYears 返回未打完成标记的年份（force 时全部返回）。
func (s *Service) PendingYears(ctx context.Context, years []int, force bool) ([]int, error) {
	out := make([]int, 0, len(years))
	for _, y := range years {
		if force {
			out = append(out, y)
			continue
		}
		v, ok, err := s.store.GetFetchMeta(ctx, strconv.Itoa(y), "backfill")
		if err != nil {
			return nil, err
		}
		if !ok || v == "" {
			out = append(out, y)
		}
	}
	return out, nil
}

// Status 返回开关状态、进度、待补年份，可选覆盖度。
func (s *Service) Status(ctx context.Context, withCoverage bool) (map[string]any, error) {
	on := s.meta(ctx, "history_backfill") == "1"
	force := s.meta(ctx, "history_backfill_force") == "1"
	nowYear := s.now().In(timeutil.CN).Year()

	from := s.yearMeta(ctx, "history_backfill_from", s.cfg.YearFrom)
	to := s.yearMeta(ctx, "history_backfill_to", nowYear)
	if from < s.cfg.YearFrom {
		from = s.cfg.YearFrom
	}
	years := make([]int, 0, nowYear-s.cfg.YearFrom+1)
	for y := s.cfg.YearFrom; y <= nowYear; y++ {
		years = append(years, y)
	}

	pending, err := s.PendingYears(ctx, years, force)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if pending == nil {
		pending = []int{}
	}

	var coverage, refreshed any
	if withCoverage {
		coverage, refreshed, err = s.coverage(ctx, years)
		if err != nil {
			return nil, apperr.Internal(err)
		}
	}

	// running 由开关、worker 写入的当前年份与待补数推导（原实现为内存态）。
	var currentYear any
	if raw := s.meta(ctx, "history_backfill_current"); raw != "" {
		if y, err := strconv.Atoi(raw); err == nil {
			currentYear = y
		}
	}
	running := map[string]any{
		"on": on, "year": currentYear, "done": len(years) - len(pending),
		"total": len(years), "code": "", "cancelled": false,
	}
	return map[string]any{
		"on": on, "force": force,
		"range":         map[string]any{"from": from, "to": to},
		"running":       running,
		"pending":       pending,
		"pending_count": len(pending),
		"coverage":      coverage,
		"refreshed_at":  refreshed,
	}, nil
}

// coverage 计算各年份覆盖度（读物化汇总表，不在热路径聚合 daily_kline）。
func (s *Service) coverage(ctx context.Context, years []int) ([]map[string]any, any, error) {
	per := make(map[string]map[string]int)
	rows, err := s.store.KlineYearCodeCounts(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rows {
		y := dbval.String(r, "year")
		if per[y] == nil {
			per[y] = make(map[string]int)
		}
		per[y][dbval.String(r, "code")] = dbval.Int(r, "cnt")
	}
	totalCodes, err := s.store.StockCodeCount(ctx)
	if err != nil {
		return nil, nil, err
	}
	today := s.now().In(timeutil.CN).Format(timeutil.DateLayout)

	out := make([]map[string]any, 0, len(years))
	for _, y := range years {
		cal, err := s.store.CalendarYear(ctx, y)
		if err != nil {
			return nil, nil, err
		}
		tradingDays := 0
		for _, d := range cal {
			if d <= today {
				tradingDays++
			}
		}
		present, covered := 0, 0
		for _, cnt := range per[strconv.Itoa(y)] {
			present++
			if cnt >= tradingDays {
				covered++
			}
		}
		var td any
		if tradingDays > 0 {
			td = tradingDays
		}
		v, ok, err := s.store.GetFetchMeta(ctx, strconv.Itoa(y), "backfill")
		if err != nil {
			slog.Default().Warn("回补: 读取年度完成标记失败", "year", y, "error", err)
		}
		out = append(out, map[string]any{
			"year": y, "trading_days": td, "present": present, "covered": covered,
			"total_codes": totalCodes, "done": ok && v != "",
		})
	}

	var refreshed any
	stats, err := s.store.KlineYearStatRows(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range stats {
		if v := r["refreshed_at"]; v != nil {
			refreshed = v
			break
		}
	}
	return out, refreshed, nil
}

// Delete 删除某年的全部日线并清除完成标记。
func (s *Service) Delete(ctx context.Context, year int) (map[string]any, error) {
	nowYear := s.now().In(timeutil.CN).Year()
	if year < 1990 || year > nowYear {
		return map[string]any{
			"deleted": 0,
			"message": "年份 " + strconv.Itoa(year) + " 不在支持范围（1990~" + strconv.Itoa(nowYear) + "）",
		}, nil
	}

	n, err := s.store.DeleteKlineYear(ctx, year)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if err := s.store.SetMeta(ctx, store.FetchMetaKey("backfill", strconv.Itoa(year)), ""); err != nil {
		return nil, apperr.Internal(err)
	}
	cleared := s.invalidate(ctx, "bf") + s.invalidate(ctx, "api:review")

	msg := strconv.Itoa(year) + " 年没有日K数据"
	if n > 0 {
		msg = "已删除 " + strconv.Itoa(year) + " 年 " + strconv.Itoa(n) + " 行日K数据"
	}
	return map[string]any{"deleted": n, "cache_cleared": cleared, "message": msg}, nil
}

// RebuildCoverage 重算按年汇总表。
func (s *Service) RebuildCoverage(ctx context.Context) (map[string]any, error) {
	years, codeYears, err := s.store.RefreshKlineYearStat(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	cleared := s.invalidate(ctx, "bf")
	return map[string]any{
		"years": years, "code_years": codeYears, "cache_cleared": cleared,
		"message": "已重算按年汇总：" + strconv.Itoa(years) + " 个年份、" + strconv.Itoa(codeYears) + " 个票年",
	}, nil
}

// MarketAmountRow 是成交额导入行（单位：亿元）。
type MarketAmountRow struct {
	Date        string   `json:"date"`
	ShAmount    *float64 `json:"sh_amount"`
	SzAmount    *float64 `json:"sz_amount"`
	TotalAmount *float64 `json:"total_amount"`
}

// ImportMarketAmount 校验并写入外部核对过的两市成交额。
func (s *Service) ImportMarketAmount(ctx context.Context, rows []MarketAmountRow) (map[string]any, error) {
	if len(rows) == 0 {
		return nil, apperr.BadRequest("需要 rows 数组")
	}
	if len(rows) > 500 {
		return nil, apperr.BadRequest("单次最多 500 行")
	}

	cleaned := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		d := r.Date
		if len(d) != 8 || !allDigits(d) {
			return nil, apperr.BadRequest("日期须为 YYYYMMDD：" + d)
		}
		vals := make(map[string]float64, 3)
		for _, item := range []struct {
			key string
			v   *float64
		}{
			{"sh_amount", r.ShAmount}, {"sz_amount", r.SzAmount}, {"total_amount", r.TotalAmount},
		} {
			if item.v == nil {
				continue
			}
			if *item.v <= 0 || *item.v > 100000 {
				return nil, apperr.BadRequest(d + " " + item.key + " 超出合理范围：" + strconv.FormatFloat(*item.v, 'f', -1, 64))
			}
			vals[item.key] = numutil.Round(*item.v, 2)
		}
		total, hasTotal := vals["total_amount"]
		sh, hasSH := vals["sh_amount"]
		sz, hasSZ := vals["sz_amount"]
		if !hasTotal && hasSH && hasSZ {
			total = numutil.Round(sh+sz, 2)
			vals["total_amount"] = total
		} else if !hasTotal {
			return nil, apperr.BadRequest(d + " 缺少可计算的总成交额")
		}

		row := map[string]any{"date": d}
		for k, v := range vals {
			row[k] = v
		}
		cleaned = append(cleaned, row)

		var shPtr, szPtr *float64
		if hasSH {
			v := vals["sh_amount"]
			shPtr = &v
		}
		if hasSZ {
			v := vals["sz_amount"]
			szPtr = &v
		}
		t := total
		if err := s.store.SetMarketAmount(ctx, d, shPtr, szPtr, &t); err != nil {
			return nil, apperr.Internal(err)
		}
	}
	s.invalidate(ctx, "api:review")
	return map[string]any{"imported": len(cleaned), "rows": cleaned}, nil
}

func (s *Service) meta(ctx context.Context, key string) string {
	v, _, err := s.store.GetMeta(ctx, key)
	if err != nil {
		return ""
	}
	return v
}

func (s *Service) yearMeta(ctx context.Context, key string, def int) int {
	raw := s.meta(ctx, key)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

func (s *Service) invalidate(ctx context.Context, prefix string) int {
	if s.cache == nil {
		return 0
	}
	n, err := s.cache.InvalidatePrefix(ctx, prefix)
	if err != nil {
		slog.Default().Warn("回补: 缓存失效失败", "prefix", prefix, "error", err)
	}
	return n
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ControlInput 是回补开关控制参数。
type ControlInput struct {
	Action   string `json:"action"`
	YearFrom int    `json:"year_from"`
	YearTo   int    `json:"year_to"`
	Force    bool   `json:"force"`
	Auto     bool   `json:"auto"`
}

// Control 启动或停止按年回补（worker 由调度器每 5 秒轮询开关）。
// auto=true 时检测 YearFrom~今年内所有未完成年份；若全部完成则不开开关。
func (s *Service) Control(ctx context.Context, in ControlInput) (map[string]any, error) {
	if in.Action == "stop" {
		if err := s.store.SetMeta(ctx, "history_backfill", "0"); err != nil {
			return nil, apperr.Internal(err)
		}
		return map[string]any{"on": false, "message": "已停止回补（当前标的最多再拉完本品即退出）"}, nil
	}
	if in.Action != "start" {
		return map[string]any{"on": false, "message": "未知动作 " + in.Action}, nil
	}

	nowYear := s.now().In(timeutil.CN).Year()
	yearFrom := s.cfg.YearFrom
	if in.YearFrom != 0 {
		yearFrom = in.YearFrom
	}
	if s.meta(ctx, "history_backfill") == "1" {
		return map[string]any{"on": true, "message": "回补正在运行中，请先停止再调整范围"}, nil
	}

	var from, to int
	if in.Auto {
		from, to = yearFrom, nowYear
	} else {
		from, to = yearFrom, nowYear
		if in.YearTo != 0 {
			to = in.YearTo
		}
	}
	if from < s.cfg.YearFrom {
		return map[string]any{"on": false, "message": "年份不能早于 " + strconv.Itoa(s.cfg.YearFrom)}, nil
	}
	if from > to {
		return map[string]any{"on": false, "message": "year_from 不能大于 year_to"}, nil
	}

	years := make([]int, 0, to-from+1)
	for y := from; y <= to; y++ {
		years = append(years, y)
	}
	todo, err := s.PendingYears(ctx, years, in.Force)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(todo) == 0 {
		if in.Auto {
			return map[string]any{"on": false, "pending": []int{},
				"message": strconv.Itoa(from) + "~" + strconv.Itoa(to) + " 全部年份均已补全，无需回补"}, nil
		}
		return map[string]any{"on": false, "pending": []int{},
			"message": strconv.Itoa(from) + " 年已有完成标记，如需重拉请勾选「强制重拉」"}, nil
	}

	force := "0"
	if in.Force {
		force = "1"
	}
	for k, v := range map[string]string{
		"history_backfill_from":  strconv.Itoa(from),
		"history_backfill_to":    strconv.Itoa(to),
		"history_backfill_force": force,
	} {
		if err := s.store.SetMeta(ctx, k, v); err != nil {
			return nil, apperr.Internal(err)
		}
	}
	if err := s.store.SetMeta(ctx, "history_backfill", "1"); err != nil {
		return nil, apperr.Internal(err)
	}

	scope := strconv.Itoa(from)
	if in.Auto {
		scope = strconv.Itoa(from) + "~" + strconv.Itoa(to)
	}
	parts := make([]string, 0, len(todo))
	for _, y := range todo {
		parts = append(parts, strconv.Itoa(y))
	}
	return map[string]any{
		"on": true, "pending": todo,
		"message": "检测到 " + strconv.Itoa(len(todo)) + " 个待补年份（" + scope +
			"），已按顺序回补：" + strings.Join(parts, "、"),
	}, nil
}
