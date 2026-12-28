package store

import (
	"context"
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// RefreshKlineYearStat 全量重算按年汇总两张表，返回 (年份数, 票年数)。
//
// 这是唯一扫 daily_kline 全表的路径，只在低频时机调用
// （日更收尾、回补完一年、整年删除、手动重建）。
func (s *Store) RefreshKlineYearStat(ctx context.Context) (int, int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer rollbackTx(tx)

	if _, err := tx.ExecContext(ctx, `DELETE FROM kline_year_stat`); err != nil {
		return 0, 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM kline_year_code_cnt`); err != nil {
		return 0, 0, err
	}

	now := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO kline_year_stat(year, dates, codes, rows, refreshed_at)
		SELECT substr(date,1,4), COUNT(DISTINCT date), COUNT(DISTINCT code), COUNT(*), ?
		FROM daily_kline WHERE `+notExcludedSQL("code")+` GROUP BY substr(date,1,4)`, now); err != nil {
		return 0, 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO kline_year_code_cnt(year, code, cnt)
		SELECT substr(date,1,4), code, COUNT(*)
		FROM daily_kline WHERE `+notExcludedSQL("code")+` GROUP BY substr(date,1,4), code`); err != nil {
		return 0, 0, err
	}

	var years, codeYears int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM kline_year_stat`).Scan(&years); err != nil {
		return 0, 0, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM kline_year_code_cnt`).Scan(&codeYears); err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return years, codeYears, nil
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
