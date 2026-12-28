package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// NTLatestPositionCount 返回最新一期的持仓分析行数。
func (s *Store) NTLatestPositionCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM nt_positions_analysis WHERE is_latest = 1 AND `+notExcludedSQL("ts_code")).Scan(&n)
	return n, err
}

// NTCountByHolderPatterns 统计最新一期中股东名匹配任一模式的持仓数。
// 模式中的 * 会被去掉，等价于 Python 的 %pattern%。
func (s *Store) NTCountByHolderPatterns(ctx context.Context, patterns []string) (int, error) {
	if len(patterns) == 0 {
		return 0, nil
	}
	conds := make([]string, 0, len(patterns))
	args := make([]any, 0, len(patterns))
	for _, p := range patterns {
		conds = append(conds, s.Dialect().ILike("holder_name", "?"))
		args = append(args, "%"+strings.ReplaceAll(p, "*", "")+"%")
	}
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM nt_positions_analysis WHERE is_latest = 1 AND `+notExcludedSQL("ts_code")+` AND (`+
			strings.Join(conds, " OR ")+`)`, args...).Scan(&n)
	return n, err
}

// NTStatuses 返回最新一期的盈亏状态（去重升序）。
func (s *Store) NTStatuses(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT DISTINCT status FROM nt_positions_analysis
		 WHERE is_latest = 1 AND status IS NOT NULL AND `+notExcludedSQL("ts_code")+` ORDER BY status`)
}

// NTConfidenceCounts 返回最新一期各置信等级的行数。
func (s *Store) NTConfidenceCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT confidence, COUNT(*) FROM nt_positions_analysis
		 WHERE is_latest = 1 AND `+notExcludedSQL("ts_code")+` GROUP BY confidence`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int)
	for rows.Next() {
		var (
			level *string
			n     int
		)
		if err := rows.Scan(&level, &n); err != nil {
			return nil, err
		}
		if level != nil {
			out[*level] = n
		}
	}
	return out, rows.Err()
}

// NTLatestUpdate 返回分析表最大的 update_time（无数据为空串）。
func (s *Store) NTLatestUpdate(ctx context.Context) (string, error) {
	var v sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT MAX(update_time) FROM nt_positions_analysis WHERE `+notExcludedSQL("ts_code")).Scan(&v); err != nil {
		return "", err
	}
	if !v.Valid {
		return "", nil
	}
	return v.String, nil
}

var ntRankSortColumns = map[string]bool{"total_profit": true, "avg_profit_pct": true}

// NTHolderRank 返回机构排行榜。
func (s *Store) NTHolderRank(ctx context.Context, limit int, sortBy string) ([]map[string]any, error) {
	if !ntRankSortColumns[sortBy] {
		sortBy = "total_profit"
	}
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT holder_name,
		       COUNT(*) AS holding_count,
		       SUM(CASE WHEN profit_rate > 0 THEN 1 ELSE 0 END) AS win_count,
		       SUM(CASE WHEN profit_rate <= 0 THEN 1 ELSE 0 END) AS loss_count,
		       AVG(profit_rate) * 100 AS avg_profit_pct,
		       SUM(hold_amount * 10000 * est_cost) AS total_cost,
		       SUM(hold_amount * 10000 * curr_price) AS total_val,
		       SUM(hold_amount * 10000 * (curr_price - est_cost)) AS total_profit
		FROM nt_positions_analysis
		WHERE is_latest = 1 AND est_cost > 0 AND curr_price > 0 AND `+notExcludedSQL("ts_code")+`
		GROUP BY holder_name
		HAVING SUM(hold_amount * 10000 * est_cost) > 0
		ORDER BY `+sortBy+` DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// NTStockDetail 返回单股详情（持仓 + 基本面 + 近三年 K 线 + 历史成本）。
func (s *Store) NTStockDetail(ctx context.Context, tsCode string, klineStart string) (map[string]any, error) {
	out := map[string]any{"positions": []map[string]any{}, "fundamentals": map[string]any{},
		"klines": []map[string]any{}, "history_costs": []map[string]any{}}
	if stockcode.IsExcludedCode(tsCode) {
		return out, nil
	}

	pos, err := s.queryMaps(ctx,
		`SELECT a.*, b.name FROM nt_positions_analysis a
		 LEFT JOIN nt_stock_basic b ON a.ts_code = b.ts_code
		 WHERE a.ts_code = ? AND a.is_latest = 1
		 ORDER BY a.holder_name`, tsCode)
	if err != nil {
		return out, err
	}
	out["positions"] = pos

	fund, err := s.oneRow(ctx, `SELECT * FROM nt_stock_fundamentals WHERE ts_code = ?`, tsCode)
	if err != nil {
		return out, err
	}
	if fund != nil {
		out["fundamentals"] = fund
	}

	klines, err := s.queryMaps(ctx,
		`SELECT trade_date, open, high, low, close, volume, amount
		 FROM nt_market_data WHERE ts_code = ? AND trade_date >= ?
		 ORDER BY trade_date`, tsCode, klineStart)
	if err != nil {
		return out, err
	}
	out["klines"] = klines

	costs, err := s.NTHistoryCosts(ctx, tsCode)
	if err != nil {
		return out, err
	}
	out["history_costs"] = costs
	return out, nil
}

// NTHistoryCosts 返回某股票的历史成本档案。
func (s *Store) NTHistoryCosts(ctx context.Context, tsCode string) ([]map[string]any, error) {
	if stockcode.IsExcludedCode(tsCode) {
		return []map[string]any{}, nil
	}
	return s.queryMaps(ctx,
		`SELECT ts_code, holder_name, hist_cost, total_invest,
		        total_shares, first_buy_date, basis_date, calc_version, calc_date
		 FROM nt_history_cost WHERE ts_code = ? ORDER BY holder_name`, tsCode)
}

// NTPositionHistory 返回单股单机构的历史持仓。
func (s *Store) NTPositionHistory(ctx context.Context, tsCode, holder string) ([]map[string]any, error) {
	if stockcode.IsExcludedCode(tsCode) {
		return []map[string]any{}, nil
	}
	return s.queryMaps(ctx,
		`SELECT * FROM nt_positions_analysis
		 WHERE ts_code = ? AND holder_name = ? ORDER BY period_end ASC`, tsCode, holder)
}

func (s *Store) queryMaps(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	list = filterExcludedStockRows(list, "ts_code")
	return filterExcludedStockRows(list, "code"), nil
}

// NTOverviewAgg 是概览聚合的原始结果。
type NTOverviewAgg struct {
	TotalHoldings int64
	ProfitCount   int64
	LossCount     int64
	AvgProfitRate sql.NullFloat64
	TotalCost     sql.NullFloat64
	TotalPosition sql.NullFloat64
}

// NTOverviewAggregate 执行概览聚合。
// holder 优先；groupPatterns 仅在 holder 为空时生效。
func (s *Store) NTOverviewAggregate(ctx context.Context, holder string, groupPatterns, status, confidence []string) (NTOverviewAgg, error) {
	query := `SELECT COUNT(*),
		SUM(CASE WHEN profit_rate > 0 THEN 1 ELSE 0 END),
		SUM(CASE WHEN profit_rate <= 0 THEN 1 ELSE 0 END),
		AVG(profit_rate),
		SUM(hold_amount * 10000 * est_cost),
		SUM(hold_amount * 10000 * curr_price)
		FROM nt_positions_analysis WHERE is_latest = 1 AND ` + notExcludedSQL("ts_code")
	args := make([]any, 0, 8)

	if holder != "" {
		query += " AND holder_name = ?"
		args = append(args, holder)
	} else if len(groupPatterns) > 0 {
		parts := make([]string, 0, len(groupPatterns))
		for _, p := range groupPatterns {
			parts = append(parts, s.Dialect().ILike("holder_name", "?"))
			args = append(args, "%"+strings.ReplaceAll(p, "*", "")+"%")
		}
		query += " AND (" + strings.Join(parts, " OR ") + ")"
	}
	if len(status) > 0 {
		query += " AND status IN (" + placeholders(len(status)) + ")"
		for _, v := range status {
			args = append(args, v)
		}
	}
	if len(confidence) > 0 {
		query += " AND confidence IN (" + placeholders(len(confidence)) + ")"
		for _, v := range confidence {
			args = append(args, v)
		}
	}

	var agg NTOverviewAgg
	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&agg.TotalHoldings, &agg.ProfitCount, &agg.LossCount,
		&agg.AvgProfitRate, &agg.TotalCost, &agg.TotalPosition)
	return agg, err
}

// NTPositionFilter 是持仓列表筛选。
type NTPositionFilter struct {
	Holder        string
	GroupPatterns []string
	Status        []string
	Confidence    []string
	Search        string
	Page          int
	PageSize      int
	SortBy        string
	SortDir       string
}

var ntPositionSortColumns = map[string]bool{
	"profit_rate": true, "hold_amount": true, "est_cost": true, "curr_price": true,
	"period_end": true, "holder_name": true, "ts_code": true, "status": true,
	"ann_date": true, "first_buy_date": true,
}

// NTPositions 返回持仓列表（分页 + 筛选 + 排序 + 持仓权重）。
func (s *Store) NTPositions(ctx context.Context, f NTPositionFilter) ([]map[string]any, int, error) {
	base := `SELECT a.ts_code, b.name, a.holder_name, a.period_end,
		a.hold_amount, a.est_cost, a.est_cost_opt, a.est_cost_con,
		a.curr_price, a.profit_rate, a.profit_rate_opt, a.profit_rate_con,
		a.status, a.cost_source, a.confidence,
		a.first_buy_date, a.change_analysis, a.update_time,
		(SELECT MAX(s.ann_date) FROM nt_shareholders s
		 WHERE s.ts_code = a.ts_code AND s.holder_name = a.holder_name AND s.end_date = a.period_end
		) AS ann_date
	FROM nt_positions_analysis a
	LEFT JOIN nt_stock_basic b ON a.ts_code = b.ts_code
	WHERE a.is_latest = 1 AND ` + notExcludedSQL("a.ts_code")
	args := make([]any, 0, 10)

	if f.Holder != "" {
		base += " AND a.holder_name = ?"
		args = append(args, f.Holder)
	} else if len(f.GroupPatterns) > 0 {
		parts := make([]string, 0, len(f.GroupPatterns))
		for _, p := range f.GroupPatterns {
			parts = append(parts, s.Dialect().ILike("a.holder_name", "?"))
			args = append(args, "%"+strings.ReplaceAll(p, "*", "")+"%")
		}
		base += " AND (" + strings.Join(parts, " OR ") + ")"
	}
	if len(f.Status) > 0 {
		base += " AND a.status IN (" + placeholders(len(f.Status)) + ")"
		for _, v := range f.Status {
			args = append(args, v)
		}
	}
	if len(f.Confidence) > 0 {
		base += " AND a.confidence IN (" + placeholders(len(f.Confidence)) + ")"
		for _, v := range f.Confidence {
			args = append(args, v)
		}
	}
	if f.Search != "" {
		base += " AND (" + s.Dialect().ILike("a.ts_code", "?") + " OR " + s.Dialect().ILike("b.name", "?") + ")"
		like := "%" + f.Search + "%"
		args = append(args, like, like)
	}

	sortBy := f.SortBy
	if !ntPositionSortColumns[sortBy] {
		sortBy = "profit_rate"
	}
	dir := "DESC"
	if strings.EqualFold(f.SortDir, "asc") {
		dir = "ASC"
	}
	orderCol := "a." + sortBy
	if sortBy == "ann_date" {
		orderCol = "ann_date"
	}
	base += " ORDER BY " + orderCol + " " + dir + ", a.ts_code"

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (`+base+`) sub`, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	page, pageSize := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 50
	}
	queryArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	rows, err := s.db.QueryContext(ctx, base+" LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := scanRows(rows)
	if err != nil {
		return nil, 0, err
	}

	// 持仓权重 = 该持仓市值 / 该机构全部最新持仓市值。
	if len(items) > 0 {
		holderSet := make(map[string]bool)
		holders := make([]string, 0)
		for _, r := range items {
			h := dbvalString(r["holder_name"])
			if h != "" && !holderSet[h] {
				holderSet[h] = true
				holders = append(holders, h)
			}
		}
		if len(holders) > 0 {
			hArgs := make([]any, 0, len(holders))
			for _, h := range holders {
				hArgs = append(hArgs, h)
			}
			hRows, err := s.db.QueryContext(ctx,
				`SELECT holder_name, SUM(hold_amount * 10000 * curr_price) AS total_mv
				 FROM nt_positions_analysis WHERE is_latest = 1 AND `+notExcludedSQL("ts_code")+`
				 AND holder_name IN (`+placeholders(len(holders))+`) GROUP BY holder_name`, hArgs...)
			if err != nil {
				return nil, 0, err
			}
			totals := make(map[string]float64)
			for hRows.Next() {
				var name string
				var mv sql.NullFloat64
				if err := hRows.Scan(&name, &mv); err != nil {
					hRows.Close()
					return nil, 0, err
				}
				totals[name] = mv.Float64
			}
			if err := hRows.Err(); err != nil {
				hRows.Close()
				return nil, 0, err
			}
			hRows.Close()
			for _, r := range items {
				mv := dbvalFloat(r["hold_amount"]) * 10000 * dbvalFloat(r["curr_price"])
				denom := totals[dbvalString(r["holder_name"])]
				if denom > 0 {
					r["hold_weight"] = mv / denom
				} else {
					r["hold_weight"] = 0.0
				}
			}
		}
	}
	return items, total, nil
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func dbvalFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	default:
		return 0
	}
}

// NTHolderPortfolioRows 返回某机构最新持仓的明细（含市值与浮盈）。
func (s *Store) NTHolderPortfolioRows(ctx context.Context, holder string, status, confidence []string) ([]map[string]any, error) {
	query := `SELECT a.ts_code, b.name, a.holder_name, a.period_end,
		a.hold_amount, a.est_cost, a.curr_price, a.profit_rate, a.status,
		(a.hold_amount * 10000 * a.curr_price) AS position_val,
		(a.hold_amount * 10000 * (a.curr_price - a.est_cost)) AS profit_val
		FROM nt_positions_analysis a
		LEFT JOIN nt_stock_basic b ON a.ts_code = b.ts_code
		WHERE a.is_latest = 1 AND a.holder_name = ?`
	args := []any{holder}
	if len(status) > 0 {
		query += " AND a.status IN (" + placeholders(len(status)) + ")"
		for _, v := range status {
			args = append(args, v)
		}
	}
	if len(confidence) > 0 {
		query += " AND a.confidence IN (" + placeholders(len(confidence)) + ")"
		for _, v := range confidence {
			args = append(args, v)
		}
	}
	query += " ORDER BY position_val DESC"
	return s.queryMaps(ctx, query, args...)
}

// NTRepairStatus 返回修复状态统计。
func (s *Store) NTRepairStatus(ctx context.Context) (total, withHistory, needFix int, err error) {
	if err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT ts_code) FROM nt_positions_analysis WHERE is_latest = 1 AND `+notExcludedSQL("ts_code")).Scan(&total); err != nil {
		return
	}
	if err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT ts_code) FROM nt_history_cost WHERE `+notExcludedSQL("ts_code")).Scan(&withHistory); err != nil {
		return
	}
	err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT ts_code) FROM nt_positions_analysis
		 WHERE is_latest = 1 AND cost_source LIKE '%近期估算%' AND `+notExcludedSQL("ts_code")).Scan(&needFix)
	return
}

// NTShareholderReportDates 返回最新财报期与公告日。
func (s *Store) NTShareholderReportDates(ctx context.Context) (latestEnd, latestAnn string, err error) {
	var end, ann sql.NullString
	if err = s.db.QueryRowContext(ctx, `SELECT MAX(end_date), MAX(ann_date) FROM nt_shareholders WHERE `+notExcludedSQL("ts_code")).Scan(&end, &ann); err != nil {
		return
	}
	if end.Valid {
		latestEnd = end.String
	}
	if ann.Valid {
		latestAnn = ann.String
	}
	return
}

// NTShareholderStocks 返回某报告期/公告日涉及的股票（去重，最多 limit）。
// column 只能是 end_date 或 ann_date。
func (s *Store) NTShareholderStocks(ctx context.Context, column, date string, limit int) ([]map[string]any, error) {
	if column != "end_date" && column != "ann_date" {
		return nil, fmt.Errorf("非法列 %q", column)
	}
	return s.queryMaps(ctx,
		`SELECT DISTINCT s.ts_code, b.name FROM nt_shareholders s
		 LEFT JOIN nt_stock_basic b ON s.ts_code = b.ts_code
		 WHERE s.`+column+` = ? AND `+notExcludedSQL("s.ts_code")+` LIMIT ?`, date, limit)
}

// NTLatestPrices 返回每只股票最新收盘价。
func (s *Store) NTLatestPrices(ctx context.Context) (map[string]float64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t1.ts_code, t1.close FROM nt_market_data t1
		INNER JOIN (
			SELECT ts_code, MAX(trade_date) AS max_date FROM nt_market_data
			WHERE `+notExcludedSQL("ts_code")+` GROUP BY ts_code
		) t2 ON t1.ts_code = t2.ts_code AND t1.trade_date = t2.max_date
		WHERE `+notExcludedSQL("t1.ts_code"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]float64)
	for rows.Next() {
		var code string
		var closePx sql.NullFloat64
		if err := rows.Scan(&code, &closePx); err != nil {
			return nil, err
		}
		if stockcode.IsExcludedCode(code) {
			continue
		}
		if closePx.Valid {
			out[code] = closePx.Float64
		}
	}
	return out, rows.Err()
}

// NTLatestDates 返回每只股票最新日线的交易日。
func (s *Store) NTLatestDates(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT ts_code, MAX(trade_date) FROM nt_market_data WHERE `+notExcludedSQL("ts_code")+` GROUP BY ts_code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var code string
		var d sql.NullString
		if err := rows.Scan(&code, &d); err != nil {
			return nil, err
		}
		if stockcode.IsExcludedCode(code) {
			continue
		}
		if d.Valid {
			out[code] = d.String
		}
	}
	return out, rows.Err()
}

// NTMarketRowsRange 返回某票指定日期区间日线（trade_date, amount, volume，按日期升序）。
func (s *Store) NTMarketRowsRange(ctx context.Context, tsCode, start, end string) ([]map[string]any, error) {
	if stockcode.IsExcludedCode(tsCode) {
		return []map[string]any{}, nil
	}
	return s.queryMaps(ctx,
		`SELECT trade_date, amount, volume FROM nt_market_data
		 WHERE ts_code = ? AND trade_date >= ? AND trade_date <= ? ORDER BY trade_date`,
		tsCode, start, end)
}

// NTHistoryCostRows 返回全部历史成本档案。
func (s *Store) NTHistoryCostRows(ctx context.Context) ([]map[string]any, error) {
	return s.queryMaps(ctx,
		`SELECT ts_code, holder_name, hist_cost, total_invest, total_shares,
		        first_buy_date, basis_date, calc_version, calc_date
		 FROM nt_history_cost`)
}

// NTShareholdersWithName 返回全部股东记录（附股票名称，按代码/机构/报告期排序）。
func (s *Store) NTShareholdersWithName(ctx context.Context) ([]map[string]any, error) {
	return s.queryMaps(ctx, `
		SELECT s.*, b.name FROM nt_shareholders s
		LEFT JOIN nt_stock_basic b ON s.ts_code = b.ts_code
		WHERE `+notExcludedSQL("s.ts_code")+`
		ORDER BY s.ts_code, s.holder_name, s.end_date`)
}

// UpsertNTStockBasic 写入股票基础信息。
func (s *Store) UpsertNTStockBasic(ctx context.Context, code, name string) error {
	if stockcode.IsExcludedCode(code) {
		return nil
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO nt_stock_basic(ts_code, name) VALUES(?, ?) `+
			s.Dialect().UpsertSuffix([]string{"ts_code"}, []string{"name"}), code, name)
	return err
}

// UpsertNTStockBasics 批量写入股票基础信息（ts_code 冲突时更新名称）。
func (s *Store) UpsertNTStockBasics(ctx context.Context, rows []map[string]any) error {
	if len(rows) == 0 {
		return nil
	}
	allowed := map[string]bool{"ts_code": true, "name": true}
	rows = filterExcludedStockRows(rows, "ts_code")
	if len(rows) == 0 {
		return nil
	}
	return s.upsertGrouped(ctx, "nt_stock_basic", []string{"ts_code"}, allowed, rows)
}

// NTVWAP 返回指定区间的成交额与成交量合计。
func (s *Store) NTVWAP(ctx context.Context, tsCode, start, end string) (amount, volume sql.NullFloat64, err error) {
	if stockcode.IsExcludedCode(tsCode) {
		return amount, volume, nil
	}
	err = s.db.QueryRowContext(ctx,
		`SELECT SUM(amount), SUM(volume) FROM nt_market_data
		 WHERE ts_code = ? AND trade_date >= ? AND trade_date <= ?`,
		tsCode, start, end).Scan(&amount, &volume)
	return
}

// NTLatestPrice 返回某票最新收盘价（无数据为 0）。
func (s *Store) NTLatestPrice(ctx context.Context, tsCode string) (float64, error) {
	if stockcode.IsExcludedCode(tsCode) {
		return 0, nil
	}
	var closePx sql.NullFloat64
	err := s.db.QueryRowContext(ctx,
		`SELECT close FROM nt_market_data WHERE ts_code = ? ORDER BY trade_date DESC LIMIT 1`,
		tsCode).Scan(&closePx)
	if err != nil {
		if isNotFound(err) {
			return 0, nil
		}
		return 0, err
	}
	return closePx.Float64, nil
}

// NTFirstObsDate 返回首次被观察到的报告期。
func (s *Store) NTFirstObsDate(ctx context.Context, tsCode, holder string) (*string, error) {
	if stockcode.IsExcludedCode(tsCode) {
		return nil, nil
	}
	var v sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT MIN(end_date) FROM nt_shareholders WHERE ts_code = ? AND holder_name = ?`,
		tsCode, holder).Scan(&v)
	if err != nil {
		return nil, err
	}
	if !v.Valid {
		return nil, nil
	}
	return &v.String, nil
}

// NTHistoryCostOf 返回某机构在某票上的历史成本与首次买入日期。
func (s *Store) NTHistoryCostOf(ctx context.Context, tsCode, holder string) (float64, *string, error) {
	if stockcode.IsExcludedCode(tsCode) {
		return 0, nil, nil
	}
	var (
		cost sql.NullFloat64
		buy  sql.NullString
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT hist_cost, first_buy_date FROM nt_history_cost WHERE ts_code = ? AND holder_name = ?`,
		tsCode, holder).Scan(&cost, &buy)
	if err != nil {
		if isNotFound(err) {
			return 0, nil, nil
		}
		return 0, nil, err
	}
	var buyPtr *string
	if buy.Valid {
		buyPtr = &buy.String
	}
	return cost.Float64, buyPtr, nil
}

var ntPositionColumns = map[string]bool{
	"ts_code": true, "holder_name": true, "period_end": true, "hold_amount": true,
	"est_cost": true, "est_cost_opt": true, "est_cost_con": true, "cost_source": true,
	"confidence": true, "curr_price": true, "profit_rate": true, "profit_rate_opt": true,
	"profit_rate_con": true, "status": true, "first_buy_date": true,
	"change_analysis": true, "is_latest": true, "update_time": true,
}

// ReplaceNTPositions 在一个事务里清空并重写分析结果。
//
// 按「排序后的列集合」分组、每组多行 VALUES 批量插入：同一组复用同一条 SQL，
// 不再因 map 迭代顺序随机而每行生成不同 SQL 文本。
func (s *Store) ReplaceNTPositions(ctx context.Context, rows []map[string]any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTx(tx)
	if _, err := tx.ExecContext(ctx, `DELETE FROM nt_positions_analysis`); err != nil {
		return err
	}

	rows = filterExcludedStockRows(rows, "ts_code")
	groups := make(map[string][]map[string]any)
	keys := make([]string, 0)
	for _, r := range rows {
		cols := make([]string, 0, len(r))
		for k := range r {
			if ntPositionColumns[k] {
				cols = append(cols, k)
			}
		}
		sort.Strings(cols)
		key := strings.Join(cols, ",")
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], r)
	}

	const chunk = 200
	for _, key := range keys {
		if key == "" {
			continue
		}
		cols := strings.Split(key, ",")
		ph := "(" + placeholders(len(cols)) + ")"
		batch := groups[key]
		for start := 0; start < len(batch); start += chunk {
			end := minInt(start+chunk, len(batch))
			values := make([]string, 0, end-start)
			args := make([]any, 0, (end-start)*len(cols))
			for _, r := range batch[start:end] {
				values = append(values, ph)
				for _, c := range cols {
					args = append(args, r[c])
				}
			}
			query := `INSERT INTO nt_positions_analysis(` + strings.Join(cols, ", ") + `) VALUES ` +
				strings.Join(values, ",")
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// NTLatestPositions 返回最新分析行（id 与成本字段）。
func (s *Store) NTLatestPositions(ctx context.Context) ([]map[string]any, error) {
	return s.queryMaps(ctx,
		`SELECT id, ts_code, holder_name, period_end, est_cost, curr_price
		 FROM nt_positions_analysis WHERE is_latest = 1`)
}

// UpdateNTPositionCosts 更新成本区间字段。
func (s *Store) UpdateNTPositionCosts(ctx context.Context, id int64, opt, con float64, po, pc *float64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE nt_positions_analysis SET est_cost_opt=?, est_cost_con=?,
		 profit_rate_opt=?, profit_rate_con=? WHERE id=?`, opt, con, po, pc, id)
	return err
}

// NTPositionCostUpdate 是一条待更新的成本区间记录。
type NTPositionCostUpdate struct {
	ID        int64
	OptCost   float64
	ConCost   float64
	ProfitOpt *float64
	ProfitCon *float64
}

// UpdateNTPositionCostsBatch 在一个事务里批量更新成本区间字段。
func (s *Store) UpdateNTPositionCostsBatch(ctx context.Context, items []NTPositionCostUpdate) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTx(tx)
	stmt, err := tx.PrepareContext(ctx,
		`UPDATE nt_positions_analysis SET est_cost_opt=?, est_cost_con=?,
		 profit_rate_opt=?, profit_rate_con=? WHERE id=?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, it := range items {
		if _, err := stmt.ExecContext(ctx, it.OptCost, it.ConCost, it.ProfitOpt, it.ProfitCon, it.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpsertNTShareholders 批量写入股东数据。
func (s *Store) UpsertNTShareholders(ctx context.Context, rows []map[string]any) (int, error) {
	allowed := map[string]bool{
		"ts_code": true, "ann_date": true, "end_date": true, "report_type": true,
		"holder_name": true, "hold_amount": true, "hold_ratio": true,
		"chg_amount": true, "rank": true,
	}
	rows = filterExcludedStockRows(rows, "ts_code")
	if len(rows) == 0 {
		return 0, nil
	}
	if err := s.upsertGrouped(ctx, "nt_shareholders",
		[]string{"ts_code", "holder_name", "end_date", "report_type"}, allowed, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// UpsertNTMarketData 批量写入日线。
func (s *Store) UpsertNTMarketData(ctx context.Context, rows []map[string]any) (int, error) {
	allowed := map[string]bool{
		"ts_code": true, "trade_date": true, "open": true, "close": true,
		"high": true, "low": true, "volume": true, "amount": true,
	}
	rows = filterExcludedStockRows(rows, "ts_code")
	if len(rows) == 0 {
		return 0, nil
	}
	if err := s.upsertGrouped(ctx, "nt_market_data",
		[]string{"ts_code", "trade_date"}, allowed, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// UpsertNTFundamentals 批量写入基本面。
func (s *Store) UpsertNTFundamentals(ctx context.Context, rows []map[string]any) (int, error) {
	allowed := map[string]bool{
		"ts_code": true, "curr_price": true, "total_mv": true, "pe_ttm": true,
		"pe_dyn": true, "pb": true, "roe": true, "revenue_growth": true,
		"net_profit_growth": true, "gross_margin": true, "net_margin": true,
		"div_rate": true, "update_date": true,
	}
	rows = filterExcludedStockRows(rows, "ts_code")
	if len(rows) == 0 {
		return 0, nil
	}
	if err := s.upsertGrouped(ctx, "nt_stock_fundamentals",
		[]string{"ts_code"}, allowed, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// NTHistoryTraceTargets 返回考古目标 (ts_code, holder_name)。
// mode=full 全量；否则只处理 nt_history_cost 中缺失或为 0 的组合。
func (s *Store) NTHistoryTraceTargets(ctx context.Context, mode string) ([]map[string]any, error) {
	if mode == "full" {
		return s.queryMaps(ctx, `SELECT DISTINCT ts_code, holder_name FROM nt_shareholders
			WHERE `+notExcludedSQL("ts_code"))
	}
	return s.queryMaps(ctx, `
		SELECT DISTINCT s.ts_code, s.holder_name
		FROM nt_shareholders s
		LEFT JOIN nt_history_cost h
		  ON s.ts_code = h.ts_code AND s.holder_name = h.holder_name
		WHERE `+notExcludedSQL("s.ts_code")+` AND (
			h.hist_cost IS NULL OR h.hist_cost = 0
		   OR h.calc_version IS NULL OR h.calc_version < 2)`)
}

// NTMarketRows 返回某票全部日线（trade_date, amount, volume，按日期升序）。
func (s *Store) NTMarketRows(ctx context.Context, code string) ([]map[string]any, error) {
	if stockcode.IsExcludedCode(code) {
		return []map[string]any{}, nil
	}
	return s.queryMaps(ctx,
		`SELECT trade_date, amount, volume FROM nt_market_data
		 WHERE ts_code = ? ORDER BY trade_date`, code)
}

// NTHistoryCostRecord 是一条历史成本档案写入记录。
//
// 单位：TotalInvest 为万元、TotalShares 为万股（实际披露值）、HistCost 为元/股。
// CalcVersion=2 时 HistCost/TotalInvest/TotalShares 对应 BasisDate 报告期口径；
// CalcVersion=1 为旧版 first_buy_date 复权基准口径。
type NTHistoryCostRecord struct {
	HistCost    float64
	TotalInvest float64
	TotalShares float64
	FirstBuy    string
	BasisDate   string
	CalcDate    string
	CalcVersion int
}

// UpsertNTHistoryCost 写入历史成本档案。
func (s *Store) UpsertNTHistoryCost(ctx context.Context, code, holder string, rec NTHistoryCostRecord) error {
	if stockcode.IsExcludedCode(code) {
		return nil
	}
	allowed := map[string]bool{
		"ts_code": true, "holder_name": true, "hist_cost": true, "total_invest": true,
		"total_shares": true, "first_buy_date": true, "basis_date": true,
		"calc_date": true, "calc_version": true,
	}
	rows := []map[string]any{{
		"ts_code": code, "holder_name": holder,
		"hist_cost": rec.HistCost, "total_invest": rec.TotalInvest, "total_shares": rec.TotalShares,
		"first_buy_date": rec.FirstBuy, "basis_date": rec.BasisDate,
		"calc_date": rec.CalcDate, "calc_version": rec.CalcVersion,
	}}
	return s.upsertGrouped(ctx, "nt_history_cost", []string{"ts_code", "holder_name"}, allowed, rows)
}

// NTTargetCodesFromShareholders 返回有国家队持仓记录的股票代码。
func (s *Store) NTTargetCodesFromShareholders(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT DISTINCT ts_code FROM nt_shareholders WHERE `+notExcludedSQL("ts_code")+` ORDER BY ts_code`)
}
