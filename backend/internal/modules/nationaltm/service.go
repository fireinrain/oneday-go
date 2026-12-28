// Package nationaltm 迁移「国家投资」模块。
//
// 已迁移：机构分组、盈亏状态、置信等级、最新分析日期（基础只读端点）。
// 未迁移：持仓分析引擎、同步/修复/历史追溯等 ETL 端点（见功能矩阵）。
package nationaltm

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// Group 是机构分组（含最新一期持仓数）。
type Group struct {
	Name     string   `json:"name"`
	Count    int      `json:"count"`
	Patterns []string `json:"patterns"`
}

// Level 是置信等级分布。
type Level struct {
	Level string `json:"level"`
	Count int    `json:"count"`
}

// tagGroups 顺序与原实现一致。
var tagGroups = []Group{
	{Name: "👑 国家队核心", Patterns: []string{"*中央汇金*", "*证券金融*", "*梧桐树*"}},
	{Name: "🛡️ 社保大军", Patterns: []string{"全国社保基金*"}},
	{Name: "👴 养老金战队", Patterns: []string{"基本养老保险基金*"}},
	{Name: "📈 产业孵化与战略投资", Patterns: []string{"国新投资*", "国家集成电路*"}},
}

// Service 是国家投资业务逻辑。
type Service struct {
	store        Store
	now          func() time.Time
	fetchHolders HolderFetcher
	fetchKlines  KlineBarFetcher
	fetchQuotes  SpotFetcher
}

// NewService 创建服务。
func NewService(st Store) *Service { return &Service{store: st, now: time.Now} }

// Groups 返回机构分组列表（首项为全部）。
func (s *Service) Groups(ctx context.Context) ([]Group, error) {
	total, err := s.store.NTLatestPositionCount(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	out := make([]Group, 0, len(tagGroups)+1)
	out = append(out, Group{Name: "(全部)", Count: total, Patterns: []string{}})
	for _, g := range tagGroups {
		n, err := s.store.NTCountByHolderPatterns(ctx, g.Patterns)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		out = append(out, Group{Name: g.Name, Count: n, Patterns: g.Patterns})
	}
	return out, nil
}

// Statuses 返回最新一期盈亏状态。
func (s *Service) Statuses(ctx context.Context) ([]string, error) {
	rows, err := s.store.NTStatuses(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return rows, nil
}

// ConfidenceLevels 返回 A/B/C/D 四档分布（缺失补 0）。
func (s *Service) ConfidenceLevels(ctx context.Context) ([]Level, error) {
	counts, err := s.store.NTConfidenceCounts(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	order := []string{"A", "B", "C", "D"}
	out := make([]Level, 0, len(order))
	for _, lv := range order {
		out = append(out, Level{Level: lv, Count: counts[lv]})
	}
	return out, nil
}

// LatestDate 返回最新分析日期（update_time 最大值）。
func (s *Service) LatestDate(ctx context.Context) (string, error) {
	v, err := s.store.NTLatestUpdate(ctx)
	if err != nil {
		return "", apperr.Internal(err)
	}
	return v, nil
}

// Rank 返回机构排行榜；查询失败时与原实现一样返回空列表。
func (s *Service) Rank(ctx context.Context, limit int, sortBy string) ([]map[string]any, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 30 {
		limit = 30
	}
	rows, err := s.store.NTHolderRank(ctx, limit, sortBy)
	if err != nil {
		return []map[string]any{}, nil
	}
	return rows, nil
}

// StockDetail 返回单股详情；查询失败时返回带 error 字段的空结构。
func (s *Service) StockDetail(ctx context.Context, tsCode string) map[string]any {
	if stockcode.IsExcludedCode(tsCode) {
		return map[string]any{
			"positions": []map[string]any{}, "fundamentals": map[string]any{},
			"klines": []map[string]any{}, "history_costs": []map[string]any{},
			"error": "已按规则排除北交所/北证/新三板股票",
		}
	}
	start := s.now().In(timeutil.CN).AddDate(-3, 0, 0).Format(timeutil.DateLayout)
	data, err := s.store.NTStockDetail(ctx, tsCode, start)
	if err != nil {
		slog.Default().Error("国家队个股详情读取失败", "ts_code", tsCode, "error", err)
		return map[string]any{
			"positions": []map[string]any{}, "fundamentals": map[string]any{},
			"klines": []map[string]any{}, "history_costs": []map[string]any{},
			"error": "个股详情读取失败，请稍后重试",
		}
	}
	return data
}

// HistoryCosts 返回历史成本档案；失败返回空列表。
func (s *Service) HistoryCosts(ctx context.Context, tsCode string) []map[string]any {
	if stockcode.IsExcludedCode(tsCode) {
		return []map[string]any{}
	}
	rows, err := s.store.NTHistoryCosts(ctx, tsCode)
	if err != nil {
		return []map[string]any{}
	}
	return rows
}

// PositionHistory 返回单股单机构历史持仓；失败返回空列表。
func (s *Service) PositionHistory(ctx context.Context, tsCode, holder string) []map[string]any {
	if stockcode.IsExcludedCode(tsCode) {
		return []map[string]any{}
	}
	rows, err := s.store.NTPositionHistory(ctx, tsCode, holder)
	if err != nil {
		return []map[string]any{}
	}
	return rows
}

// Overview 返回持仓概览；查询失败时与原实现一样返回空概览。
func (s *Service) Overview(ctx context.Context, group, statusCSV, confidenceCSV, holder string) map[string]any {
	status := splitCSV(statusCSV)
	confidence := splitCSV(confidenceCSV)
	var patterns []string
	if holder == "" && group != "" && group != "(全部)" {
		patterns = patternsOf(group)
	}

	agg, err := s.store.NTOverviewAggregate(ctx, holder, patterns, status, confidence)
	if err != nil {
		return emptyOverview("未知")
	}
	totalCost := 0.0
	if agg.TotalCost.Valid {
		totalCost = agg.TotalCost.Float64
	}
	totalVal := 0.0
	if agg.TotalPosition.Valid {
		totalVal = agg.TotalPosition.Float64
	}
	floatPnl := totalVal - totalCost
	positionYield := 0.0
	if totalCost > 0 {
		positionYield = floatPnl / totalCost * 100
	}
	avgRate := 0.0
	if agg.AvgProfitRate.Valid {
		avgRate = agg.AvgProfitRate.Float64
	}
	return map[string]any{
		"total_holdings":    agg.TotalHoldings,
		"profit_count":      agg.ProfitCount,
		"loss_count":        agg.LossCount,
		"avg_profit_rate":   numutil.Round(avgRate*100, 2),
		"position_yield":    numutil.Round(positionYield, 2),
		"total_profit_yi":   numutil.Round(floatPnl/1e8, 2),
		"total_position_yi": numutil.Round(totalVal/1e8, 2),
		"total_cost_yi":     numutil.Round(totalCost/1e8, 2),
		"update_time":       s.now().In(timeutil.CN).Format("01月02日 15:04"),
	}
}

// Positions 返回持仓分页列表；查询失败时返回带 error 的空列表。
func (s *Service) Positions(ctx context.Context, group, statusCSV, search string,
	page, pageSize int, sortBy, sortDir, confidenceCSV, holder string) map[string]any {
	status := splitCSV(statusCSV)
	confidence := splitCSV(confidenceCSV)
	var patterns []string
	if holder == "" && group != "" && group != "(全部)" {
		patterns = patternsOf(group)
	}

	items, total, err := s.store.NTPositions(ctx, store.NTPositionFilter{
		Holder: holder, GroupPatterns: patterns, Status: status, Confidence: confidence,
		Search: search, Page: page, PageSize: pageSize, SortBy: sortBy, SortDir: sortDir,
	})
	if err != nil {
		slog.Default().Error("国家队持仓列表读取失败", "error", err)
		return map[string]any{
			"items":      []map[string]any{},
			"pagination": map[string]any{"page": page, "page_size": pageSize, "total": 0, "pages": 0},
			"error":      "持仓列表读取失败，请稍后重试",
		}
	}
	pages := 0
	if total > 0 {
		pages = (total + pageSize - 1) / pageSize
	}
	return map[string]any{
		"items": items,
		"pagination": map[string]any{
			"page": page, "page_size": pageSize, "total": total, "pages": pages,
		},
	}
}

func splitCSV(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func patternsOf(group string) []string {
	for _, g := range tagGroups {
		if g.Name == group {
			return g.Patterns
		}
	}
	return nil
}

func emptyOverview(updateTime string) map[string]any {
	return map[string]any{
		"total_holdings": 0, "profit_count": 0, "loss_count": 0,
		"avg_profit_rate": 0.0, "position_yield": 0.0,
		"total_profit_yi": 0.0, "total_position_yi": 0.0,
		"total_cost_yi": 0.0, "update_time": updateTime,
	}
}

// HolderPortfolio 返回单个机构的持仓组合（市值分布 / 重仓 TOP5 用）。
func (s *Service) HolderPortfolio(ctx context.Context, holder, statusCSV, confidenceCSV string) map[string]any {
	rows, err := s.store.NTHolderPortfolioRows(ctx, holder, splitCSV(statusCSV), splitCSV(confidenceCSV))
	empty := func(errMsg string) map[string]any {
		m := map[string]any{
			"holder": holder, "total_holdings": 0,
			"total_position_yi": 0.0, "total_cost_yi": 0.0,
			"total_profit_yi": 0.0, "position_yield": 0.0,
			"items": []map[string]any{},
		}
		if errMsg != "" {
			m["error"] = errMsg
		}
		return m
	}
	if err != nil {
		slog.Default().Error("国家队分组汇总读取失败", "error", err)
		return empty("分组汇总读取失败，请稍后重试")
	}

	items := make([]map[string]any, 0, len(rows))
	totalMV, totalCost, totalProfit := 0.0, 0.0, 0.0
	for _, r := range rows {
		mv := dbvalFloat(r["position_val"])
		profit := dbvalFloat(r["profit_val"])
		holdAmount := dbvalFloat(r["hold_amount"])
		estCost := dbvalFloat(r["est_cost"])
		totalMV += mv
		totalProfit += profit
		totalCost += holdAmount * 10000 * estCost
		items = append(items, map[string]any{
			"ts_code":           r["ts_code"],
			"name":              dbvalString(r["name"]),
			"holder_name":       r["holder_name"],
			"hold_amount":       holdAmount,
			"est_cost":          estCost,
			"curr_price":        dbvalFloat(r["curr_price"]),
			"profit_rate":       dbvalFloat(r["profit_rate"]),
			"status":            dbvalString(r["status"]),
			"position_value":    mv,
			"position_value_yi": numutil.Round(mv/1e8, 4),
			"profit_yi":         numutil.Round(profit/1e8, 4),
			"proportion":        0.0,
			"proportion_pct":    0.0,
		})
	}
	for _, it := range items {
		mv := it["position_value"].(float64)
		if totalMV > 0 {
			it["proportion"] = mv / totalMV
			it["proportion_pct"] = numutil.Round(mv/totalMV*100, 2)
		}
	}
	yield := 0.0
	if totalCost > 0 {
		yield = numutil.Round(totalProfit/totalCost*100, 2)
	}
	return map[string]any{
		"holder": holder, "total_holdings": len(items),
		"total_position_yi": numutil.Round(totalMV/1e8, 4),
		"total_cost_yi":     numutil.Round(totalCost/1e8, 4),
		"total_profit_yi":   numutil.Round(totalProfit/1e8, 4),
		"position_yield":    yield,
		"items":             items,
	}
}

// RepairStatus 返回历史成本修复状态。
func (s *Service) RepairStatus(ctx context.Context) map[string]any {
	total, withHistory, needFix, err := s.store.NTRepairStatus(ctx)
	if err != nil {
		return map[string]any{
			"total_holdings": 0, "with_history_cost": 0,
			"need_repair": 0, "repair_rate": 0.0,
		}
	}
	rate := 0.0
	if total > 0 {
		rate = numutil.Round(float64(withHistory)/float64(total)*100, 1)
	}
	return map[string]any{
		"total_holdings":    total,
		"with_history_cost": withHistory,
		"need_repair":       needFix,
		"repair_rate":       rate,
	}
}

// ReportMonitor 检查最新财报期/公告日是否为今天。
func (s *Service) ReportMonitor(ctx context.Context) map[string]any {
	today := s.now().In(timeutil.CN).Format(timeutil.DateLayout)
	latestEnd, latestAnn, err := s.store.NTShareholderReportDates(ctx)
	if err != nil {
		slog.Default().Error("国家队财报披露日期读取失败", "error", err)
		return map[string]any{
			"today": today, "latest_end_date": "", "latest_ann_date": "",
			"is_report_day": false, "stocks_today": []map[string]any{},
			"stock_count_today": 0, "error": "财报披露日期读取失败，请稍后重试",
		}
	}
	endStr := normalizeReportDate(latestEnd)
	annStr := normalizeReportDate(latestAnn)
	isReportDay := endStr == today || annStr == today

	stocks := make([]map[string]any, 0)
	if isReportDay {
		if endStr == today {
			rows, err := s.store.NTShareholderStocks(ctx, "end_date", endStr, 50)
			if err != nil {
				slog.Default().Warn("国家队: 读取最新报告期披露股失败", "date", endStr, "error", err)
			}
			for _, r := range rows {
				stocks = append(stocks, map[string]any{
					"ts_code": r["ts_code"], "name": dbvalString(r["name"]), "type": "end_date",
				})
			}
		}
		if annStr == today && annStr != endStr {
			rows, err := s.store.NTShareholderStocks(ctx, "ann_date", annStr, 50)
			if err != nil {
				slog.Default().Warn("国家队: 读取最新公告日披露股失败", "date", annStr, "error", err)
			}
			for _, r := range rows {
				stocks = append(stocks, map[string]any{
					"ts_code": r["ts_code"], "name": dbvalString(r["name"]), "type": "ann_date",
				})
			}
		}
	}
	count := len(stocks)
	if len(stocks) > 50 {
		stocks = stocks[:50]
	}
	return map[string]any{
		"today": today, "latest_end_date": endStr, "latest_ann_date": annStr,
		"is_report_day": isReportDay, "stocks_today": stocks, "stock_count_today": count,
	}
}

func normalizeReportDate(raw string) string {
	if raw == "" {
		return ""
	}
	out := strings.ReplaceAll(raw, "-", "")
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

func dbvalString(v any) string { return dbval.AsString(v) }
func dbvalFloat(v any) float64 { return dbval.OrZero(dbval.AsFloat(v)) }
