package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// TrackFilter 是跟踪池筛选条件。
type TrackFilter struct {
	Status   string
	MinDays  *int
	MaxDays  *int
	Industry string
	SortBy   string
	SortDir  string
	View     string
}

var trackTerminalStatuses = map[string]bool{"exited": true, "expired": true}

// trackSortColumns 是允许排序的列（禁止外部输入拼进 SQL）。
var trackSortColumns = map[string]bool{
	"entry_score": true, "pull_pct": true, "vol_ratio": true,
	"days_since_zt": true, "zt_amount": true, "zt_consecutive": true,
	"created_at": true, "zt_date": true,
}

// TrackPool 返回跟踪池列表。
//
// 默认过滤终态（exited/expired）；显式传终态 status 时放开过滤。
// view="todo" 且未显式指定 status 时，只保留「今天能动手」的票。
func (s *Store) TrackPool(ctx context.Context, f TrackFilter) ([]map[string]any, error) {
	clauses := make([]string, 0, 7)
	args := make([]any, 0, 6)
	clauses = append(clauses, notExcludedSQL("code"))

	if !trackTerminalStatuses[f.Status] {
		clauses = append(clauses, "status NOT IN ('exited','expired')")
	}
	if f.Status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, f.Status)
	}
	if f.MinDays != nil {
		clauses = append(clauses, "days_since_zt >= ?")
		args = append(args, *f.MinDays)
	}
	if f.MaxDays != nil {
		clauses = append(clauses, "days_since_zt <= ?")
		args = append(args, *f.MaxDays)
	}
	if f.Industry != "" {
		clauses = append(clauses, "zt_industry = ?")
		args = append(args, f.Industry)
	}
	view := f.View
	if view == "" {
		view = "todo"
	}
	if view == "todo" && f.Status == "" {
		clauses = append(clauses, `(status = 'ready'
			OR (status = 'pulling_back' AND support_low > 0 AND latest_close <= support_low * 1.05)
			OR (status = 'watching' AND days_since_zt <= 1))`)
	}

	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	col := f.SortBy
	if !trackSortColumns[col] {
		col = "entry_score"
	}
	dir := "DESC"
	if strings.ToLower(f.SortDir) == "asc" {
		dir = "ASC"
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM track_pool`+where+` ORDER BY `+col+` `+dir+`, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// TrackByID 返回单条跟踪记录；不存在返回 nil。
func (s *Store) TrackByID(ctx context.Context, id int64) (map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM track_pool WHERE id = ? AND `+notExcludedSQL("code"), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// TrackDaily 返回某跟踪记录的逐日明细（按日期升序）。
func (s *Store) TrackDaily(ctx context.Context, id int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM track_daily WHERE track_id = ? ORDER BY date`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// UpdateTrackPool 更新白名单字段并刷新 updated_at。
func (s *Store) UpdateTrackPool(ctx context.Context, id int64, fields map[string]any) error {
	allowed := map[string]bool{
		"status": true, "exit_reason": true, "exit_date": true, "meta_json": true,
		"entry_signal": true, "entry_score": true, "entry_price": true, "entry_stop": true,
		"entry_confirm": true, "support_level": true, "pull_pct": true, "vol_ratio": true,
		"avg_vol_ratio": true, "latest_date": true, "latest_close": true,
		"days_since_zt": true,
	}
	sets := make([]string, 0, len(fields)+1)
	args := make([]any, 0, len(fields)+2)
	for k, v := range fields {
		if allowed[k] {
			sets = append(sets, k+" = ?")
			args = append(args, v)
		}
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = ?")
	args = append(args, s.now().Format("2006-01-02T15:04:05"), id)
	_, err := s.db.ExecContext(ctx,
		`UPDATE track_pool SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	return err
}

// RemoveTrackPool 与旧实现一致：标记为 exited/manual（真正删除由 purge 完成）。
func (s *Store) RemoveTrackPool(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE track_pool SET status = 'exited', exit_reason = 'manual', exit_date = ?, updated_at = ?
		 WHERE id = ?`,
		s.now().Format("20060102"), s.now().Format("2006-01-02T15:04:05"), id)
	return err
}

// TrackSummary 返回近 days 个交易日的跟踪概况（口径与原实现一致）。
func (s *Store) TrackSummary(ctx context.Context, days int) (map[string]any, error) {
	const window = `days_since_zt <= ?`

	var (
		total, watching, pulling, ready, entered, exited, expired sql.NullInt64
		avgPull, avgScore                                         sql.NullFloat64
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		 SUM(CASE WHEN status='watching' THEN 1 ELSE 0 END),
		 SUM(CASE WHEN status='pulling_back' THEN 1 ELSE 0 END),
		 SUM(CASE WHEN status='ready' THEN 1 ELSE 0 END),
		 SUM(CASE WHEN status='entered' THEN 1 ELSE 0 END),
		 SUM(CASE WHEN status='exited' THEN 1 ELSE 0 END),
		 SUM(CASE WHEN status='expired' THEN 1 ELSE 0 END),
		 AVG(CASE WHEN status IN ('pulling_back','ready') THEN pull_pct END),
		 AVG(CASE WHEN status='ready' AND entry_score IS NOT NULL THEN entry_score END)
		FROM track_pool WHERE `+window+` AND `+notExcludedSQL("code"), days).Scan(
		&total, &watching, &pulling, &ready, &entered, &exited, &expired, &avgPull, &avgScore)
	if err != nil {
		return nil, err
	}

	var confirmed, wins sql.NullInt64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM track_pool WHERE `+window+` AND status IN ('entered','exited') AND `+notExcludedSQL("code"),
		days).Scan(&confirmed); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM track_pool WHERE `+window+` AND status='exited'
		 AND exit_reason IN ('take_profit','trailing_stop') AND `+notExcludedSQL("code"), days).Scan(&wins); err != nil {
		return nil, err
	}

	var hitRate any
	if confirmed.Int64 > 0 {
		hitRate = numutil.Round(float64(wins.Int64)/float64(confirmed.Int64)*100, 1)
	}
	var avgPullAny, avgScoreAny any
	if avgPull.Valid {
		avgPullAny = avgPull.Float64
	}
	if avgScore.Valid {
		avgScoreAny = numutil.Round(avgScore.Float64, 1)
	}
	return map[string]any{
		"total": total.Int64, "watching": watching.Int64, "pulling_back": pulling.Int64,
		"ready": ready.Int64, "entered": entered.Int64, "exited": exited.Int64,
		"expired": expired.Int64, "avg_pull_pct": avgPullAny, "hit_rate": hitRate,
		"avg_entry_score": avgScoreAny, "window_days": days,
	}, nil
}

// PurgeTrackDead 硬删除三类废票及其 track_daily 明细。
//
// 1. 终态（exited/expired）；
// 2. 超期（days_since_zt > days）；
// 3. 空头排列（days>=4 且最新一根同时跌破 MA5/MA10）。
//
// dryRun=true 只统计不删除（默认）。返回
// {dry_run,total,daily,by_rule,deleted}。
func (s *Store) PurgeTrackDead(ctx context.Context, days int, dryRun bool) (map[string]any, error) {
	rules := []struct {
		name string
		cond string
	}{
		{"terminal", "status IN ('exited','expired')"},
		{"overdue", "status NOT IN ('exited','expired') AND days_since_zt > " + strconv.Itoa(days)},
		{"bearish", "status NOT IN ('exited','expired') AND days_since_zt >= 4 AND days_since_zt <= " +
			strconv.Itoa(days) + ` AND id IN (SELECT d.track_id FROM track_daily d
			WHERE d.above_ma5 = 0 AND d.above_ma10 = 0
			AND d.date = (SELECT MAX(d2.date) FROM track_daily d2 WHERE d2.track_id = d.track_id))`},
	}

	byRule := make(map[string]int, len(rules))
	total := 0
	conds := make([]string, 0, len(rules))
	for i := range rules {
		rules[i].cond = "(" + rules[i].cond + ") AND " + notExcludedSQL("code")
	}
	for _, r := range rules {
		var n int
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM track_pool WHERE `+r.cond).Scan(&n); err != nil {
			return nil, err
		}
		byRule[r.name] = n
		total += n
		conds = append(conds, "("+r.cond+")")
	}
	all := strings.Join(conds, " OR ")

	var daily int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM track_daily WHERE track_id IN (SELECT id FROM track_pool WHERE `+all+`)`).Scan(&daily); err != nil {
		return nil, err
	}

	out := map[string]any{
		"dry_run": dryRun, "total": total, "daily": daily, "by_rule": byRule, "deleted": 0,
	}
	if dryRun || total == 0 {
		return out, nil
	}

	// 先取命中的 ID 再删除。
	// 原实现先删 track_daily、再按同一条件删 track_pool，导致「空头排列」
	// 的条件在第二步已不成立（明细刚被删），该行会残留（D-020 修正）。
	idRows, err := s.db.QueryContext(ctx, `SELECT id FROM track_pool WHERE `+all)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, total)
	for idRows.Next() {
		var id int64
		if err := idRows.Scan(&id); err != nil {
			idRows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := idRows.Err(); err != nil {
		idRows.Close()
		return nil, err
	}
	idRows.Close()
	if len(ids) == 0 {
		return out, nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM track_daily WHERE track_id IN (`+placeholders+`)`, args...); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM track_pool WHERE id IN (`+placeholders+`)`, args...); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	out["deleted"] = len(ids)
	return out, nil
}

// trackPoolColumns 是 track_pool 可写列白名单。
var trackPoolColumns = map[string]bool{
	"code": true, "name": true, "zt_date": true, "zt_close": true, "zt_open": true,
	"zt_low": true, "zt_volume": true, "zt_amount": true, "zt_turnover": true,
	"zt_consecutive": true, "zt_first_seal": true, "zt_break_count": true, "zt_industry": true,
	"support_close": true, "support_half": true, "support_open": true, "support_low": true,
	"status": true, "days_since_zt": true, "latest_date": true, "latest_close": true,
	"pull_pct": true, "vol_ratio": true, "avg_vol_ratio": true, "support_level": true,
	"entry_signal": true, "entry_score": true, "entry_price": true, "entry_stop": true,
	"entry_confirm": true, "exit_date": true, "exit_reason": true, "meta_json": true,
	"created_at": true, "updated_at": true,
}

// TrackByCodeZT 返回 (code, zt_date) 对应记录；不存在返回 nil。
func (s *Store) TrackByCodeZT(ctx context.Context, code, ztDate string) (map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM track_pool WHERE code = ? AND zt_date = ? LIMIT 1`, code, ztDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// KlineRange 返回某票 [start, end] 的日线（升序）。
func (s *Store) KlineRange(ctx context.Context, code, start, end string) ([]map[string]any, error) {
	if stockcode.IsExcludedCode(code) {
		return []map[string]any{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM daily_kline WHERE code = ? AND date BETWEEN ? AND ? ORDER BY date`,
		code, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// TrackExistingCodes 返回某日已入池的股票代码集合。
func (s *Store) TrackExistingCodes(ctx context.Context, ztDate string) (map[string]bool, error) {
	rows, err := s.queryStrings(ctx, `SELECT code FROM track_pool WHERE zt_date = ?`, ztDate)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, c := range rows {
		out[c] = true
	}
	return out, nil
}

// AddTrackPools 批量插入跟踪记录；同 (code, zt_date) 已存在的行保持原值，返回新写入行数。
func (s *Store) AddTrackPools(ctx context.Context, rows []map[string]any) (int, error) {
	rows = filterExcludedStockRows(rows, "code")
	if len(rows) == 0 {
		return 0, nil
	}
	now := s.now().Format("2006-01-02T15:04:05")
	for _, r := range rows {
		if _, ok := r["created_at"]; !ok {
			r["created_at"] = now
		}
		if _, ok := r["updated_at"]; !ok {
			r["updated_at"] = now
		}
	}
	if err := s.insertIgnoreGrouped(ctx, "track_pool", []string{"code", "zt_date"}, trackPoolColumns, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// AddTrackPool 插入一行跟踪记录；同 (code, zt_date) 已存在时返回 0。
func (s *Store) AddTrackPool(ctx context.Context, row map[string]any) (int64, error) {
	code, _ := row["code"].(string)
	if isExcludedCodeValue(code) {
		return 0, fmt.Errorf("已按规则排除北交所/北证/新三板股票")
	}
	ztDate, _ := row["zt_date"].(string)
	var existing int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM track_pool WHERE code = ? AND zt_date = ?`, code, ztDate).Scan(&existing)
	if err == nil {
		return 0, nil
	}
	if !isNotFound(err) {
		return 0, err
	}

	row["created_at"] = s.now().Format("2006-01-02T15:04:05")
	row["updated_at"] = row["created_at"]

	cols := make([]string, 0, len(row))
	ph := make([]string, 0, len(row))
	args := make([]any, 0, len(row))
	for k, v := range row {
		if !trackPoolColumns[k] {
			continue
		}
		cols = append(cols, k)
		ph = append(ph, "?")
		args = append(args, v)
	}
	return s.insertID(ctx, s.db,
		`INSERT INTO track_pool(`+strings.Join(cols, ", ")+`) VALUES(`+strings.Join(ph, ", ")+`)`, args...)
}

// DistinctTrackZTDates 返回已入过池的涨停日集合。
func (s *Store) DistinctTrackZTDates(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx, `SELECT DISTINCT zt_date FROM track_pool WHERE zt_date IS NOT NULL`)
}

// trackDailyColumns 是 track_daily 可写列白名单。
var trackDailyColumns = map[string]bool{
	"track_id": true, "date": true, "day_index": true,
	"open": true, "high": true, "low": true, "close": true,
	"volume": true, "amount": true, "turnover": true,
	"pull_pct": true, "vol_ratio": true, "above_support": true,
	"lower_shadow": true, "is_doji": true, "is_staple": true,
	"above_ma5": true, "above_ma10": true, "is_fib_window": true,
}

// SaveTrackDaily 按 (track_id, date) 幂等写入跟踪明细。
func (s *Store) SaveTrackDaily(ctx context.Context, rows []map[string]any) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTx(tx)

	for _, row := range rows {
		cols := make([]string, 0, len(row))
		ph := make([]string, 0, len(row))
		args := make([]any, 0, len(row))
		for k, v := range row {
			if !trackDailyColumns[k] {
				continue
			}
			cols = append(cols, k)
			ph = append(ph, "?")
			args = append(args, v)
		}
		var updates []string
		for _, k := range cols {
			if k == "track_id" || k == "date" {
				continue
			}
			updates = append(updates, k+" = excluded."+k)
		}
		query := `INSERT INTO track_daily(` + strings.Join(cols, ", ") + `) VALUES(` + strings.Join(ph, ", ") + `)
			ON CONFLICT(track_id, date) DO UPDATE SET ` + strings.Join(updates, ", ")
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PickPerfFilter 是选股收益明细筛选。
type PickPerfFilter struct {
	Start, End, Strategy, SignalDate string
	OnlyDone, OnlyTradeable          bool
}

func (f PickPerfFilter) where() (string, []any) {
	clauses := make([]string, 0, 7)
	args := make([]any, 0, 6)
	clauses = append(clauses, notExcludedSQL("code"))
	if f.Start != "" {
		clauses = append(clauses, "signal_date >= ?")
		args = append(args, f.Start)
	}
	if f.End != "" {
		clauses = append(clauses, "signal_date <= ?")
		args = append(args, f.End)
	}
	if f.Strategy != "" {
		clauses = append(clauses, "strategy = ?")
		args = append(args, f.Strategy)
	}
	if f.SignalDate != "" {
		clauses = append(clauses, "signal_date = ?")
		args = append(args, f.SignalDate)
	}
	if f.OnlyDone {
		clauses = append(clauses, "status = 'done'")
	}
	if f.OnlyTradeable {
		clauses = append(clauses, "tradeable = 1")
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// CountPickPerf 返回明细总数。
func (s *Store) CountPickPerf(ctx context.Context, f PickPerfFilter) (int, error) {
	where, args := f.where()
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM strategy_pick_perf`+where, args...).Scan(&n)
	return n, err
}

// ListPickPerf 返回明细（signal_date 升序、同日策略、评分降序）。
func (s *Store) ListPickPerf(ctx context.Context, f PickPerfFilter, limit, offset int) ([]map[string]any, error) {
	where, args := f.where()
	args = append(args, limit, max(0, offset))
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM strategy_pick_perf`+where+
			` ORDER BY signal_date, strategy, COALESCE(score, -1e9) DESC, code LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// PickPerfSnapshots 返回某信号日各策略的跑批留痕。
func (s *Store) PickPerfSnapshots(ctx context.Context, date string) (map[string]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM pick_perf_snapshot WHERE signal_date = ?`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]any, len(list))
	for _, r := range list {
		out[dbvalKey(r["strategy"])] = r
	}
	return out, nil
}

func dbvalKey(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
