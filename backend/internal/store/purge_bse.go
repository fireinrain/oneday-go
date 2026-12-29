package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
)

// PurgeProgressFunc 接收清理阶段名称和大致进度（0~100）。
type PurgeProgressFunc func(stage string, percent int)

// PurgeBeijingResult 是物理清理北交所/北证/新三板数据的执行结果。
type PurgeBeijingResult struct {
	TotalDeleted int64            `json:"total_deleted"`
	Tables       map[string]int64 `json:"tables"`
	Refreshed    map[string]any   `json:"refreshed"`
	// Warnings 记录事务提交后汇总重算阶段的失败项；删除本身已生效，不应误报整个清理失败。
	Warnings []string `json:"warnings,omitempty"`
}

// PurgeBeijingData 物理清理数据库中所有北交所/北证/新三板股票及直接相关内容。
//
// 清理范围：
//   - 股票代码列（code / ts_code / stock_code）匹配 4/8/92 前缀、BJ/BSE 前后缀的行；
//   - 可转债池中正股 stock_code 为北交所的行（不删除可转债自身 code）；
//   - 股票/板块名称、问财问句等文本含“北交所/北证/新三板/北京证券交易所”的行；
//   - 依赖父表的孤立子行（K 线跟踪、游戏、自选分组、问财订阅运行/入选等）；
//   - 清理后按需重算 K 线年度统计，并重算集合竞价日统计和选股快照计数。
//
// 不处理用户私有内容（users/diary/portfolio 名称/watchlist_group 名称），也不解析
// backtest_runs 等 JSON 文本块；清理过程在单事务内完成，聚合重算在提交后执行。
func (s *Store) PurgeBeijingData(ctx context.Context) (*PurgeBeijingResult, error) {
	return s.PurgeBeijingDataWithProgress(ctx, nil)
}

// PurgeBeijingDataWithProgress 与 PurgeBeijingData 相同，但会汇报阶段进度，
// 供异步清理任务前端轮询展示。删除条件优先使用索引友好的前缀范围，
// 避免对 daily_kline 等千万行大表做 TRIM/UPPER 导致的整表扫描。
func (s *Store) PurgeBeijingDataWithProgress(ctx context.Context, progress PurgeProgressFunc) (*PurgeBeijingResult, error) {
	report := func(stage string, percent int) {
		if progress != nil {
			progress(stage, percent)
		}
	}
	report("扫描数据库结构", 5)
	tables, err := s.inspectTables(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	res := &PurgeBeijingResult{
		Tables:    make(map[string]int64),
		Refreshed: make(map[string]any),
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)

	exec := func(table, where string) error {
		if !tables.hasTable(table) || where == "" {
			return nil
		}
		q := `DELETE FROM ` + s.Dialect().QuoteIdent(table) + ` WHERE ` + where
		r, err := tx.ExecContext(ctx, q)
		if err != nil {
			return fmt.Errorf("清理 %s 失败: %w", table, err)
		}
		n, _ := r.RowsAffected()
		if n > 0 {
			res.Tables[table] += n
			res.TotalDeleted += n
		}
		return nil
	}

	report("清理关联子表", 10)
	// 1. 先删依赖父表的子行，避免外键约束和孤儿记录。
	if tables.hasTable("game_session") && tables.hasColumns("game_session", "id", "code") {
		parent := `SELECT id FROM ` + s.Dialect().QuoteIdent("game_session") + ` WHERE ` + s.codeCond("code")
		for _, child := range []string{"game_step", "game_trade", "game_bar"} {
			if tables.hasColumns(child, "session_id") {
				if err := exec(child, `session_id IN (`+parent+`)`); err != nil {
					return nil, err
				}
			}
		}
	}
	if tables.hasTable("track_pool") && tables.hasColumns("track_pool", "id", "code") {
		if tables.hasColumns("track_daily", "track_id") {
			parent := `SELECT id FROM ` + s.Dialect().QuoteIdent("track_pool") + ` WHERE ` + s.codeCond("code")
			if err := exec("track_daily", `track_id IN (`+parent+`)`); err != nil {
				return nil, err
			}
		}
	}
	if tables.hasTable("watchlist") && tables.hasColumns("watchlist", "id", "code") {
		if tables.hasColumns("watchlist_group_item", "watchlist_id") {
			conds := s.codeCond("code")
			if tables.hasColumn("watchlist", "name") {
				conds += ` OR ` + s.textCond("name")
			}
			parent := `SELECT id FROM ` + s.Dialect().QuoteIdent("watchlist") + ` WHERE ` + conds
			if err := exec("watchlist_group_item", `watchlist_id IN (`+parent+`)`); err != nil {
				return nil, err
			}
		}
	}
	// 问财订阅：先删命中北交所的订阅的入选/运行，再删订阅本身；收藏与订阅问句文本一并清理。
	if tables.hasTable("wencai_subscription") && tables.hasColumns("wencai_subscription", "id", "question") {
		subConds := s.textCond("question")
		if tables.hasColumn("wencai_subscription", "name") {
			subConds += ` OR ` + s.textCond("name")
		}
		subIDs := `SELECT id FROM ` + s.Dialect().QuoteIdent("wencai_subscription") + ` WHERE ` + subConds
		if tables.hasColumns("wencai_subscription_pick", "subscription_id") {
			if err := exec("wencai_subscription_pick", `subscription_id IN (`+subIDs+`)`); err != nil {
				return nil, err
			}
		}
		if tables.hasColumns("wencai_subscription_run", "subscription_id") {
			where := `subscription_id IN (` + subIDs + `)`
			if tables.hasColumn("wencai_subscription_run", "question") {
				where += ` OR ` + s.textCond("question")
			}
			runIDs := `SELECT id FROM ` + s.Dialect().QuoteIdent("wencai_subscription_run") + ` WHERE ` + where
			if tables.hasColumns("wencai_subscription_pick", "run_id") {
				if err := exec("wencai_subscription_pick", `run_id IN (`+runIDs+`)`); err != nil {
					return nil, err
				}
			}
			if err := exec("wencai_subscription_run", where); err != nil {
				return nil, err
			}
		}
		if err := exec("wencai_subscription", subConds); err != nil {
			return nil, err
		}
	}
	if tables.hasColumns("wencai_favorite", "question") {
		if err := exec("wencai_favorite", s.textCond("question")); err != nil {
			return nil, err
		}
	}

	// 2. 通用按表清理：代码列快速前缀范围优先，再清理名称/问句文本。
	skipTables := map[string]bool{
		"schema_migrations": true, "meta": true, "users": true, "auth_session": true,
		"diary": true, "portfolio": true, "watchlist_group": true, "trade_calendar": true,
		"market_amount": true, "portfolio_nav": true, "backtest_runs": true,
		"call_auction_daily_stat": true, "kline_year_stat": true, "pick_perf_snapshot": true,
	}
	// sector_* 等表的 code 是板块代码（BK/CLS...），不能按股票前缀删除。
	sectorCodeTables := map[string]bool{
		"sector_fund_flow": true, "sector_fund_flow_cls": true, "cls_industry_board_snapshot": true,
	}
	// cb_volume_pool.code 是可转债代码，只按正股 stock_code/stock_name 清理。
	// 大表只做索引友好的快速代码清理和文本清理；小表额外做 TRIM/大小写/后缀的脏数据兜底扫描。
	names := make([]string, 0, len(tables))
	for name := range tables {
		names = append(names, name)
	}
	sort.Strings(names)
	totalTables := len(names)
	for idx, table := range names {
		if skipTables[table] || strings.HasPrefix(table, "sqlite_") {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		report("清理数据表："+table, 12+idx*48/maxInt(1, totalTables))
		cols := tables[table]
		var codeCols, textCols []string
		if table == "cb_volume_pool" {
			codeCols = []string{"stock_code"}
			textCols = []string{"stock_name", "name"}
		} else {
			codeCols = []string{"code", "ts_code", "stock_code"}
			if sectorCodeTables[table] {
				codeCols = []string{"leader_code"}
			}
			textCols = []string{"name", "question", "stock_name"}
		}

		var fastConds []string
		for _, col := range codeCols {
			if cols[col] {
				fastConds = append(fastConds, s.codeCondFast(col))
			}
		}
		if len(fastConds) > 0 {
			if err := exec(table, strings.Join(fastConds, " OR ")); err != nil {
				return nil, err
			}
		}

		var textConds []string
		for _, col := range textCols {
			if cols[col] {
				textConds = append(textConds, s.textCond(col))
			}
		}
		if len(textConds) > 0 {
			if err := exec(table, strings.Join(textConds, " OR ")); err != nil {
				return nil, err
			}
		}
		if len(fastConds) == 0 && len(textConds) == 0 {
			continue
		}

		// 小表再做一次完整的脏数据兜底（前后空白、后缀 .BJ/.BSE、大小写 BJ/BSE 前缀等）。
		// 大表（如千万行 daily_kline）跳过这一步，因为其标准 6 位代码和带交易所后缀的代码
		// 已被上面的前缀范围覆盖，避免再次触发整表扫描。
		small, err := s.tableRowCountAtMost(ctx, tx, table, 200000)
		if err != nil {
			return nil, fmt.Errorf("检查表 %s 行数失败: %w", table, err)
		}
		if !small {
			continue
		}
		var dirtyConds []string
		for _, col := range codeCols {
			if cols[col] {
				dirtyConds = append(dirtyConds, s.codeCond(col))
			}
		}
		for _, col := range textCols {
			if cols[col] {
				dirtyConds = append(dirtyConds, s.textCond(col))
			}
		}
		if len(dirtyConds) > 0 {
			if err := exec(table, strings.Join(dirtyConds, " OR ")); err != nil {
				return nil, err
			}
		}
	}

	report("提交删除事务", 62)
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// 3. 提交后重算依赖明细的汇总表。删除已提交，重算失败改为告警返回，避免误报清理失败。
	warn := func(format string, args ...any) {
		res.Warnings = append(res.Warnings, fmt.Sprintf(format, args...))
	}

	// K 线年度统计只在本次确实删除了 daily_kline 行，或汇总表里还残留北交所代码时才重算。
	// 这样反复点击清理时，不会每次都重新扫描千万行日线。
	if tables.hasTable("kline_year_stat") && tables.hasTable("kline_year_code_cnt") && tables.hasTable("daily_kline") {
		needRefresh := res.Tables["daily_kline"] > 0
		if !needRefresh {
			var dirty bool
			dirty, err = s.klineYearCodeHasExcluded(ctx)
			if err != nil {
				slog.Default().Warn("检查 K 线年度统计北交所残留失败，将执行重算", "error", err)
				needRefresh = true
			} else {
				needRefresh = dirty
			}
		}
		if !needRefresh {
			res.Refreshed["kline_year_stat"] = map[string]any{"skipped": true}
		} else {
			report("重算 K 线年度统计", 70)
			years, codeYears, rerr := s.RefreshKlineYearStat(ctx)
			if rerr != nil {
				slog.Default().Error("清理北交所后重算 K 线年度统计失败", "error", rerr)
				warn("重算 K 线年度统计失败，请稍后重试")
			} else {
				res.Refreshed["kline_year_stat"] = map[string]int{"years": years, "code_years": codeYears}
			}
			report("K 线年度统计完成", 90)
		}
	}
	if tables.hasTable("call_auction_snapshot") && tables.hasTable("call_auction_daily_stat") {
		report("重算竞价日统计", 92)
		q := s.Dialect().QuoteIdent
		rebuild := func() (int, error) {
			if _, err := s.db.ExecContext(ctx, `DELETE FROM `+q("call_auction_daily_stat")); err != nil {
				return 0, fmt.Errorf("清空竞价日统计失败: %w", err)
			}
			// 清空后直接按剩余明细分组写入，避免依赖方言特有的 upsert 语法（MySQL 不支持 ON CONFLICT）。
			insert := `INSERT INTO ` + q("call_auction_daily_stat") + `(` +
				q("date") + `, ` + q("count") + `, ` + q("avg_gap") + `, ` + q("gap_up") + `, ` +
				q("gap_down") + `, ` + q("total_amount") + `, ` + q("total_vol") + `)
				SELECT ` + q("date") + `, COUNT(*), ROUND(CAST(AVG(` + q("gap_pct") + `) AS DECIMAL(20,4)), 2),
				       SUM(CASE WHEN ` + q("gap_pct") + ` > 0 THEN 1 ELSE 0 END),
				       SUM(CASE WHEN ` + q("gap_pct") + ` < 0 THEN 1 ELSE 0 END),
				       SUM(` + q("amount") + `), SUM(` + q("vol") + `)
				FROM ` + q("call_auction_snapshot") + ` GROUP BY ` + q("date")
			if _, err := s.db.ExecContext(ctx, insert); err != nil {
				return 0, fmt.Errorf("重算竞价日统计失败: %w", err)
			}
			var days int
			if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+q("call_auction_daily_stat")).Scan(&days); err != nil {
				return 0, fmt.Errorf("读取竞价日统计失败: %w", err)
			}
			return days, nil
		}
		if days, err := rebuild(); err != nil {
			slog.Default().Error("清理北交所后重算竞价日统计失败", "error", err)
			warn("重算竞价日统计失败，请稍后重试")
		} else {
			res.Refreshed["call_auction_daily_stat"] = map[string]int{"days": days}
		}
	}
	if tables.hasTable("pick_perf_snapshot") && tables.hasColumns("pick_perf_snapshot", "signal_date", "strategy", "signal_count", "tradeable_count") &&
		tables.hasColumns("strategy_pick_perf", "signal_date", "strategy", "tradeable") {
		report("重算选股快照计数", 96)
		q := `UPDATE ` + s.Dialect().QuoteIdent("pick_perf_snapshot") + ` SET ` +
			s.Dialect().QuoteIdent("signal_count") + ` = (SELECT COUNT(*) FROM ` + s.Dialect().QuoteIdent("strategy_pick_perf") + ` p WHERE p.signal_date = pick_perf_snapshot.signal_date AND p.strategy = pick_perf_snapshot.strategy), ` +
			s.Dialect().QuoteIdent("tradeable_count") + ` = (SELECT COUNT(*) FROM ` + s.Dialect().QuoteIdent("strategy_pick_perf") + ` p WHERE p.signal_date = pick_perf_snapshot.signal_date AND p.strategy = pick_perf_snapshot.strategy AND p.tradeable = 1)`
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			slog.Default().Error("清理北交所后重算选股快照计数失败", "error", err)
			warn("重算选股快照计数失败，请稍后重试")
		} else {
			res.Refreshed["pick_perf_snapshot"] = true
		}
	}

	report("清理完成", 100)
	return res, nil
}

// tableRowCountAtMost 判断表行数是否不超过 limit；大表最多读取 limit+1 行即停止。
func (s *Store) tableRowCountAtMost(ctx context.Context, tx *sql.Tx, table string, limit int) (bool, error) {
	var n int64
	q := `SELECT COUNT(*) FROM (SELECT 1 FROM ` + s.Dialect().QuoteIdent(table) + ` LIMIT ?) AS x`
	if err := tx.QueryRowContext(ctx, q, limit+1).Scan(&n); err != nil {
		return false, err
	}
	return n <= int64(limit), nil
}

// klineYearCodeHasExcluded 检查按年票汇总表是否还残留北交所代码。
func (s *Store) klineYearCodeHasExcluded(ctx context.Context) (bool, error) {
	var one int
	q := `SELECT 1 FROM ` + s.Dialect().QuoteIdent("kline_year_code_cnt") +
		` WHERE NOT (` + notExcludedSQL("code") + `) LIMIT 1`
	err := s.db.QueryRowContext(ctx, q).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// tableColumns 是表名 → 列名集合的映射。
type tableColumns map[string]map[string]bool

func (t tableColumns) hasTable(table string) bool {
	_, ok := t[table]
	return ok
}

func (t tableColumns) hasColumn(table, col string) bool {
	return t[table][col]
}

func (t tableColumns) hasColumns(table string, cols ...string) bool {
	if !t.hasTable(table) {
		return false
	}
	for _, c := range cols {
		if !t[table][c] {
			return false
		}
	}
	return true
}

// inspectTables 按方言读取当前 schema 的表与列。
func (s *Store) inspectTables(ctx context.Context) (tableColumns, error) {
	out := make(tableColumns)
	quote := s.Dialect().QuoteIdent
	switch s.Dialect().Name() {
	case "sqlite":
		rows, err := s.db.QueryContext(ctx,
			`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
		if err != nil {
			return nil, err
		}
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return nil, err
			}
			names = append(names, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for _, name := range names {
			cols := make(map[string]bool)
			cr, err := s.db.QueryContext(ctx, `PRAGMA table_info(`+quote(name)+`)`)
			if err != nil {
				return nil, err
			}
			for cr.Next() {
				var (
					cid       int
					colName   string
					colType   string
					notNull   int
					dfltValue sql.NullString
					pk        int
				)
				if err := cr.Scan(&cid, &colName, &colType, &notNull, &dfltValue, &pk); err != nil {
					cr.Close()
					return nil, err
				}
				cols[colName] = true
			}
			cr.Close()
			if err := cr.Err(); err != nil {
				return nil, err
			}
			out[name] = cols
		}
	case "mysql":
		rows, err := s.db.QueryContext(ctx,
			`SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = DATABASE() ORDER BY table_name, ordinal_position`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var table, col string
			if err := rows.Scan(&table, &col); err != nil {
				return nil, err
			}
			if out[table] == nil {
				out[table] = make(map[string]bool)
			}
			out[table][col] = true
		}
		return out, rows.Err()
	case "postgres":
		rows, err := s.db.QueryContext(ctx,
			`SELECT table_name, column_name FROM information_schema.columns
			 WHERE table_schema = current_schema() ORDER BY table_name, ordinal_position`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var table, col string
			if err := rows.Scan(&table, &col); err != nil {
				return nil, err
			}
			if out[table] == nil {
				out[table] = make(map[string]bool)
			}
			out[table][col] = true
		}
		return out, rows.Err()
	default:
		return nil, fmt.Errorf("不支持的数据库方言: %s", s.Dialect().Name())
	}
	return out, nil
}

// codeCondFast 返回索引友好的北交所代码条件：直接对原始列做前缀范围比较，
// 不套 TRIM/UPPER、不使用前导模糊 LIKE，便于 SQLite 主键/索引走范围扫描。
func (s *Store) codeCondFast(col string) string {
	q := s.Dialect().QuoteIdent(col)
	return `((` + q + ` >= '4' AND ` + q + ` < '5') OR (` + q + ` >= '8' AND ` + q + ` < '9')` +
		` OR (` + q + ` >= '92' AND ` + q + ` < '93')` +
		` OR (` + q + ` >= 'BJ' AND ` + q + ` < 'BK') OR (` + q + ` >= 'BSE' AND ` + q + ` < 'BSF')` +
		` OR (` + q + ` >= 'bj' AND ` + q + ` < 'bk') OR (` + q + ` >= 'bse' AND ` + q + ` < 'bsf'))`
}

// codeCond 返回判定股票代码属于北交所/北证/新三板的 SQL 条件（兼容脏数据，供小表兜底）。
func (s *Store) codeCond(col string) string {
	c := `TRIM(` + s.Dialect().QuoteIdent(col) + `)`
	u := `UPPER(` + c + `)`
	return `(` + c + ` LIKE '4%' OR ` + c + ` LIKE '8%' OR ` + c + ` LIKE '92%'` +
		` OR ` + u + ` LIKE '%.BJ' OR ` + u + ` LIKE '%.BSE'` +
		` OR ` + u + ` LIKE 'BJ%' OR ` + u + ` LIKE 'BSE%'` +
		` OR ` + c + ` LIKE '%北交所%' OR ` + c + ` LIKE '%北证%' OR ` + c + ` LIKE '%新三板%')`
}

// textCond 返回判定文本含北交所/北证/新三板内容的 SQL 条件。
func (s *Store) textCond(col string) string {
	c := `TRIM(` + s.Dialect().QuoteIdent(col) + `)`
	return `(` + c + ` LIKE '%北交所%' OR ` + c + ` LIKE '%北证%' OR ` + c + ` LIKE '%新三板%' OR ` + c + ` LIKE '%北京证券交易所%')`
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
