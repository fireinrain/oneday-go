package store

import (
	"context"
	"database/sql"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// klineBatchChunk 是 IN 查询单批的代码数量上限，避免占位符超过数据库参数上限。
const klineBatchChunk = 400

// KlineCloseNext 是某只股票在指定交易日的收盘价，以及其后第一根日线的日期与开盘价。
type KlineCloseNext struct {
	Close    *float64
	NextDate *string
	NextOpen *float64
}

// KlineCloseAndNext 批量返回 codes 在 date 当天的收盘价与次日（该股下一根）日线的日期/开盘价。
//
// 替代「逐只股票读取全部历史日线再找相邻两根」的写法：只做两次批量查询（按 400 只分批）。
func (s *Store) KlineCloseAndNext(ctx context.Context, codes []string, date string) (map[string]KlineCloseNext, error) {
	out := make(map[string]KlineCloseNext, len(codes))
	codes = filterAllowedCodes(codes)
	if len(codes) == 0 {
		return out, nil
	}
	for i := 0; i < len(codes); i += klineBatchChunk {
		chunk := codes[i:minInt(i+klineBatchChunk, len(codes))]
		ph := placeholders(len(chunk))
		if err := s.fillKlineClose(ctx, chunk, ph, date, out); err != nil {
			return nil, err
		}
		if err := s.fillKlineNext(ctx, chunk, ph, date, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) fillKlineClose(ctx context.Context, chunk []string, ph, date string, out map[string]KlineCloseNext) error {
	args := make([]any, 0, len(chunk)+1)
	args = append(args, date)
	for _, c := range chunk {
		args = append(args, c)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, close FROM daily_kline WHERE date = ? AND code IN (`+ph+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		var close sql.NullFloat64
		if err := rows.Scan(&code, &close); err != nil {
			return err
		}
		if stockcode.IsExcludedCode(code) {
			continue
		}
		item := out[code]
		if close.Valid {
			v := close.Float64
			item.Close = &v
		}
		out[code] = item
	}
	return rows.Err()
}

func (s *Store) fillKlineNext(ctx context.Context, chunk []string, ph, date string, out map[string]KlineCloseNext) error {
	args := make([]any, 0, len(chunk)+1)
	for _, c := range chunk {
		args = append(args, c)
	}
	args = append(args, date)
	rows, err := s.db.QueryContext(ctx,
		`SELECT k.code, k.date, k.open
		 FROM daily_kline k
		 JOIN (
		   SELECT code, MIN(date) AS next_date
		   FROM daily_kline
		   WHERE code IN (`+ph+`) AND date > ?
		   GROUP BY code
		 ) m ON k.code = m.code AND k.date = m.next_date`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var code, nextDate string
		var open sql.NullFloat64
		if err := rows.Scan(&code, &nextDate, &open); err != nil {
			return err
		}
		if stockcode.IsExcludedCode(code) {
			continue
		}
		item := out[code]
		d := nextDate
		item.NextDate = &d
		if open.Valid {
			v := open.Float64
			item.NextOpen = &v
		}
		out[code] = item
	}
	return rows.Err()
}

// KlineMaxDate 返回某只股票在日线表中的最新日期；无数据返回空串。
func (s *Store) KlineMaxDate(ctx context.Context, code string) (string, error) {
	if stockcode.IsExcludedCode(code) {
		return "", nil
	}
	var d sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT MAX(date) FROM daily_kline WHERE code = ?`, code).Scan(&d); err != nil {
		return "", err
	}
	if !d.Valid {
		return "", nil
	}
	return d.String, nil
}

// KlineRecent 返回某只股票最近的 limit 根日线（按日期升序）。
func (s *Store) KlineRecent(ctx context.Context, code string, limit int) ([]map[string]any, error) {
	if limit <= 0 || stockcode.IsExcludedCode(code) {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM daily_kline WHERE code = ? ORDER BY date DESC LIMIT ?`, code, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	return list, nil
}

// LatestKlineMany 批量返回每只股票最新一根日线（完整列）。
func (s *Store) LatestKlineMany(ctx context.Context, codes []string) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any, len(codes))
	codes = filterAllowedCodes(codes)
	if len(codes) == 0 {
		return out, nil
	}
	for i := 0; i < len(codes); i += klineBatchChunk {
		chunk := codes[i:minInt(i+klineBatchChunk, len(codes))]
		ph := placeholders(len(chunk))
		args := make([]any, 0, len(chunk))
		for _, c := range chunk {
			args = append(args, c)
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT k.* FROM daily_kline k
			 JOIN (
			   SELECT code, MAX(date) AS max_date
			   FROM daily_kline
			   WHERE code IN (`+ph+`)
			   GROUP BY code
			 ) m ON k.code = m.code AND k.date = m.max_date`, args...)
		if err != nil {
			return nil, err
		}
		list, err := scanRows(rows)
		rows.Close()
		if err != nil {
			return nil, err
		}
		for _, r := range list {
			out[dbvalString(r["code"])] = r
		}
	}
	return out, nil
}

// filterAllowedCodes 剔除北交所/北证/新三板代码，保留其余代码顺序。
func filterAllowedCodes(codes []string) []string {
	if len(codes) == 0 {
		return codes
	}
	out := make([]string, 0, len(codes))
	for _, c := range codes {
		if c == "" || stockcode.IsExcludedCode(c) {
			continue
		}
		out = append(out, c)
	}
	return out
}
