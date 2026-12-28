package store

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// FlowSource 是板块资金快照的来源。
type FlowSource string

const (
	FlowEM  FlowSource = "em"  // 东方财富（sector_fund_flow）
	FlowCLS FlowSource = "cls" // 财联社（sector_fund_flow_cls）
)

func flowTable(src FlowSource) (string, error) {
	switch src {
	case FlowEM, "":
		return "sector_fund_flow", nil
	case FlowCLS:
		return "sector_fund_flow_cls", nil
	default:
		return "", fmt.Errorf("未知的资金流来源 %q", src)
	}
}

// SectorFlowDates 返回某来源有快照的交易日（升序）。
func (s *Store) SectorFlowDates(ctx context.Context, src FlowSource) ([]string, error) {
	table, err := flowTable(src)
	if err != nil {
		return nil, err
	}
	return s.queryStrings(ctx, `SELECT DISTINCT date FROM `+table+` ORDER BY date`)
}

// SectorFlow 返回某日某类板块的全部字段（按 name 排序）。
func (s *Store) SectorFlow(ctx context.Context, date, biz string, src FlowSource) ([]map[string]any, error) {
	table, err := flowTable(src)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM `+table+` WHERE date = ? AND biz = ? ORDER BY name`, date, biz)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	return filterExcludedSectorRows(out), nil
}

// SectorFlowWindow 返回区间内每个板块每日的主力净额（code/date/main_net）。
func (s *Store) SectorFlowWindow(ctx context.Context, biz, start, end string, src FlowSource) ([]map[string]any, error) {
	table, err := flowTable(src)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, date, main_net FROM `+table+`
		 WHERE biz = ? AND date BETWEEN ? AND ? ORDER BY code, date`, biz, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// SectorCodes 返回某日板块的 code → name。
func (s *Store) SectorCodes(ctx context.Context, biz, date string, src FlowSource) (map[string]string, error) {
	table, err := flowTable(src)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, name FROM `+table+` WHERE biz = ? AND date = ?`, biz, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var code string
		var name *string
		if err := rows.Scan(&code, &name); err != nil {
			return nil, err
		}
		if stockcode.ContainsBeijingText(code) {
			continue
		}
		if name != nil {
			if stockcode.ContainsBeijingText(*name) {
				continue
			}
			out[code] = *name
		} else {
			out[code] = ""
		}
	}
	return out, rows.Err()
}

// SectorHistory 返回单个板块最近 days 个交易日的快照（按日期升序）。
func (s *Store) SectorHistory(ctx context.Context, biz, code string, days int, src FlowSource) ([]map[string]any, error) {
	dates, err := s.SectorFlowDates(ctx, src)
	if err != nil {
		return nil, err
	}
	if days > 0 && len(dates) > days {
		dates = dates[len(dates)-days:]
	}
	if len(dates) == 0 {
		return nil, nil
	}
	table, err := flowTable(src)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM `+table+` WHERE biz = ? AND code = ? AND date BETWEEN ? AND ? ORDER BY date`,
		biz, code, dates[0], dates[len(dates)-1])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// RankBoard 是资金趋势榜单类型。
type RankBoard string

const (
	RankAmount RankBoard = "amount" // ff_amount_top
	RankCYB    RankBoard = "cyb"    // ff_cyb_weight
)

type rankBoard struct {
	table   string
	dateCol string
	cols    string
}

// rankBoardFor 是表名/列名白名单：board 参数来自外部输入，绝不能拼接。
func rankBoardFor(b RankBoard) (rankBoard, error) {
	switch b {
	case RankAmount, "":
		return rankBoard{
			table:   "ff_amount_top",
			dateCol: "date",
			cols:    "date, code, name, rank, price, pct, amount, total_mv, industry",
		}, nil
	case RankCYB:
		return rankBoard{
			table:   "ff_cyb_weight",
			dateCol: "weight_date",
			cols:    "weight_date AS date, code, name, rank, weight, industry",
		}, nil
	default:
		return rankBoard{}, fmt.Errorf("board 只支持 amount/cyb")
	}
}

// FFRankDays 返回榜单有落库记录的日期（升序）。
func (s *Store) FFRankDays(ctx context.Context, b RankBoard) ([]string, error) {
	cfg, err := rankBoardFor(b)
	if err != nil {
		return nil, err
	}
	return s.queryStrings(ctx,
		`SELECT DISTINCT `+cfg.dateCol+` AS d FROM `+cfg.table+` ORDER BY d`)
}

// FFRankByDate 返回某天整榜（按名次升序）。
func (s *Store) FFRankByDate(ctx context.Context, b RankBoard, date string) ([]map[string]any, error) {
	cfg, err := rankBoardFor(b)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+cfg.cols+` FROM `+cfg.table+` WHERE `+cfg.dateCol+` = ? ORDER BY rank`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	return filterExcludedStockRows(out, "code"), nil
}

// FFRankSeries 返回某只票最近 days 条榜单记录（按日期升序）。
func (s *Store) FFRankSeries(ctx context.Context, b RankBoard, code string, days int) ([]map[string]any, error) {
	cfg, err := rankBoardFor(b)
	if err != nil {
		return nil, err
	}
	if stockcode.IsExcludedCode(code) {
		return []map[string]any{}, nil
	}
	if days <= 0 {
		days = 60
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+cfg.cols+` FROM `+cfg.table+` WHERE code = ? ORDER BY `+cfg.dateCol+` DESC LIMIT ?`,
		code, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	out = filterExcludedStockRows(out, "code")
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// sectorFlowColumns 是 sector_fund_flow 可写列白名单。
var sectorFlowColumns = map[string]bool{
	"date": true, "biz": true, "code": true, "name": true, "index_price": true,
	"pct": true, "main_net": true, "main_ratio": true, "super_net": true,
	"big_net": true, "mid_net": true, "small_net": true, "net_5d": true, "net_10d": true,
}

// SaveSectorFlow 批量 upsert 板块资金快照，返回写入行数。
//
// 按 (date, biz, code) 冲突更新；同列集合的行合并为一条语句，
// 未提供的列在冲突时保持原值（与原 upsert_many 语义一致）。
func (s *Store) SaveFlowRows(ctx context.Context, src FlowSource, rows []map[string]any) (int, error) {
	table, err := flowTable(src)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	rows = filterExcludedSectorRows(rows)
	if len(rows) == 0 {
		return 0, nil
	}
	// 按列集合分组。
	groups := make(map[string][]map[string]any)
	keys := make([]string, 0)
	for _, r := range rows {
		cols := make([]string, 0, len(r))
		for k := range r {
			if sectorFlowColumns[k] {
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

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)

	written := 0
	for _, key := range keys {
		cols := []string{}
		if key != "" {
			cols = strings.Split(key, ",")
		}
		if len(cols) == 0 {
			continue
		}
		updates := make([]string, 0, len(cols))
		for _, c := range cols {
			if c == "date" || c == "biz" || c == "code" {
				continue
			}
			updates = append(updates, c+" = excluded."+c)
		}
		placeholders := "(" + strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",") + ")"

		batch := groups[key]
		const chunk = 500
		for start := 0; start < len(batch); start += chunk {
			end := start + chunk
			if end > len(batch) {
				end = len(batch)
			}
			values := make([]string, 0, end-start)
			args := make([]any, 0, (end-start)*len(cols))
			for _, r := range batch[start:end] {
				values = append(values, placeholders)
				for _, c := range cols {
					args = append(args, r[c])
				}
			}
			query := `INSERT INTO ` + table + `(` + strings.Join(cols, ", ") + `) VALUES ` +
				strings.Join(values, ",") + ` ON CONFLICT(date, biz, code) DO UPDATE SET ` + strings.Join(updates, ", ")
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return written, err
			}
			written += end - start
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return written, nil
}

// SaveSectorFlow 写入东财板块资金快照。
func (s *Store) SaveSectorFlow(ctx context.Context, rows []map[string]any) (int, error) {
	return s.SaveFlowRows(ctx, FlowEM, rows)
}

// SectorFlowExists 表示某来源某日是否已有快照。
func (s *Store) SectorFlowExists(ctx context.Context, date string, src FlowSource) (bool, error) {
	dates, err := s.SectorFlowDates(ctx, src)
	if err != nil {
		return false, err
	}
	for _, d := range dates {
		if d == date {
			return true, nil
		}
	}
	return false, nil
}

// SnapshotDates 返回 market_snapshot 的全部日期（升序）。
func (s *Store) SnapshotDates(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx, `SELECT DISTINCT date FROM market_snapshot ORDER BY date`)
}

// filterExcludedSectorRows 过滤名称/代码涉及北交所、北证、新三板的板块行。
func filterExcludedSectorRows(rows []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if stockcode.ContainsBeijingText(dbvalString(r["name"])) ||
			stockcode.ContainsBeijingText(dbvalString(r["data_1"])) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// IndustryMap 返回 stock_industry 的 code → industry。
func (s *Store) IndustryMap(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT code, industry FROM stock_industry`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var code string
		var industry *string
		if err := rows.Scan(&code, &industry); err != nil {
			return nil, err
		}
		if stockcode.IsExcludedCode(code) {
			continue
		}
		if industry != nil {
			out[code] = *industry
		}
	}
	return out, rows.Err()
}

// FFAmountTop 返回某日成交额榜（按名次）。
func (s *Store) FFAmountTop(ctx context.Context, date string) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM ff_amount_top WHERE date = ? ORDER BY rank`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	return filterExcludedStockRows(out, "code"), nil
}

// PrevFFAmountTopDate 返回 before 之前最近一个有榜单的日期。
func (s *Store) PrevFFAmountTopDate(ctx context.Context, before string) (string, error) {
	var v *string
	if err := s.db.QueryRowContext(ctx,
		`SELECT MAX(date) FROM ff_amount_top WHERE date < ?`, before).Scan(&v); err != nil {
		return "", err
	}
	if v == nil {
		return "", nil
	}
	return *v, nil
}

// SaveFFAmountTop 幂等写入成交额榜，并删除同日掉出榜单的旧行。
func (s *Store) SaveFFAmountTop(ctx context.Context, date string, rows []map[string]any) (int, error) {
	rows = filterExcludedStockRows(rows, "code")
	if len(rows) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)

	codes := make([]string, 0, len(rows))
	for _, r := range rows {
		code := dbvalString(r["code"])
		if code == "" {
			continue
		}
		codes = append(codes, code)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO ff_amount_top(date, code, name, rank, price, pct, amount, total_mv, industry, updated_at)
			 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(date, code) DO UPDATE SET
			   name = excluded.name, rank = excluded.rank, price = excluded.price,
			   pct = excluded.pct, amount = excluded.amount, total_mv = excluded.total_mv,
			   industry = excluded.industry, updated_at = excluded.updated_at`,
			date, code, r["name"], r["rank"], r["price"], r["pct"], r["amount"],
			r["total_mv"], r["industry"], s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)); err != nil {
			return 0, err
		}
	}
	if len(codes) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(codes)), ",")
		args := make([]any, 0, len(codes)+1)
		args = append(args, date)
		for _, c := range codes {
			args = append(args, c)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM ff_amount_top WHERE date = ? AND code NOT IN (`+ph+`)`, args...); err != nil {
			return 0, err
		}
	}
	return len(codes), tx.Commit()
}

// SaveFFCybWeight 幂等写入创业板权重榜并清理同日掉榜行。
func (s *Store) SaveFFCybWeight(ctx context.Context, weightDate string, rows []map[string]any) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)

	codes := make([]string, 0, len(rows))
	for _, r := range rows {
		code := dbvalString(r["code"])
		if code == "" {
			continue
		}
		codes = append(codes, code)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO ff_cyb_weight(weight_date, code, name, industry, weight, rank, updated_at)
			 VALUES(?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(weight_date, code) DO UPDATE SET
			   name = excluded.name, industry = excluded.industry, weight = excluded.weight,
			   rank = excluded.rank, updated_at = excluded.updated_at`,
			weightDate, code, r["name"], r["industry"], r["weight"], r["rank"],
			s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)); err != nil {
			return 0, err
		}
	}
	if len(codes) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(codes)), ",")
		args := make([]any, 0, len(codes)+1)
		args = append(args, weightDate)
		for _, c := range codes {
			args = append(args, c)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM ff_cyb_weight WHERE weight_date = ? AND code NOT IN (`+ph+`)`, args...); err != nil {
			return 0, err
		}
	}
	return len(codes), tx.Commit()
}

// IndustryMapFor 只查询指定代码的行业（避免每请求读取整张行业表）。
func (s *Store) IndustryMapFor(ctx context.Context, codes []string) (map[string]string, error) {
	out := make(map[string]string, len(codes))
	for i := 0; i < len(codes); i += 400 {
		end := i + 400
		if end > len(codes) {
			end = len(codes)
		}
		chunk := codes[i:end]
		ph := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk))
		for _, c := range chunk {
			args = append(args, c)
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT code, industry FROM stock_industry WHERE code IN (`+ph+`)`, args...)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var code string
			var industry *string
			if err := rows.Scan(&code, &industry); err != nil {
				rows.Close()
				return out, err
			}
			if industry != nil {
				out[code] = *industry
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
	}
	return out, nil
}
