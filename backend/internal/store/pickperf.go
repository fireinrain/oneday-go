package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

var pickCombos = []string{"r_oo", "r_oc", "r_co", "r_cc"}

// PickPerfSummary 按策略聚合四种买卖组合的毛收益与净收益。
func (s *Store) PickPerfSummary(ctx context.Context, start, end string, onlyTradeable bool) ([]map[string]any, error) {
	clauses := []string{"status = 'done'", notExcludedSQL("code")}
	args := make([]any, 0, 2)
	if start != "" {
		clauses = append(clauses, "signal_date >= ?")
		args = append(args, start)
	}
	if end != "" {
		clauses = append(clauses, "signal_date <= ?")
		args = append(args, end)
	}
	if onlyTradeable {
		clauses = append(clauses, "tradeable = 1 AND COALESCE(untradable,0) = 0")
	}

	var sel strings.Builder
	sel.WriteString("strategy, COUNT(*) AS total_rows")
	for _, c := range pickCombos {
		net := "n_" + c[2:]
		fmt.Fprintf(&sel, `,
			COUNT(%[1]s) AS n_%[1]s, AVG(%[1]s) AS avg_%[1]s,
			SUM(CASE WHEN %[1]s > 0 THEN 1 ELSE 0 END) AS win_%[1]s,
			MAX(%[1]s) AS best_%[1]s, MIN(%[1]s) AS worst_%[1]s,
			AVG(%[2]s) AS net_%[1]s`, c, net)
	}
	sel.WriteString(", COUNT(DISTINCT signal_date) AS days, COUNT(DISTINCT " +
		s.Dialect().Concat("signal_date", "':'", "code") + ") AS unique_pairs")

	rows, err := s.db.QueryContext(ctx,
		`SELECT `+sel.String()+` FROM strategy_pick_perf WHERE `+strings.Join(clauses, " AND ")+
			` GROUP BY strategy ORDER BY strategy`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type combo struct {
		n                          sql.NullInt64
		avg, net, win, best, worst sql.NullFloat64
	}
	out := make([]map[string]any, 0)
	for rows.Next() {
		var (
			strategy               string
			totalRows, days, pairs int64
			combos                 [4]combo
		)
		dest := []any{&strategy, &totalRows}
		for i := range combos {
			dest = append(dest, &combos[i].n, &combos[i].avg, &combos[i].win,
				&combos[i].best, &combos[i].worst, &combos[i].net)
		}
		dest = append(dest, &days, &pairs)
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}

		item := map[string]any{
			"strategy":     strategy,
			"total_rows":   totalRows,
			"unique_pairs": pairs,
			"days":         days,
			"sample_ok":    pairs >= 30,
		}
		for i, c := range pickCombos {
			item[c] = comboView(combos[i].n.Int64, combos[i].avg, combos[i].net,
				combos[i].win, combos[i].best, combos[i].worst)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func comboView(n int64, avg, net, win, best, worst sql.NullFloat64) map[string]any {
	out := map[string]any{"n": n, "avg": nil, "net": nil, "win_rate": nil, "best": nil, "worst": nil}
	if n == 0 {
		return out
	}
	if avg.Valid {
		out["avg"] = numutil.Round(avg.Float64, 3)
	}
	if net.Valid {
		out["net"] = numutil.Round(net.Float64, 3)
	}
	if win.Valid {
		out["win_rate"] = numutil.Round(win.Float64/float64(n)*100, 1)
	}
	if best.Valid {
		out["best"] = numutil.Round(best.Float64, 2)
	}
	if worst.Valid {
		out["worst"] = numutil.Round(worst.Float64, 2)
	}
	return out
}

// PickPerfOverlap 返回策略两两重叠度（可买信号口径）。
func (s *Store) PickPerfOverlap(ctx context.Context, start, end string) ([]map[string]any, error) {
	base := []string{"a.status = 'done'", "a.tradeable = 1", "COALESCE(a.untradable,0) = 0",
		"b.status = 'done'", "b.tradeable = 1", "COALESCE(b.untradable,0) = 0",
		notExcludedSQL("a.code"), notExcludedSQL("b.code")}
	singleClauses := []string{"status = 'done'", "tradeable = 1", "COALESCE(untradable,0) = 0",
		notExcludedSQL("code")}
	args := make([]any, 0, 2)
	if start != "" {
		base = append(base, "a.signal_date >= ?")
		singleClauses = append(singleClauses, "signal_date >= ?")
		args = append(args, start)
	}
	if end != "" {
		base = append(base, "a.signal_date <= ?")
		singleClauses = append(singleClauses, "signal_date <= ?")
		args = append(args, end)
	}
	// 重叠查询的两组参数分别按 a/b 前缀拼接。
	ovArgs := make([]any, 0, 4)
	if start != "" {
		ovArgs = append(ovArgs, start, start)
	}
	if end != "" {
		ovArgs = append(ovArgs, end, end)
	}

	// both 是 PG / MySQL 的保留字，必须按方言引用。
	bothCol := s.Dialect().QuoteIdent("both")
	rows, err := s.db.QueryContext(ctx,
		`SELECT a.strategy AS s1, b.strategy AS s2, COUNT(*) AS `+bothCol+`
		 FROM strategy_pick_perf a JOIN strategy_pick_perf b
		   ON a.signal_date = b.signal_date AND a.code = b.code AND a.strategy < b.strategy
		 WHERE `+strings.Join(base, " AND ")+`
		 GROUP BY a.strategy, b.strategy ORDER BY `+bothCol+` DESC, a.strategy, b.strategy`, ovArgs...)
	if err != nil {
		return nil, err
	}
	type pair struct {
		s1, s2 string
		both   int
	}
	pairs := make([]pair, 0)
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.s1, &p.s2, &p.both); err != nil {
			rows.Close()
			return nil, err
		}
		pairs = append(pairs, p)
	}
	rows.Close()

	singles := make(map[string]int)
	singleRows, err := s.db.QueryContext(ctx,
		`SELECT strategy, COUNT(DISTINCT `+s.Dialect().Concat("signal_date", "':'", "code")+`) AS n
		 FROM strategy_pick_perf WHERE `+strings.Join(singleClauses, " AND ")+` GROUP BY strategy`,
		args...)
	if err != nil {
		return nil, err
	}
	for singleRows.Next() {
		var name string
		var n int
		if err := singleRows.Scan(&name, &n); err != nil {
			singleRows.Close()
			return nil, err
		}
		singles[name] = n
	}
	singleRows.Close()

	out := make([]map[string]any, 0, len(pairs))
	for _, p := range pairs {
		baseN := singles[p.s1]
		if singles[p.s2] < baseN {
			baseN = singles[p.s2]
		}
		if baseN == 0 {
			baseN = 1
		}
		out = append(out, map[string]any{
			"s1": p.s1, "s2": p.s2, "both": p.both,
			"n1": singles[p.s1], "n2": singles[p.s2],
			"pct": numutil.Round(float64(p.both)/float64(baseN)*100, 1),
		})
	}
	return out, nil
}

// PickPerfDates 返回已有统计的信号日（升序）。
func (s *Store) PickPerfDates(ctx context.Context) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT DISTINCT signal_date FROM strategy_pick_perf WHERE `+notExcludedSQL("code")+` ORDER BY signal_date`)
}

// PickPerfCounts 返回区间内总数/已结算/待结算。
func (s *Store) PickPerfCounts(ctx context.Context, start, end string, onlyTradeable bool) (map[string]int, error) {
	f := PickPerfFilter{Start: start, End: end, OnlyTradeable: onlyTradeable}
	where, args := f.where()
	var n, done sql.NullInt64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), SUM(CASE WHEN status='done' THEN 1 ELSE 0 END)
		 FROM strategy_pick_perf`+where, args...).Scan(&n, &done); err != nil {
		return nil, err
	}
	return map[string]int{
		"rows": int(n.Int64), "done": int(done.Int64), "pending": int(n.Int64 - done.Int64),
	}, nil
}

// PendingPickPerfReasonCounts 按原因统计 pending 行（外加 done 总量）。
func (s *Store) PendingPickPerfReasonCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT status, COALESCE(pending_reason,'') AS reason, COUNT(*) AS n
		 FROM strategy_pick_perf WHERE `+notExcludedSQL("code")+` GROUP BY status, reason`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]int)
	for rows.Next() {
		var status, reason string
		var n int
		if err := rows.Scan(&status, &reason, &n); err != nil {
			return nil, err
		}
		if status == "done" {
			out["done"] += n
			continue
		}
		if reason == "" {
			reason = "unknown"
		}
		out[reason] += n
	}
	return out, rows.Err()
}

// NextOpenDays 返回 date 之后 n 个交易日（升序，以 trade_calendar 为准）。
// 日历未覆盖时返回已找到的部分（与原实现一致）。
func (s *Store) NextOpenDays(ctx context.Context, date string, n int) ([]string, error) {
	if date == "" || n <= 0 {
		return nil, nil
	}
	start, err := timeutil.ParseDate(date)
	if err != nil {
		return nil, nil
	}
	out := make([]string, 0, n)
	for i := 1; i <= 40; i++ {
		d := start.AddDate(0, 0, i)
		open, err := s.IsTradingDay(ctx, d.Format(timeutil.DateLayout))
		if err != nil {
			return nil, err
		}
		if open == nil {
			break
		}
		if *open {
			out = append(out, d.Format(timeutil.DateLayout))
			if len(out) == n {
				break
			}
		}
	}
	return out, nil
}

var pickPerfColumns = map[string]bool{
	"signal_date": true, "strategy": true, "code": true, "name": true, "mode": true,
	"score": true, "tradeable": true, "cycle": true, "meta_json": true,
	"buy_date": true, "sell_date": true, "open_1": true, "close_1": true,
	"open_2": true, "close_2": true, "r_oo": true, "r_oc": true, "r_co": true, "r_cc": true,
	"n_oo": true, "n_oc": true, "n_co": true, "n_cc": true, "untradable": true,
	"pending_reason": true, "status": true, "created_at": true, "updated_at": true,
}

// UpsertPickPerf 按 (signal_date, strategy, code) 幂等写入，返回行数。
func (s *Store) UpsertPickPerf(ctx context.Context, rows []map[string]any) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	clean := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if isExcludedRowCode(r) {
			continue
		}
		clean = append(clean, r)
	}
	rows = clean
	if len(rows) == 0 {
		return 0, nil
	}
	now := s.now().In(timeutil.CN).Format("2006-01-02T15:04:05")
	for _, r := range rows {
		r["updated_at"] = now
		if _, ok := r["created_at"]; !ok {
			r["created_at"] = now
		}
	}
	if err := s.upsertGrouped(ctx, "strategy_pick_perf",
		[]string{"signal_date", "strategy", "code"}, pickPerfColumns, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

var pickSnapshotColumns = map[string]bool{
	"signal_date": true, "strategy": true, "cycle": true, "signal_count": true,
	"tradeable_count": true, "empty_reason": true, "env_json": true,
	"created_at": true, "updated_at": true,
}

// UpsertPickPerfSnapshots 按 (signal_date, strategy) 幂等写入跑批留痕。
func (s *Store) UpsertPickPerfSnapshots(ctx context.Context, rows []map[string]any) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	now := s.now().In(timeutil.CN).Format("2006-01-02T15:04:05")
	for _, r := range rows {
		r["updated_at"] = now
		if _, ok := r["created_at"]; !ok {
			r["created_at"] = now
		}
	}
	if err := s.upsertGrouped(ctx, "pick_perf_snapshot",
		[]string{"signal_date", "strategy"}, pickSnapshotColumns, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// PendingPickPerfDatesBefore 返回 cutoff 之前仍 pending、且不是在等未来 T+2 的信号日。
func (s *Store) PendingPickPerfDatesBefore(ctx context.Context, cutoff string) ([]string, error) {
	return s.queryStrings(ctx,
		`SELECT DISTINCT signal_date FROM strategy_pick_perf
		 WHERE status = 'pending' AND signal_date < ?
		   AND COALESCE(pending_reason,'') <> 'awaiting_date' AND `+notExcludedSQL("code")+`
		 ORDER BY signal_date`, cutoff)
}

// upsertGrouped 按列集合分组做批量 upsert（未提供的列在冲突时保持原值）。
func (s *Store) upsertGrouped(ctx context.Context, table string, conflict []string,
	allowed map[string]bool, rows []map[string]any) error {
	return s.groupedWrite(ctx, table, conflict, allowed, rows, false)
}

// insertIgnoreGrouped 按列集合分组做批量插入，冲突的行保持原值不变。
func (s *Store) insertIgnoreGrouped(ctx context.Context, table string, conflict []string,
	allowed map[string]bool, rows []map[string]any) error {
	return s.groupedWrite(ctx, table, conflict, allowed, rows, true)
}

func (s *Store) groupedWrite(ctx context.Context, table string, conflict []string,
	allowed map[string]bool, rows []map[string]any, ignoreConflict bool) error {
	if len(rows) == 0 {
		return nil
	}

	groups := make(map[string][]map[string]any)
	keys := make([]string, 0)
	for _, r := range rows {
		cols := make([]string, 0, len(r))
		for k := range r {
			if allowed[k] {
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
		return err
	}
	defer rollbackTx(tx)

	conflictSet := make(map[string]bool, len(conflict))
	for _, c := range conflict {
		conflictSet[c] = true
	}
	for _, key := range keys {
		cols := strings.Split(key, ",")
		if len(cols) == 0 {
			continue
		}
		updates := make([]string, 0, len(cols))
		if !ignoreConflict {
			for _, c := range cols {
				if !conflictSet[c] {
					updates = append(updates, c)
				}
			}
		}
		ph := "(" + strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",") + ")"
		batch := groups[key]
		const chunk = 400
		for start := 0; start < len(batch); start += chunk {
			end := start + chunk
			if end > len(batch) {
				end = len(batch)
			}
			values := make([]string, 0, end-start)
			args := make([]any, 0, (end-start)*len(cols))
			for _, r := range batch[start:end] {
				values = append(values, ph)
				for _, c := range cols {
					args = append(args, r[c])
				}
			}
			query := `INSERT INTO ` + table + `(` + strings.Join(cols, ", ") + `) VALUES ` +
				strings.Join(values, ",")
			if len(updates) > 0 || ignoreConflict {
				query += " " + s.Dialect().UpsertSuffix(conflict, updates)
			}
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
