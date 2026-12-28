// Package fundflow 迁移资金趋势的只读接口。
//
// 已迁移：/api/ff/dates、/board、/history、/rank-days、/rank-history。
// 未迁移：实时资金流、创业板权重榜、成交额榜、抓取与历史导入
// （依赖外部数据源与写操作，见功能矩阵）。
package fundflow

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/marketclock"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// SectorSnapshotSource 抓取板块资金最新快照。
type SectorSnapshotSource func(ctx context.Context) ([]map[string]any, error)

// Service 是资金趋势业务逻辑。
type Service struct {
	store          Store
	sectorEM       SectorSnapshotSource
	sectorCLS      SectorSnapshotSource
	amountTopEM    AmountTopSource
	amountTopSina  AmountTopSource
	totalAmount    TotalMarketAmount
	cybWeights     CybWeightSource
	cybQuotes      CybQuoteSource
	realtimeSource RealtimeSource

	breakerMu        sync.Mutex
	breakerFails     int
	breakerOpenUntil time.Time

	now func() time.Time
}

// NewService 创建服务。
func NewService(st Store) *Service {
	return &Service{store: st, now: time.Now}
}

// WithSectorSources 注入东财与财联社的板块快照源。
func (s *Service) WithSectorSources(em, cls SectorSnapshotSource) *Service {
	s.sectorEM, s.sectorCLS = em, cls
	return s
}

// LatestTradingDate 返回最近一个「已收盘」的工作日（东八区）。
func LatestTradingDate(now time.Time) string {
	bj := now.In(timeutil.CN)
	if bj.Weekday() != time.Saturday && bj.Weekday() != time.Sunday &&
		(bj.Hour() > 15 || (bj.Hour() == 15 && bj.Minute() >= 20)) {
		return bj.Format(timeutil.DateLayout)
	}
	d := bj.AddDate(0, 0, -1)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d.Format(timeutil.DateLayout)
}

// EnsureSectorFlow 抓取最新交易日板块资金快照并入库（幂等）。
// 东财为空/失败时切换财联社（写入独立表）。
func (s *Service) EnsureSectorFlow(ctx context.Context) (map[string]any, error) {
	d := LatestTradingDate(s.now())

	if exists, err := s.store.SectorFlowExists(ctx, d, store.FlowEM); err == nil && exists {
		return map[string]any{"date": d, "status": "cached", "count": 0}, nil
	}
	if exists, err := s.store.SectorFlowExists(ctx, d, store.FlowCLS); err == nil && exists {
		return map[string]any{"date": d, "source": "cls", "status": "cached", "count": 0}, nil
	}

	if s.sectorEM != nil {
		rows, err := s.sectorEM(ctx)
		if err == nil && len(rows) > 0 {
			for _, r := range rows {
				r["date"] = d
			}
			n, err := s.store.SaveFlowRows(ctx, store.FlowEM, rows)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			if err := s.store.SetFetchMeta(ctx, d, "sector_flow"); err != nil {
				return nil, apperr.Internal(err)
			}
			return map[string]any{
				"date": d, "source": "em", "status": "ok", "count": n,
				"industry": countBiz(rows, "industry"), "concept": countBiz(rows, "concept"),
			}, nil
		}
	}

	if s.sectorCLS != nil {
		rows, err := s.sectorCLS(ctx)
		if err == nil && len(rows) > 0 {
			for _, r := range rows {
				r["date"] = d
			}
			n, err := s.store.SaveFlowRows(ctx, store.FlowCLS, rows)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			if err := s.store.SetFetchMeta(ctx, d, "sector_flow"); err != nil {
				return nil, apperr.Internal(err)
			}
			return map[string]any{
				"date": d, "source": "cls", "status": "ok", "count": n,
				"industry": countBiz(rows, "industry"), "concept": countBiz(rows, "concept"),
			}, nil
		}
	}
	return map[string]any{"date": d, "status": "empty", "count": 0, "reason": "unavailable"}, nil
}

func countBiz(rows []map[string]any, biz string) int {
	n := 0
	for _, r := range rows {
		if dbval.AsString(r["biz"]) == biz {
			n++
		}
	}
	return n
}

// SectorDates 返回东财与财联社快照日期的并集（升序）。
func (s *Service) SectorDates(ctx context.Context) ([]string, error) {
	em, err := s.store.SectorFlowDates(ctx, store.FlowEM)
	if err != nil {
		return nil, err
	}
	cls, err := s.store.SectorFlowDates(ctx, store.FlowCLS)
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{}, len(em)+len(cls))
	for _, d := range em {
		set[d] = struct{}{}
	}
	for _, d := range cls {
		set[d] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

// BoardRank 返回某交易日板块资金排行。
//
// win 为滚动交易日数：本地快照逐日求和优先；本地天数不足时，
// 5/10 日回退到东财 net_5d/net_10d（src=em）。当日只有财联社快照时
// 返回财联社排行（src=cls，仅 win=1 有口径）。
func (s *Service) BoardRank(ctx context.Context, date, biz string, win int) ([]map[string]any, error) {
	emDates, err := s.store.SectorFlowDates(ctx, store.FlowEM)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(emDates, date) {
		clsDates, err := s.store.SectorFlowDates(ctx, store.FlowCLS)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(clsDates, date) {
			return []map[string]any{}, nil
		}
		rows, err := s.store.SectorFlow(ctx, date, biz, store.FlowCLS)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			out = append(out, map[string]any{
				"code":       r["code"],
				"name":       r["name"],
				"pct":        r["pct"],
				"main_ratio": r["main_ratio"],
				"super_net":  r["super_net"],
				"big_net":    r["big_net"],
				"mid_net":    r["mid_net"],
				"small_net":  r["small_net"],
				"net_5d":     r["net_5d"],
				"net_10d":    r["net_10d"],
				"net_sum":    r["main_net"],
				"days":       1,
				"src":        "cls",
			})
		}
		sort.SliceStable(out, func(i, j int) bool {
			return dbval.OrZero(dbval.AsFloat(out[i]["net_sum"])) >
				dbval.OrZero(dbval.AsFloat(out[j]["net_sum"]))
		})
		return out, nil
	}

	idx := slices.Index(emDates, date)
	start := emDates[max(0, idx-(win-1))]
	window, err := s.store.SectorFlowWindow(ctx, biz, start, date, store.FlowEM)
	if err != nil {
		return nil, err
	}
	names, err := s.store.SectorCodes(ctx, biz, date, store.FlowEM)
	if err != nil {
		return nil, err
	}
	today, err := s.store.SectorFlow(ctx, date, biz, store.FlowEM)
	if err != nil {
		return nil, err
	}
	todayByCode := make(map[string]map[string]any, len(today))
	for _, r := range today {
		todayByCode[dbval.String(r, "code")] = r
	}

	type rollup struct {
		sum    float64
		days   int
		latest map[string]any
	}
	agg := make(map[string]*rollup)
	order := make([]string, 0)
	for _, r := range window {
		code := dbval.String(r, "code")
		a, ok := agg[code]
		if !ok {
			a = &rollup{latest: r}
			agg[code] = a
			order = append(order, code)
		}
		if v := dbval.Float(r, "main_net"); v != nil {
			a.sum += *v
			a.days++
		}
		if dbval.String(r, "date") > dbval.String(a.latest, "date") {
			a.latest = r
		}
	}

	out := make([]map[string]any, 0, len(order))
	for _, code := range order {
		a := agg[code]
		latest := a.latest
		detail := todayByCode[code]
		if detail == nil {
			detail = map[string]any{}
		}

		have := a.days
		var net *float64
		src := "local"
		switch {
		case have >= win:
			v := a.sum
			net = &v
		case win == 1:
			net = dbval.Float(latest, "main_net")
		default:
			if v := dbval.Float(latest, fmt.Sprintf("net_%dd", win)); v != nil {
				net = v
				src = "em"
			} else {
				v := a.sum
				net = &v
			}
		}

		name := dbval.String(detail, "name")
		if name == "" {
			name = dbval.String(latest, "name")
		}
		if name == "" {
			name = names[code]
		}
		if name == "" {
			name = code
		}

		out = append(out, map[string]any{
			"code":       code,
			"name":       name,
			"pct":        firstNonZero(detail["pct"], latest["pct"]),
			"main_ratio": detail["main_ratio"],
			"super_net":  detail["super_net"],
			"big_net":    detail["big_net"],
			"mid_net":    detail["mid_net"],
			"small_net":  detail["small_net"],
			"net_5d":     detail["net_5d"],
			"net_10d":    detail["net_10d"],
			"net_sum":    net,
			"days":       have,
			"src":        src,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return dbval.OrZero(dbval.AsFloat(out[i]["net_sum"])) >
			dbval.OrZero(dbval.AsFloat(out[j]["net_sum"]))
	})
	return out, nil
}

// BoardHistory 返回单个板块的逐日资金历史。
func (s *Service) BoardHistory(ctx context.Context, code, biz string, days int) (map[string]any, error) {
	rows, err := s.store.SectorHistory(ctx, biz, code, days, store.FlowEM)
	if err != nil {
		return nil, err
	}
	emDates, err := s.store.SectorFlowDates(ctx, store.FlowEM)
	if err != nil {
		return nil, err
	}
	clsDates, err := s.store.SectorFlowDates(ctx, store.FlowCLS)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 && strings.HasPrefix(code, "cls") {
		if rows, err = s.store.SectorHistory(ctx, biz, code, days, store.FlowCLS); err != nil {
			return nil, err
		}
	}

	name := code
	if len(emDates) > 0 {
		if codes, err := s.store.SectorCodes(ctx, biz, emDates[len(emDates)-1], store.FlowEM); err == nil {
			if n := codes[code]; n != "" {
				name = n
			}
		}
	}
	if name == code && len(clsDates) > 0 {
		if codes, err := s.store.SectorCodes(ctx, biz, clsDates[len(clsDates)-1], store.FlowCLS); err == nil {
			if n := codes[code]; n != "" {
				name = n
			}
		}
	}

	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{
			"date":       r["date"],
			"pct":        r["pct"],
			"main_net":   r["main_net"],
			"main_ratio": r["main_ratio"],
			"super_net":  r["super_net"],
			"big_net":    r["big_net"],
			"net_5d":     r["net_5d"],
			"net_10d":    r["net_10d"],
		})
	}
	return map[string]any{"code": code, "name": name, "rows": out}, nil
}

// RankDays 返回榜单有落库记录的日期（升序）。
func (s *Service) RankDays(ctx context.Context, board string) ([]string, error) {
	b, err := parseBoard(board)
	if err != nil {
		return nil, apperr.BadRequest(err.Error())
	}
	return s.store.FFRankDays(ctx, b)
}

// RankHistory 返回榜单历史：给 code 返回该票逐日记录，给 date 返回当天整榜。
//
// 与原实现的差异：未做行业补全（_fill_industry 需要外部网络）。
func (s *Service) RankHistory(ctx context.Context, board, code, date string, days int) (map[string]any, error) {
	b, err := parseBoard(board)
	if err != nil {
		return nil, apperr.BadRequest(err.Error())
	}
	if date != "" {
		rows, err := s.store.FFRankByDate(ctx, b, date)
		if err != nil {
			return nil, err
		}
		return map[string]any{"board": board, "date": date, "rows": rows}, nil
	}
	if code == "" {
		return map[string]any{
			"board": board,
			"code":  "",
			"rows":  []map[string]any{},
			"error": "需要 code 或 date",
		}, nil
	}
	if stockcode.IsExcludedCode(code) {
		return map[string]any{"board": board, "code": code, "rows": []map[string]any{}}, nil
	}
	rows, err := s.store.FFRankSeries(ctx, b, code, days)
	if err != nil {
		return nil, err
	}
	return map[string]any{"board": board, "code": code, "rows": rows}, nil
}

// filterFundflowStocks 过滤北交所/北证/新三板股票及含相关文本的行。
func filterFundflowStocks(rows []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		code := dbval.String(r, "code")
		if stockcode.IsExcludedCode(code) || stockcode.ContainsBeijingText(code) ||
			stockcode.ContainsBeijingText(dbval.String(r, "name")) ||
			stockcode.ContainsBeijingText(dbval.String(r, "stock_name")) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func parseBoard(board string) (store.RankBoard, error) {
	switch board {
	case "", "amount":
		return store.RankAmount, nil
	case "cyb":
		return store.RankCYB, nil
	default:
		return "", fmt.Errorf("board 只支持 amount/cyb")
	}
}

// firstNonZero 复刻 Python 的 `a or b`：0/空值回退到 b。
func firstNonZero(a, b any) any {
	if f := dbval.AsFloat(a); f != nil && *f != 0 {
		return a
	}
	return b
}

// ImportHistory 导入外部补全的板块资金快照（按 (date,biz,code) 幂等 upsert）。
func (s *Service) ImportHistory(ctx context.Context, rows []map[string]any) (map[string]any, error) {
	if len(rows) == 0 {
		return nil, apperr.BadRequest("需要 rows 数组")
	}
	if len(rows) > 1_500_000 {
		return nil, apperr.BadRequest("数据行数超限")
	}

	cleaned := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		date := normalizeFlowDate(r["date"])
		if date == "" {
			continue
		}
		if dbval.AsString(r["code"]) == "" || dbval.AsString(r["biz"]) == "" {
			continue
		}
		r["date"] = date
		cleaned = append(cleaned, r)
	}

	n, err := s.store.SaveSectorFlow(ctx, cleaned)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"ok": true, "imported": n, "dropped": len(rows) - len(cleaned)}, nil
}

// normalizeFlowDate 接受 YYYYMMDD 或 YYYY-MM-DD[THH:MM:SS]。
func normalizeFlowDate(v any) string {
	raw := strings.TrimSpace(dbval.AsString(v))
	if len(raw) == 8 && isDigitsStr(raw) {
		return raw
	}
	if len(raw) >= 10 && raw[4] == '-' && raw[7] == '-' {
		cand := raw[:4] + raw[5:7] + raw[8:10]
		if isDigitsStr(cand) {
			return cand
		}
	}
	return ""
}

func isDigitsStr(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// AmountTopSource 抓取全市场成交额榜。
type AmountTopSource func(ctx context.Context, limit int) ([]map[string]any, error)

// TotalMarketAmount 返回两市成交额合计（元）。
type TotalMarketAmount func(ctx context.Context) (float64, error)

// WithAmountTopSources 注入成交额榜数据源与两市成交额分母。
func (s *Service) WithAmountTopSources(em, sina AmountTopSource, total TotalMarketAmount) *Service {
	s.amountTopEM, s.amountTopSina, s.totalAmount = em, sina, total
	return s
}

// MarketAmountTop 返回全市场成交额 TOP N：东财 → 新浪 → 本地快照。
func (s *Service) MarketAmountTop(ctx context.Context, limit int) (map[string]any, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 50 {
		limit = 50
	}

	rows := []map[string]any{}
	source := "eastmoney"
	if s.amountTopEM != nil {
		got, err := s.amountTopEM(ctx, limit)
		if err != nil {
			slog.Default().Warn("成交额榜: 东财数据源失败，降级新浪", "error", err)
		} else {
			rows = filterFundflowStocks(got)
		}
	}
	if len(rows) == 0 {
		source = "sina"
		if s.amountTopSina != nil {
			got, err := s.amountTopSina(ctx, limit)
			if err != nil {
				slog.Default().Warn("成交额榜: 新浪数据源失败，降级本地快照", "error", err)
			} else {
				rows = filterFundflowStocks(got)
			}
		}
	}

	dateHint := ""
	if len(rows) == 0 {
		source = "snapshot"
		dates, err := s.store.SnapshotDates(ctx)
		if err != nil {
			slog.Default().Warn("成交额榜: 读取快照日期失败", "error", err)
		}
		if len(dates) > 0 {
			last := dates[len(dates)-1]
			dateHint = last
			snap, err := s.store.MarketSnapshot(ctx, last)
			if err != nil {
				slog.Default().Warn("成交额榜: 读取本地快照失败", "date", last, "error", err)
			}
			filtered := make([]map[string]any, 0, len(snap))
			for _, r := range filterFundflowStocks(snap) {
				if dbval.AsFloat(r["amount"]) != nil {
					filtered = append(filtered, r)
				}
			}
			sort.SliceStable(filtered, func(i, j int) bool {
				return dbval.OrZero(dbval.AsFloat(filtered[i]["amount"])) >
					dbval.OrZero(dbval.AsFloat(filtered[j]["amount"]))
			})
			if len(filtered) > limit {
				filtered = filtered[:limit]
			}
			rows = filtered
		}
	}

	status := marketclock.Status(s.now())
	if len(rows) == 0 {
		d, closed := s.amountTopDataDate(ctx)
		if d != "" && closed {
			// 仅用于兜底日期展示；闭市日期来自交易日历，读取失败时已在内部回退。
			slog.Default().Debug("成交额榜: 使用交易日历兜底日期", "date", d)
		}
		return map[string]any{
			"rows": []map[string]any{}, "source": "none", "date": d,
			"prev_date": nil, "top_ratio": nil, "total_amount_yi": nil, "market_status": status,
		}, nil
	}

	for i, r := range rows {
		r["rank"] = i + 1
		if r["amount_yi"] == nil {
			if v := dbval.AsFloat(r["amount"]); v != nil {
				r["amount_yi"] = numutil.Round(*v/1e8, 2)
			} else {
				r["amount_yi"] = nil
			}
		}
		if r["rank_delta"] == nil {
			r["rank_delta"] = nil
		}
		if _, ok := r["is_new"]; !ok {
			r["is_new"] = false
		}
	}
	s.fillIndustry(ctx, rows)

	prevDate, dataDate := s.persistAmountTop(ctx, rows, dateHint, source != "snapshot")
	ratio, totalYi := s.amountTopRatio(ctx, rows)
	return map[string]any{
		"rows": rows, "top_ratio": ratio, "total_amount_yi": totalYi,
		"date": dataDate, "prev_date": nilIfEmpty(prevDate), "source": source,
		"market_status": status,
	}, nil
}

// amountTopDataDate 返回数据所属交易日与是否已收盘。
func (s *Service) amountTopDataDate(ctx context.Context) (string, bool) {
	bj := s.now().In(timeutil.CN)
	today := bj.Format(timeutil.DateLayout)
	hm := bj.Hour()*100 + bj.Minute()
	if hm >= 1520 && s.tradingOrUnknown(ctx, today) {
		return today, true
	}
	if prev, err := s.store.PrevTradingDay(ctx, today); err == nil && prev != "" {
		return prev, false
	}
	return LatestTradingDate(s.now()), false
}

func (s *Service) tradingOrUnknown(ctx context.Context, date string) bool {
	open, err := s.store.IsTradingDay(ctx, date)
	if err != nil || open == nil {
		return true
	}
	return *open
}

// persistAmountTop 计算日间名次变化，并在收盘后落库。
func (s *Service) persistAmountTop(ctx context.Context, rows []map[string]any, dateHint string, persist bool) (string, string) {
	rows = filterFundflowStocks(rows)
	dataDate, closed := s.amountTopDataDate(ctx)
	if dateHint != "" && dateHint != dataDate {
		dataDate, closed = dateHint, false
	}

	prevDate := ""
	prevMap := make(map[string]int)
	if pd, err := s.store.PrevFFAmountTopDate(ctx, dataDate); err == nil && pd != "" {
		prevDate = pd
		if list, err := s.store.FFAmountTop(ctx, pd); err == nil {
			for _, r := range list {
				if rank := dbval.Int(r, "rank"); rank != 0 {
					prevMap[dbval.String(r, "code")] = rank
				}
			}
		}
	}
	for _, r := range rows {
		code := dbval.String(r, "code")
		p, ok := prevMap[code]
		if !ok {
			r["rank_delta"] = nil
			r["is_new"] = len(prevMap) > 0
			continue
		}
		r["rank_delta"] = p - dbval.Int(r, "rank")
		r["is_new"] = false
	}
	if persist && closed && len(rows) > 0 {
		if _, err := s.store.SaveFFAmountTop(ctx, dataDate, rows); err != nil {
			slog.Default().Warn("成交额榜: 落库失败，仅本次响应可用", "date", dataDate, "error", err)
		}
	}
	return prevDate, dataDate
}

// amountTopRatio 计算 TOP N 占两市成交额比例。
func (s *Service) amountTopRatio(ctx context.Context, rows []map[string]any) (any, any) {
	if s.totalAmount == nil {
		return nil, nil
	}
	total, err := s.totalAmount(ctx)
	if err != nil || total <= 0 || len(rows) == 0 {
		return nil, nil
	}
	top := 0.0
	for _, r := range rows {
		top += dbval.OrZero(dbval.AsFloat(r["amount"]))
	}
	return numutil.Round(top/total*100, 2), numutil.Round(total/1e8, 2)
}

// fillIndustry 用持久行业表补全缺失行业。
func (s *Service) fillIndustry(ctx context.Context, rows []map[string]any) {
	miss := make([]string, 0)
	for _, r := range rows {
		ind := dbval.String(r, "industry")
		if code := dbval.String(r, "code"); code != "" && !stockcode.IsExcludedCode(code) && (ind == "" || ind == "-") {
			miss = append(miss, code)
		}
	}
	if len(miss) == 0 {
		return
	}
	known, err := s.store.IndustryMap(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		ind := dbval.String(r, "industry")
		if ind != "" && ind != "-" {
			continue
		}
		if hit := known[dbval.String(r, "code")]; hit != "" {
			r["industry"] = hit
		}
	}
}

func nilIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// CybQuote 是创业板权重榜所需的行情字段。
type CybQuote struct {
	Name                                 string
	Price, Pct, Amount, TotalMV, FloatMV *float64
}

// CybWeightSource 拉取指数成分权重。
type CybWeightSource func(ctx context.Context) ([]map[string]any, error)

// CybQuoteSource 批量获取行情。
type CybQuoteSource func(ctx context.Context, codes []string) (map[string]CybQuote, error)

// WithCybSources 注入创业板权重与行情源。
func (s *Service) WithCybSources(w CybWeightSource, q CybQuoteSource) *Service {
	s.cybWeights, s.cybQuotes = w, q
	return s
}

// CybWeightTop 返回创业板权重 TOP N（中证权重 + 行情 + 行业补全）。
func (s *Service) CybWeightTop(ctx context.Context, limit int, asof string) (map[string]any, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 20 {
		limit = 20
	}

	weights := make([]map[string]any, 0)
	source := "中证指数网"
	if s.cybWeights != nil {
		if got, err := s.cybWeights(ctx); err == nil {
			weights = got
		}
	}
	if len(weights) > limit {
		weights = weights[:limit]
	}
	codes := make([]string, 0, len(weights))
	for _, w := range weights {
		codes = append(codes, dbval.String(w, "code"))
	}
	quotes := map[string]CybQuote{}
	if s.cybQuotes != nil {
		if got, err := s.cybQuotes(ctx, codes); err == nil {
			quotes = got
		}
	}

	asofDate := asof
	if asofDate == "" && len(weights) > 0 {
		asofDate = dbval.String(weights[0], "date")
	}

	rows := make([]map[string]any, 0, len(weights))
	for _, w := range weights {
		code := dbval.String(w, "code")
		q := quotes[code]
		name := dbval.String(w, "name")
		if name == "" {
			name = q.Name
		}
		if name == "" {
			name = code
		}
		var amountYi any
		if q.Amount != nil {
			amountYi = numutil.Round(*q.Amount/1e8, 2)
		}
		rows = append(rows, map[string]any{
			"rank": len(rows) + 1, "code": code, "name": name,
			"industry": dbval.String(w, "industry"),
			"weight":   w["weight"], "weight_str": dbval.String(w, "weight_str"),
			"asof":  asofDate,
			"price": q.Price, "pct": q.Pct, "amount": q.Amount, "amount_yi": amountYi,
			"total_mv": q.TotalMV, "float_mv": q.FloatMV,
		})
	}
	s.fillIndustryOverwrite(ctx, rows)

	weightDate := strings.ReplaceAll(asofDate, "-", "")
	if len(weightDate) > 8 {
		weightDate = weightDate[:8]
	}
	if len(rows) > 0 && len(weightDate) == 8 {
		if _, err := s.store.SaveFFCybWeight(ctx, weightDate, rows); err != nil {
			slog.Default().Warn("创业板权重榜: 落库失败，仅本次响应可用", "date", weightDate, "error", err)
		}
	}
	return map[string]any{"rows": rows, "asof": asofDate, "source": source}, nil
}

// fillIndustryOverwrite 用持久行业表覆盖（中证一级行业粒度太粗）。
func (s *Service) fillIndustryOverwrite(ctx context.Context, rows []map[string]any) {
	known, err := s.store.IndustryMap(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if hit := known[dbval.String(r, "code")]; hit != "" {
			r["industry"] = hit
		}
	}
}

const (
	ffBreakerFails    = 3
	ffBreakerCooldown = 300 * time.Second
)

// RealtimeSource 返回大盘实时资金流分时的原始行。
type RealtimeSource func(ctx context.Context) ([]string, error)

// WithRealtimeSource 注入实时资金流数据源。
func (s *Service) WithRealtimeSource(f RealtimeSource) *Service {
	s.realtimeSource = f
	return s
}

// RealtimeFlow 返回大盘实时资金流分时（沪指+深指合并口径）。
func (s *Service) RealtimeFlow(ctx context.Context) (map[string]any, error) {
	if err := s.breakerAllow(); err != nil {
		return nil, err
	}
	if s.realtimeSource == nil {
		return nil, apperr.New(502, 502, "资金流数据源未配置")
	}
	lines, err := s.realtimeSource(ctx)
	if err != nil {
		s.breakerFailure()
		return nil, err
	}
	s.breakerSuccess()

	rows := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		parts := strings.Split(line, ",")
		if len(parts) < 6 {
			continue
		}
		rows = append(rows, map[string]any{
			"time": parts[0], "main": parseFloatAny(parts[1]),
			"small": parseFloatAny(parts[2]), "mid": parseFloatAny(parts[3]),
			"large": parseFloatAny(parts[4]), "super": parseFloatAny(parts[5]),
		})
	}
	date := ""
	if len(rows) > 0 {
		if ts, ok := rows[0]["time"].(string); ok && len(ts) >= 10 {
			date = strings.ReplaceAll(ts[:10], "-", "")
		}
	}
	return map[string]any{"date": date, "rows": rows}, nil
}

func parseFloatAny(s string) any {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return nil
	}
	return f
}

// breakerAllow 检查熔断；冷却期满后放行一次探测。
func (s *Service) breakerAllow() error {
	s.breakerMu.Lock()
	defer s.breakerMu.Unlock()
	now := s.now()
	if s.breakerOpenUntil.After(now) {
		return apperr.New(502, 502, "资金流熔断打开，冷却剩余 "+
			strconv.Itoa(int(s.breakerOpenUntil.Sub(now).Seconds()))+"s")
	}
	if !s.breakerOpenUntil.IsZero() {
		s.breakerFails = ffBreakerFails - 1
	}
	return nil
}

func (s *Service) breakerSuccess() {
	s.breakerMu.Lock()
	defer s.breakerMu.Unlock()
	s.breakerFails = 0
	s.breakerOpenUntil = time.Time{}
}

func (s *Service) breakerFailure() {
	s.breakerMu.Lock()
	defer s.breakerMu.Unlock()
	s.breakerFails++
	if s.breakerFails >= ffBreakerFails {
		s.breakerOpenUntil = s.now().Add(ffBreakerCooldown)
	}
}
