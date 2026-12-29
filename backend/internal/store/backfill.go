package store

import (
	"context"
	"sort"
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// RefreshKlineYearStat 全量重算按年汇总两张表，返回 (年份数, 票年数)。
//
// 这是唯一扫 daily_kline 全表的路径，只在低频时机调用
// （日更收尾、回补完一年、整年删除、手动重建、北交所数据物理清理）。
// 为减少大表扫描次数：按 (年, code) 聚合一次同时得到票年行数与每年股票数，
// 再用日期覆盖索引枚举交易日并按年计数，避免再跑一遍带 DISTINCT 的全表聚合。
func (s *Store) RefreshKlineYearStat(ctx context.Context) (int, int, error) {
	type yearCodeCount struct {
		year string
		code string
		cnt  int64
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer rollbackTx(tx)

	// 1) 一次按 (年, code) 聚合：同时得到 kline_year_code_cnt 和每年的 codes/rows。
	rows, err := tx.QueryContext(ctx, `
		SELECT substr(date,1,4) AS y, code, COUNT(*)
		FROM daily_kline WHERE `+notExcludedSQL("code")+`
		GROUP BY substr(date,1,4), code`)
	if err != nil {
		return 0, 0, err
	}
	codeCounts := make([]yearCodeCount, 0, 8192)
	yearRows := make(map[string]int64)
	yearCodes := make(map[string]int)
	for rows.Next() {
		var y, code string
		var cnt int64
		if err := rows.Scan(&y, &code, &cnt); err != nil {
			rows.Close()
			return 0, 0, err
		}
		codeCounts = append(codeCounts, yearCodeCount{year: y, code: code, cnt: cnt})
		yearRows[y] += cnt
		yearCodes[y]++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, err
	}
	rows.Close()

	// 2) 交易日覆盖：用日期索引枚举 DISTINCT date，再用 EXISTS 判断该日是否有未排除标的。
	dateRows, err := tx.QueryContext(ctx, `
		SELECT d.date FROM (SELECT DISTINCT date FROM daily_kline) d
		WHERE EXISTS (
			SELECT 1 FROM daily_kline k
			WHERE k.date = d.date AND `+notExcludedSQL("k.code")+`
		) ORDER BY d.date`)
	if err != nil {
		return 0, 0, err
	}
	yearDates := make(map[string]int)
	for dateRows.Next() {
		var d string
		if err := dateRows.Scan(&d); err != nil {
			dateRows.Close()
			return 0, 0, err
		}
		if len(d) >= 4 {
			yearDates[d[:4]]++
		}
	}
	if err := dateRows.Err(); err != nil {
		dateRows.Close()
		return 0, 0, err
	}
	dateRows.Close()

	if _, err := tx.ExecContext(ctx, `DELETE FROM kline_year_stat`); err != nil {
		return 0, 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM kline_year_code_cnt`); err != nil {
		return 0, 0, err
	}

	now := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
	years := make([]string, 0, len(yearRows))
	for y := range yearRows {
		years = append(years, y)
	}
	sort.Strings(years)
	statStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO kline_year_stat(year, dates, codes, rows, refreshed_at) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, 0, err
	}
	defer statStmt.Close()
	for _, y := range years {
		if _, err := statStmt.ExecContext(ctx, y, yearDates[y], yearCodes[y], yearRows[y], now); err != nil {
			return 0, 0, err
		}
	}
	codeStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO kline_year_code_cnt(year, code, cnt) VALUES (?, ?, ?)`)
	if err != nil {
		return 0, 0, err
	}
	defer codeStmt.Close()
	for _, row := range codeCounts {
		if _, err := codeStmt.ExecContext(ctx, row.year, row.code, row.cnt); err != nil {
			return 0, 0, err
		}
	}

	if err := statStmt.Close(); err != nil {
		return 0, 0, err
	}
	if err := codeStmt.Close(); err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return len(years), len(codeCounts), nil
}

// KlineYearCodeCounts 读取按年每票行数汇总。
func (s *Store) KlineYearCodeCounts(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT year, code, cnt FROM kline_year_code_cnt WHERE `+notExcludedSQL("code"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// KlineYearStatRows 读取按年汇总。
func (s *Store) KlineYearStatRows(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT year, dates, codes, rows, refreshed_at FROM kline_year_stat ORDER BY year`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// StockCodeCount 返回股票池中的代码数。
func (s *Store) StockCodeCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT code) FROM stock_list WHERE `+notExcludedSQL("code")).Scan(&n)
	return n, err
}

// DeleteKlineYear 删除某年全部日线并重算按年汇总，返回删除行数。
func (s *Store) DeleteKlineYear(ctx context.Context, year int) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM daily_kline WHERE date LIKE ?`, strconv.Itoa(year)+"%")
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, _, err := s.RefreshKlineYearStat(ctx); err != nil {
		return int(n), err
	}
	return int(n), nil
}

// SetMarketAmount 写入指定日期的成交额（包含显式 total）。
func (s *Store) SetMarketAmount(ctx context.Context, date string, sh, sz, total *float64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO market_amount(date, sh_amount, sz_amount, total_amount) VALUES(?, ?, ?, ?)
		 ON CONFLICT(date) DO UPDATE SET
		   sh_amount = excluded.sh_amount,
		   sz_amount = excluded.sz_amount,
		   total_amount = excluded.total_amount`,
		date, sh, sz, total)
	return err
}
