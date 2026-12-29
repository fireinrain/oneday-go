package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
)

// PoolKind 是三类行情池。
type PoolKind string

const (
	PoolLimitUp   PoolKind = "limit_up"
	PoolBreak     PoolKind = "break"
	PoolLimitDown PoolKind = "limit_down"
)

// poolTables 是池类型到表名的白名单（禁止拼接外部输入）。
var poolTables = map[PoolKind]string{
	PoolLimitUp:   "limit_up_pool",
	PoolBreak:     "break_pool",
	PoolLimitDown: "limit_down_pool",
}

// GetPool 返回 [start, end] 内的池数据，按 date, code 排序。
//
// 返回每行的列名到值映射，列集合与该池的真实表结构一致（与原 get_pool 相同）。
func (s *Store) GetPool(ctx context.Context, kind PoolKind, start, end string) ([]map[string]any, error) {
	table, ok := poolTables[kind]
	if !ok {
		return nil, fmt.Errorf("未知的池类型 %q", kind)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM `+table+` WHERE date BETWEEN ? AND ? ORDER BY date, code`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	// 行情池历史数据可能包含北交所/新三板标的，读取时统一剔除。
	return filterExcludedStockRows(out, "code"), nil
}

// LimitUpCodes 返回 [start, end] 内曾出现在涨停池的股票代码（去重、升序）。
// 用于将历史验证等重计算限制在近期有涨停记录的股票池内。
func (s *Store) LimitUpCodes(ctx context.Context, start, end string) ([]string, error) {
	if start == "" || end == "" || start > end {
		return []string{}, nil
	}
	return s.queryStrings(ctx,
		`SELECT DISTINCT code FROM limit_up_pool WHERE date BETWEEN ? AND ? AND `+notExcludedSQL("code")+` ORDER BY code`,
		start, end)
}

// MarketAmount 是一日的两市成交额（单位：亿元）。
type MarketAmount struct {
	Date        string
	ShAmount    *float64
	SzAmount    *float64
	TotalAmount *float64
}

// MarketAmountRange 返回 [start, end] 的成交额，按日期索引。
func (s *Store) MarketAmountRange(ctx context.Context, start, end string) (map[string]MarketAmount, error) {
	out := make(map[string]MarketAmount)
	if start == "" || end == "" {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT date, sh_amount, sz_amount, total_amount FROM market_amount
		 WHERE date BETWEEN ? AND ? ORDER BY date`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m MarketAmount
		if err := rows.Scan(&m.Date, &m.ShAmount, &m.SzAmount, &m.TotalAmount); err != nil {
			return nil, err
		}
		out[m.Date] = m
	}
	return out, rows.Err()
}

// SaveMarketAmount 写入或更新某日两市成交额（亿元）。
// 仅当两市都有值时计算 total（与原实现一致），舍入沿用银行家舍入。
func (s *Store) SaveMarketAmount(ctx context.Context, date string, sh, sz *float64) error {
	var total *float64
	if sh != nil && sz != nil {
		v := math.RoundToEven((*sh+*sz)*100) / 100
		total = &v
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO market_amount(date, sh_amount, sz_amount, total_amount) VALUES(?, ?, ?, ?)
		 ON CONFLICT(date) DO UPDATE SET
		   sh_amount = excluded.sh_amount,
		   sz_amount = excluded.sz_amount,
		   total_amount = excluded.total_amount`,
		date, sh, sz, total)
	return err
}

// scanRows 把任意结果集转换为列名映射，[]byte 统一转为 string。
func scanRows(rows *sql.Rows) ([]map[string]any, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	// MySQL 文本协议把数值列也返回成 []byte；按列类型还原，保证三种方言的
	// JSON 契约一致（数字仍是数字）。
	colTypes, ctErr := rows.ColumnTypes()
	if ctErr != nil {
		// 拿不到列类型时退化为按列名/驱动默认扫描结果输出，不阻断查询。
		slog.Default().Debug("读取列类型失败，跳过数值列还原", "error", ctErr)
	}
	typeNames := make([]string, len(cols))
	for i := range cols {
		if i < len(colTypes) {
			typeNames[i] = colTypes[i].DatabaseTypeName()
		}
	}
	out := make([]map[string]any, 0, 64)
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, col := range cols {
			m[col] = convertColumnValue(vals[i], typeNames[i])
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// KlinePoint 是日线的一段最小字段。
type KlinePoint struct {
	Code   string
	Date   string
	Close  *float64
	Volume *float64
}

// DistinctKlineDatesBefore 返回 date 之前最近 limit 个有日线的日期（新 → 旧）。
func (s *Store) DistinctKlineDatesBefore(ctx context.Context, date string, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, nil
	}
	return s.queryStrings(ctx,
		`SELECT DISTINCT date FROM daily_kline WHERE date < ? AND `+notExcludedSQL("code")+` ORDER BY date DESC LIMIT ?`, date, limit)
}

// KlinePoints 返回指定代码在指定日期集合上的收盘价与成交量。
func (s *Store) KlinePoints(ctx context.Context, codes, dates []string) ([]KlinePoint, error) {
	if len(codes) == 0 || len(dates) == 0 {
		return nil, nil
	}
	cleanCodes := make([]string, 0, len(codes))
	for _, c := range codes {
		if !isExcludedCodeValue(c) {
			cleanCodes = append(cleanCodes, c)
		}
	}
	if len(cleanCodes) == 0 {
		return nil, nil
	}
	codes = cleanCodes
	codePH := strings.TrimSuffix(strings.Repeat("?,", len(codes)), ",")
	datePH := strings.TrimSuffix(strings.Repeat("?,", len(dates)), ",")
	args := make([]any, 0, len(codes)+len(dates))
	for _, c := range codes {
		args = append(args, c)
	}
	for _, d := range dates {
		args = append(args, d)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT code, date, close, volume FROM daily_kline
		 WHERE code IN (`+codePH+`) AND date IN (`+datePH+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]KlinePoint, 0, len(codes)*len(dates))
	for rows.Next() {
		var p KlinePoint
		if err := rows.Scan(&p.Code, &p.Date, &p.Close, &p.Volume); err != nil {
			return nil, err
		}
		if isExcludedCodeValue(p.Code) {
			continue
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// KlineSeriesMany 批量返回多只股票的日线区间（code → 按日期升序的行）。
// 空区间或空代码返回空 map。
func (s *Store) KlineSeriesMany(ctx context.Context, codes []string, start, end string) (map[string][]map[string]any, error) {
	out := make(map[string][]map[string]any, len(codes))
	clean := make([]string, 0, len(codes))
	for _, c := range codes {
		if !isExcludedCodeValue(c) {
			clean = append(clean, c)
		}
	}
	codes = clean
	if len(codes) == 0 {
		return out, nil
	}
	for i := 0; i < len(codes); i += 400 {
		chunk := codes[i:minInt(i+400, len(codes))]
		ph := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk)+2)
		for _, c := range chunk {
			args = append(args, c)
		}
		args = append(args, start, end)

		rows, err := s.db.QueryContext(ctx,
			`SELECT * FROM daily_kline WHERE code IN (`+ph+`) AND date BETWEEN ? AND ? ORDER BY code, date`, args...)
		if err != nil {
			return nil, err
		}
		list, err := scanRows(rows)
		rows.Close()
		if err != nil {
			return nil, err
		}
		for _, r := range list {
			code := dbvalString(r["code"])
			if isExcludedCodeValue(code) {
				continue
			}
			out[code] = append(out[code], r)
		}
	}
	return out, nil
}

func dbvalString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return ""
	}
}

// MarketSnapshot 返回某日全市场快照（按 code）。
func (s *Store) MarketSnapshot(ctx context.Context, date string) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM market_snapshot WHERE date = ? ORDER BY code`, date)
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

// KlineCodesByAmount 返回某日成交额 >= minAmount 的代码（按成交额降序）。
func (s *Store) KlineCodesByAmount(ctx context.Context, date string, minAmount float64) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT code FROM daily_kline WHERE date = ? AND amount >= ? AND `+notExcludedSQL("code")+` ORDER BY amount DESC`,
		date, minAmount)
}

// poolWriteColumns 是三类池表可写列白名单。
var poolWriteColumns = map[PoolKind]map[string]bool{
	PoolLimitUp: setOf("date", "code", "name", "pct", "price", "amount", "float_mv",
		"total_mv", "turnover", "seal_amt", "first_seal", "last_seal", "break_count",
		"up_count", "consecutive", "industry", "up_reason"),
	PoolBreak: setOf("date", "code", "name", "pct", "price", "limit_price", "amount",
		"float_mv", "total_mv", "turnover", "first_seal", "break_count", "amplitude", "industry"),
	PoolLimitDown: setOf("date", "code", "name", "pct", "price", "amount", "float_mv",
		"total_mv", "turnover", "seal_amt", "seal_time", "break_count", "industry"),
}

func setOf(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

// SavePool 按 (date,code) 幂等写入某类池数据，返回行数。
func (s *Store) SavePool(ctx context.Context, kind PoolKind, rows []map[string]any) (int, error) {
	table, ok := poolTables[kind]
	if !ok {
		return 0, fmt.Errorf("未知的池类型 %q", kind)
	}
	rows = filterExcludedStockRows(rows, "code")
	if len(rows) == 0 {
		return 0, nil
	}
	if err := s.upsertGrouped(ctx, table, []string{"date", "code"}, poolWriteColumns[kind], rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// PoolExists 表示某日某池是否已有数据。
func (s *Store) PoolExists(ctx context.Context, kind PoolKind, date string) (bool, error) {
	table, ok := poolTables[kind]
	if !ok {
		return false, fmt.Errorf("未知的池类型 %q", kind)
	}
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM `+table+` WHERE date = ? AND `+notExcludedSQL("code"), date).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// SnapshotExists 表示某日全市场快照是否已入库。
func (s *Store) SnapshotExists(ctx context.Context, date string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM market_snapshot WHERE date = ? AND `+notExcludedSQL("code"), date).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// SaveMarketSnapshot 按 (date,code) 幂等写入全市场快照，返回行数。
func (s *Store) SaveMarketSnapshot(ctx context.Context, date string, rows []map[string]any) (int, error) {
	rows = filterExcludedStockRows(rows, "code")
	if len(rows) == 0 {
		return 0, nil
	}
	allowed := map[string]bool{
		"date": true, "code": true, "name": true, "price": true, "pct": true,
		"amount": true, "volume": true, "turnover": true, "float_mv": true,
		"total_mv": true, "amplitude": true,
	}
	for _, r := range rows {
		r["date"] = date
	}
	if err := s.upsertGrouped(ctx, "market_snapshot", []string{"date", "code"}, allowed, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// UpdateLimitUpReasons 按 (date,code) 更新涨停原因，返回更新行数。
func (s *Store) UpdateLimitUpReasons(ctx context.Context, date string, reasons map[string]string) (int, error) {
	if len(reasons) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)
	updated := 0
	for code, reason := range reasons {
		res, err := tx.ExecContext(ctx,
			`UPDATE limit_up_pool SET up_reason = ? WHERE date = ? AND code = ?`, reason, date, code)
		if err != nil {
			return updated, err
		}
		if n, err := res.RowsAffected(); err == nil {
			updated += int(n)
		}
	}
	return updated, tx.Commit()
}

// convertColumnValue 把驱动返回的 []byte 按列类型还原为数字或字符串。
func convertColumnValue(v any, dbType string) any {
	b, ok := v.([]byte)
	if !ok {
		return v
	}
	s := string(b)
	switch strings.ToUpper(dbType) {
	case "INT", "INTEGER", "BIGINT", "SMALLINT", "MEDIUMINT", "TINYINT",
		"INT UNSIGNED", "BIGINT UNSIGNED", "SMALLINT UNSIGNED", "MEDIUMINT UNSIGNED", "TINYINT UNSIGNED",
		"INT8", "INT4", "INT2", "SERIAL", "BIGSERIAL":
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
	case "DOUBLE", "FLOAT", "REAL", "DECIMAL", "NUMERIC", "FLOAT8", "FLOAT4":
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	}
	return s
}
