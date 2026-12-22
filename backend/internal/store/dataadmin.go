package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

var pathMu sync.RWMutex

// SetDatabasePath 记录 SQLite 文件路径（用于统计磁盘占用）。
func (s *Store) SetDatabasePath(path string) {
	pathMu.Lock()
	defer pathMu.Unlock()
	s.dbPath = path
}

// DatabasePath 返回 SQLite 文件路径（未设置时为空）。
func (s *Store) DatabasePath() string {
	pathMu.RLock()
	defer pathMu.RUnlock()
	return s.dbPath
}

// DatabaseSize 返回数据库占用（字节）。
// SQLite 口径：主库 + 未 checkpoint 的 -wal/-shm 文件大小。
func (s *Store) DatabaseSize() map[string]any {
	pathMu.RLock()
	path := s.dbPath
	pathMu.RUnlock()

	if path == "" || path == ":memory:" {
		return map[string]any{"dialect": "sqlite", "source": "exact", "bytes": int64(0), "file": "内存库"}
	}
	total := int64(0)
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if info, err := os.Stat(path + suffix); err == nil {
			total += info.Size()
		}
	}
	return map[string]any{
		"dialect": "sqlite", "source": "exact",
		"bytes": total, "file": filepath.Base(path),
	}
}

// KlineDatesRecent 返回最近 limit 个有日线的交易日（升序）。
func (s *Store) KlineDatesRecent(ctx context.Context, limit int) ([]string, error) {
	if limit <= 0 {
		return s.queryStrings(ctx, `SELECT DISTINCT date FROM daily_kline ORDER BY date`)
	}
	rows, err := s.queryStrings(ctx,
		`SELECT DISTINCT date FROM daily_kline ORDER BY date DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, nil
}

// KlineStatsCounts 返回日线覆盖的交易日数、股票数与最新日期。
func (s *Store) KlineStatsCounts(ctx context.Context) (dates, codes int, maxDate string, err error) {
	if err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT date) FROM daily_kline`).Scan(&dates); err != nil {
		return
	}
	if err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT code) FROM daily_kline`).Scan(&codes); err != nil {
		return
	}
	var latest *string
	if err = s.db.QueryRowContext(ctx, `SELECT MAX(date) FROM daily_kline`).Scan(&latest); err != nil {
		return
	}
	if latest != nil {
		maxDate = *latest
	}
	return
}

// KlineMaxDates 返回每只股票的最大日线日期。
func (s *Store) KlineMaxDates(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, MAX(date) FROM daily_kline GROUP BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var code string
		var maxDate sql.NullString
		if err := rows.Scan(&code, &maxDate); err != nil {
			return nil, err
		}
		if maxDate.Valid {
			out[code] = maxDate.String
		}
	}
	return out, rows.Err()
}

// StockCodes 返回股票池代码（升序去重）。
func (s *Store) StockCodes(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx, `SELECT DISTINCT code FROM stock_list ORDER BY code`)
}

// NextTradingDay 返回 date 之后第一个交易日；日历缺失时退回下一个工作日。
func (s *Store) NextTradingDay(ctx context.Context, date string) (string, error) {
	if date == "" {
		return date, nil
	}
	var next *string
	if err := s.db.QueryRowContext(ctx,
		`SELECT MIN(cal_date) FROM trade_calendar WHERE cal_date > ? AND is_open = 1`,
		date).Scan(&next); err != nil {
		return "", err
	}
	if next != nil {
		return *next, nil
	}
	t, err := timeutil.ParseDate(date)
	if err != nil {
		return date, nil
	}
	t = t.AddDate(0, 0, 1)
	for t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		t = t.AddDate(0, 0, 1)
	}
	return t.Format(timeutil.DateLayout), nil
}

// SaveDailyKline 按 (code,date) 幂等写入日线，返回行数。
func (s *Store) SaveDailyKline(ctx context.Context, rows []map[string]any) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	allowed := map[string]bool{
		"code": true, "date": true, "open": true, "close": true, "high": true,
		"low": true, "volume": true, "turnover": true, "amount": true,
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	written := 0
	for _, r := range rows {
		cols := make([]string, 0, len(r))
		ph := make([]string, 0, len(r))
		args := make([]any, 0, len(r))
		updates := make([]string, 0, len(r))
		for k, v := range r {
			if !allowed[k] {
				continue
			}
			cols = append(cols, k)
			ph = append(ph, "?")
			args = append(args, v)
			if k != "code" && k != "date" {
				updates = append(updates, k+" = excluded."+k)
			}
		}
		query := `INSERT INTO daily_kline(` + strings.Join(cols, ", ") + `) VALUES(` + strings.Join(ph, ", ") + `)
			ON CONFLICT(code, date) DO UPDATE SET ` + strings.Join(updates, ", ")
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return written, err
		}
		written++
	}
	return written, tx.Commit()
}

// KlineStatsFast 从物化汇总表推导「交易日数 / 股票数」，MAX(date) 走索引。
// 汇总为空（新库或尚未重建）时退回全表统计。交易日按年互不重叠，可直接求和。
func (s *Store) KlineStatsFast(ctx context.Context) (dates, codes int, maxDate string, err error) {
	var sumDates sql.NullInt64
	if err = s.db.QueryRowContext(ctx, `SELECT SUM(dates) FROM kline_year_stat`).Scan(&sumDates); err != nil {
		return
	}
	var maxD *string
	if err = s.db.QueryRowContext(ctx, `SELECT MAX(date) FROM daily_kline`).Scan(&maxD); err != nil {
		return
	}
	if maxD != nil {
		maxDate = *maxD
	}
	if !sumDates.Valid || sumDates.Int64 == 0 {
		return s.KlineStatsCounts(ctx)
	}
	dates = int(sumDates.Int64)
	if err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT code) FROM kline_year_code_cnt`).Scan(&codes); err != nil {
		return
	}
	if codes == 0 {
		// 两张汇总表不一致（例如只重建了一张）时不能信汇总。
		return s.KlineStatsCounts(ctx)
	}
	return
}
