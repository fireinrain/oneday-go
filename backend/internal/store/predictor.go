package store

import (
	"context"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// KlineFull 是一根日 K 的常用字段。
type KlineFull struct {
	Close    *float64
	Open     *float64
	High     *float64
	Low      *float64
	Volume   *float64
	Amount   *float64
	Turnover *float64
}

// KlineLite 是趋势/技术指标所需的精简行。
type KlineLite struct {
	Code  string
	Date  string
	Close *float64
	High  *float64
}

// OHLC 是单日开高低收。
type OHLC struct {
	Open  *float64
	High  *float64
	Low   *float64
	Close *float64
}

// KlineDatesBefore 返回 end 之前（exclusive=true）或包含 end 的最近 n 个日线日期（降序）。
func (s *Store) KlineDatesBefore(ctx context.Context, end string, n int, exclusive bool) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	if exclusive {
		return s.queryStrings(ctx,
			`SELECT DISTINCT date FROM daily_kline WHERE date < ? AND `+notExcludedSQL("code")+` ORDER BY date DESC LIMIT ?`, end, n)
	}
	return s.queryStrings(ctx,
		`SELECT DISTINCT date FROM daily_kline WHERE date <= ? AND `+notExcludedSQL("code")+` ORDER BY date DESC LIMIT ?`, end, n)
}

// DayKlines 批量取若干交易日的全市场日 K：date → code → KlineFull。
func (s *Store) DayKlines(ctx context.Context, dates []string) (map[string]map[string]KlineFull, error) {
	out := make(map[string]map[string]KlineFull)
	if len(dates) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(dates)), ",")
	args := make([]any, 0, len(dates))
	for _, d := range dates {
		args = append(args, d)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT date, code, close, open, high, low, volume, amount, turnover
		 FROM daily_kline WHERE date IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			date, code string
			k          KlineFull
		)
		if err := rows.Scan(&date, &code, &k.Close, &k.Open, &k.High, &k.Low,
			&k.Volume, &k.Amount, &k.Turnover); err != nil {
			return nil, err
		}
		if stockcode.IsExcludedCode(code) {
			continue
		}
		if out[date] == nil {
			out[date] = make(map[string]KlineFull)
		}
		out[date][code] = k
	}
	return out, rows.Err()
}

// StockNames 返回 stock_list 的 code → name。
func (s *Store) StockNames(ctx context.Context) (map[string]string, error) {
	return s.StockNameMap(ctx)
}

// KlinesBetween 返回若干代码在 [start, end] 的日 K（按日期升序）。
func (s *Store) KlinesBetween(ctx context.Context, codes []string, start, end string) ([]KlineLite, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	clean := make([]string, 0, len(codes))
	for _, c := range codes {
		if !stockcode.IsExcludedCode(c) {
			clean = append(clean, c)
		}
	}
	codes = clean
	if len(codes) == 0 {
		return nil, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(codes)), ",")
	args := make([]any, 0, len(codes)+2)
	for _, c := range codes {
		args = append(args, c)
	}
	args = append(args, start, end)

	rows, err := s.db.QueryContext(ctx,
		`SELECT code, date, close, high FROM daily_kline
		 WHERE code IN (`+ph+`) AND date BETWEEN ? AND ? ORDER BY date`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]KlineLite, 0, len(codes)*8)
	for rows.Next() {
		var k KlineLite
		if err := rows.Scan(&k.Code, &k.Date, &k.Close, &k.High); err != nil {
			return nil, err
		}
		if stockcode.IsExcludedCode(k.Code) {
			continue
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// KlinesOnDate 返回某日指定代码的 OHLC。
func (s *Store) KlinesOnDate(ctx context.Context, date string, codes []string) (map[string]OHLC, error) {
	out := make(map[string]OHLC)
	if len(codes) == 0 {
		return out, nil
	}
	clean := make([]string, 0, len(codes))
	for _, c := range codes {
		if !stockcode.IsExcludedCode(c) {
			clean = append(clean, c)
		}
	}
	codes = clean
	if len(codes) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(codes)), ",")
	args := make([]any, 0, len(codes)+1)
	args = append(args, date)
	for _, c := range codes {
		args = append(args, c)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, open, high, low, close FROM daily_kline WHERE date = ? AND code IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			code string
			k    OHLC
		)
		if err := rows.Scan(&code, &k.Open, &k.High, &k.Low, &k.Close); err != nil {
			return nil, err
		}
		if stockcode.IsExcludedCode(code) {
			continue
		}
		out[code] = k
	}
	return out, rows.Err()
}
