package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// 两套「交易日」语义（不可混用）：
//
//   - PoolDates：涨停池里有数据的日期（原 store.trading_dates）。
//     策略/复盘/选股假设这些日期都有池数据。
//   - TradeCalendar：真实开市日（原 trade_calendar / is_trading_day）。
//     计算数据滞后、缺报检查等必须用它，不能用池日期。

// PoolDates 返回全部「有池数据」的交易日（升序、去重）。
func (s *Store) PoolDates(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT DISTINCT date FROM limit_up_pool ORDER BY date`)
}

// IsTradingDay 查询某日是否开市。
//
// 返回 nil 表示日历未覆盖该日（整年未收录，或落在该年已知日历区间之外，调用方自行降级）；
// 年份已有日历覆盖且日期落在 [min_cal_date, max_cal_date] 内，但当天无记录时返回 false——
// 交易日历只落库开市日，区间内缺失即休市。
func (s *Store) IsTradingDay(ctx context.Context, date string) (*bool, error) {
	yearPrefix := "%"
	if len(date) >= 4 {
		yearPrefix = date[:4] + "%"
	}
	var exact sql.NullInt64
	var minDate, maxDate sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT MAX(CASE WHEN cal_date = ? THEN is_open ELSE NULL END), MIN(cal_date), MAX(cal_date)
		 FROM trade_calendar WHERE cal_date LIKE ?`, date, yearPrefix).Scan(&exact, &minDate, &maxDate); err != nil {
		return nil, err
	}
	if exact.Valid {
		v := exact.Int64 == 1
		return &v, nil
	}
	if minDate.Valid && maxDate.Valid && date >= minDate.String && date <= maxDate.String {
		v := false
		return &v, nil
	}
	return nil, nil
}

// TradingDaysBetween 返回半开区间 (start, end) 内的交易日（升序）。
// 日历未覆盖的年份直接缺失，不猜测。
func (s *Store) TradingDaysBetween(ctx context.Context, start, end string) ([]string, error) {
	if start == "" || end == "" || start >= end {
		return []string{}, nil
	}
	return s.queryStrings(ctx,
		`SELECT cal_date FROM trade_calendar
		 WHERE cal_date > ? AND cal_date < ? AND is_open = 1
		 ORDER BY cal_date`, start, end)
}

// PrevTradingDay 返回 date 之前最近的交易日；无数据时返回空字符串。
func (s *Store) PrevTradingDay(ctx context.Context, date string) (string, error) {
	if date == "" {
		return "", nil
	}
	var d *string
	if err := s.db.QueryRowContext(ctx,
		`SELECT MAX(cal_date) FROM trade_calendar WHERE cal_date < ? AND is_open = 1`,
		date).Scan(&d); err != nil {
		return "", err
	}
	if d == nil {
		return "", nil
	}
	return *d, nil
}

// RecentTradingDays 返回 end（含）之前最近 n 个交易日，新 → 旧。
// 日历未覆盖时返回空切片。
func (s *Store) RecentTradingDays(ctx context.Context, end string, n int) ([]string, error) {
	if end == "" || n <= 0 {
		return []string{}, nil
	}
	return s.queryStrings(ctx,
		`SELECT cal_date FROM trade_calendar
		 WHERE cal_date <= ? AND is_open = 1
		 ORDER BY cal_date DESC LIMIT ?`, end, n)
}

// CalendarYear 返回某年所有开市日（升序）。
func (s *Store) CalendarYear(ctx context.Context, year int) ([]string, error) {
	prefix := fmt.Sprintf("%04d", year)
	return s.queryStrings(ctx,
		`SELECT cal_date FROM trade_calendar
		 WHERE cal_date LIKE ? AND is_open = 1
		 ORDER BY cal_date`, prefix+"%")
}

// CalendarYearExists 表示某年日历是否已收录（收录了休市日也算）。
func (s *Store) CalendarYearExists(ctx context.Context, year int) (bool, error) {
	prefix := fmt.Sprintf("%04d", year)
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM trade_calendar WHERE cal_date LIKE ?`, prefix+"%").Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// NextOpenDaysMap 批量返回每个 date 之后第一个交易日，
// 结果等价于逐日调用 NextOpenDays(date, 1)，但只做一次日历区间查询。
func (s *Store) NextOpenDaysMap(ctx context.Context, dates []string) (map[string]string, error) {
	out := make(map[string]string, len(dates))
	if len(dates) == 0 {
		return out, nil
	}
	var minT, maxT time.Time
	parsed := make(map[string]time.Time, len(dates))
	for _, d := range dates {
		t, err := timeutil.ParseDate(d)
		if err != nil {
			continue
		}
		parsed[d] = t
		if minT.IsZero() || t.Before(minT) {
			minT = t
		}
		if maxT.IsZero() || t.After(maxT) {
			maxT = t
		}
	}
	if len(parsed) == 0 {
		return out, nil
	}
	// NextOpenDays 最多向后看 40 个自然日，这里取覆盖所有查询日的最大区间。
	rangeStart := minT.AddDate(0, 0, 1).Format(timeutil.DateLayout)
	rangeEnd := maxT.AddDate(0, 0, 40).Format(timeutil.DateLayout)
	openDays, err := s.queryStrings(ctx,
		`SELECT cal_date FROM trade_calendar
		 WHERE cal_date BETWEEN ? AND ? AND is_open = 1
		 ORDER BY cal_date`, rangeStart, rangeEnd)
	if err != nil {
		return nil, err
	}
	for date, t := range parsed {
		limit := t.AddDate(0, 0, 40).Format(timeutil.DateLayout)
		next := t.AddDate(0, 0, 1).Format(timeutil.DateLayout)
		idx := sort.SearchStrings(openDays, next)
		if idx < len(openDays) && openDays[idx] <= limit {
			out[date] = openDays[idx]
		}
	}
	return out, nil
}

func (s *Store) queryStrings(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]string, 0, 64)
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// HolidayLengthWithin 返回未来 days 个自然日内最近的连续休市天数（无则 0）。
//
// 从第一个「工作日休市」起连续统计休市的自然日（自然包含周末）；
// 已收录年份里缺少记录即休市，整年未收录（nil）则终止计数。
func (s *Store) HolidayLengthWithin(ctx context.Context, days int, fromDate string) (int, error) {
	start, err := timeutil.ParseDate(fromDate)
	if err != nil {
		return 0, nil
	}
	for i := 1; i <= days; i++ {
		d := start.AddDate(0, 0, i)
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		open, err := s.IsTradingDay(ctx, d.Format(timeutil.DateLayout))
		if err != nil {
			return 0, err
		}
		if open == nil || *open {
			continue
		}
		length := 0
		for cur := d; ; cur = cur.AddDate(0, 0, 1) {
			o, err := s.IsTradingDay(ctx, cur.Format(timeutil.DateLayout))
			if err != nil {
				return 0, err
			}
			if o == nil || *o {
				break
			}
			length++
		}
		return length, nil
	}
	return 0, nil
}

// SaveTradeCalendar 批量写入开市日（幂等），返回写入行数。
func (s *Store) SaveTradeCalendar(ctx context.Context, dates []string) (int, error) {
	if len(dates) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)

	for i := 0; i < len(dates); i += 400 {
		end := i + 400
		if end > len(dates) {
			end = len(dates)
		}
		chunk := dates[i:end]
		ph := strings.TrimSuffix(strings.Repeat("(?,1),", len(chunk)), ",")
		args := make([]any, 0, len(chunk))
		for _, d := range chunk {
			args = append(args, d)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO trade_calendar(cal_date, is_open) VALUES `+ph+
				` ON CONFLICT(cal_date) DO UPDATE SET is_open = 1`, args...); err != nil {
			return i, err
		}
	}
	return len(dates), tx.Commit()
}
