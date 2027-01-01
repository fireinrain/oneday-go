package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"
)

// baselineVersion 是原 Python 项目 schema 的快照。
// 对已存在业务表的旧库，直接记为已应用，而不是重复执行建表。
const (
	baselineVersion              = "0001_baseline.sql"
	wencaiSubscriptionsMigration = "0003_wencai_subscriptions.sql"
	ntHistoryCostV2Migration     = "0006_nationaltm_history_cost_v2.sql"
	wencaiGlobalScopeMigration   = "0007_wencai_global_scope.sql"
)

var wencaiTables = []string{
	"wencai_favorite",
	"wencai_subscription",
	"wencai_subscription_run",
	"wencai_subscription_pick",
}

// Migrate 按 SQLite 方言执行迁移。
func Migrate(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	return MigrateDialect(ctx, db, fsys, SQLiteDialect())
}

// MigrateDialect 按指定方言执行迁移。
//
// 每个迁移在独立事务中执行，并记录到 schema_migrations。
// 对已由 Python 项目初始化的数据库（存在 meta 表），基线迁移只做登记。
func MigrateDialect(ctx context.Context, db *sql.DB, fsys fs.FS, d Dialect) error {
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    VARCHAR(191) PRIMARY KEY,
			applied_at VARCHAR(64) NOT NULL
		)`); err != nil {
		return fmt.Errorf("创建 schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return fmt.Errorf("读取迁移目录: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		applied, err := migrationApplied(ctx, db, name)
		if err != nil {
			return err
		}
		if applied {
			continue
		}

		if name == baselineVersion {
			legacy, err := tableExists(ctx, db, d, "meta")
			if err != nil {
				return err
			}
			if legacy {
				// 旧库已有完整 schema，只登记基线，避免重复建表。
				if err := recordMigration(ctx, db, name); err != nil {
					return err
				}
				continue
			}
		}

		// Python 项目与 Go 共用 stock.db 时，Python 可能先一步建出问财四张表
		// （旧版带 user_id，或单租户改造后不再带 user_id）。此时 0003 的
		// CREATE INDEX ... (user_id) / 0007 的 DROP COLUMN user_id 都不能再直接执行；
		// 表结构已经存在时按“已应用”登记，由现有数据继续供业务使用。
		handled, err := adoptExistingSchema(ctx, db, d, name)
		if err != nil {
			return err
		}
		if handled {
			if err := recordMigration(ctx, db, name); err != nil {
				return err
			}
			continue
		}

		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("读取迁移 %s: %w", name, err)
		}
		if err := applyMigration(ctx, db, d, name, string(body)); err != nil {
			return err
		}
	}
	return nil
}

func applyMigration(ctx context.Context, db *sql.DB, d Dialect, name, body string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始迁移事务 %s: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }() // 提交后回滚返回 sql.ErrTxDone，属预期

	stmts := []string{body}
	if d.Name() != "sqlite" {
		// PostgreSQL 的扩展协议不支持一次执行多条语句。
		stmts = splitStatements(body)
	}
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("执行迁移 %s: %w", name, err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)`,
		name, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("记录迁移 %s: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交迁移 %s: %w", name, err)
	}
	return nil
}

func recordMigration(ctx context.Context, db *sql.DB, name string) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)`,
		name, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("登记基线迁移 %s: %w", name, err)
	}
	return nil
}

func migrationApplied(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, name).Scan(&n); err != nil {
		return false, fmt.Errorf("查询迁移状态 %s: %w", name, err)
	}
	return n > 0, nil
}

func tableExists(ctx context.Context, db *sql.DB, d Dialect, name string) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, d.TableExistsQuery(), name).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("检查表 %s: %w", name, err)
	}
	return n > 0, nil
}

func columnExists(ctx context.Context, db *sql.DB, d Dialect, table, column string) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, d.ColumnExistsQuery(), table, column).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("检查列 %s.%s: %w", table, column, err)
	}
	return n > 0, nil
}

// adoptExistingSchema 处理 Python 与 Go 共用数据库时的“表结构已先行”场景。
// 返回 true 表示该迁移的结构效果已经具备，调用方只需登记版本、不再执行 SQL。
func adoptExistingSchema(ctx context.Context, db *sql.DB, d Dialect, name string) (bool, error) {
	switch name {
	case wencaiSubscriptionsMigration:
		return wencaiTablesPresent(ctx, db, d)
	case wencaiGlobalScopeMigration:
		return wencaiGlobalSchemaPresent(ctx, db, d)
	case ntHistoryCostV2Migration:
		return adoptNTHistoryCostV2(ctx, db, d)
	default:
		return false, nil
	}
}

// wencaiTablesPresent 判断 0003 要求的四张问财表是否已经存在。
// Python create_all 会一次性建齐四张表，但当时 Go 的 schema_migrations 里还没有 0003。
func wencaiTablesPresent(ctx context.Context, db *sql.DB, d Dialect) (bool, error) {
	for _, table := range wencaiTables {
		exists, err := tableExists(ctx, db, d, table)
		if err != nil {
			return false, err
		}
		if !exists {
			return false, nil
		}
	}
	for _, table := range []string{"wencai_favorite", "wencai_subscription"} {
		exists, err := columnExists(ctx, db, d, table, "question_hash")
		if err != nil {
			return false, err
		}
		if !exists {
			return false, nil
		}
	}
	return true, nil
}

// wencaiGlobalSchemaPresent 判断问财收藏/订阅是否已经是单租户全局结构（无 user_id）。
// 是则 0007 已由 Python 侧完成，直接登记，避免 DROP COLUMN user_id 报错。
func wencaiGlobalSchemaPresent(ctx context.Context, db *sql.DB, d Dialect) (bool, error) {
	ok, err := wencaiTablesPresent(ctx, db, d)
	if err != nil || !ok {
		return false, err
	}
	for _, table := range []string{"wencai_favorite", "wencai_subscription"} {
		hasUserID, err := columnExists(ctx, db, d, table, "user_id")
		if err != nil {
			return false, err
		}
		if hasUserID {
			return false, nil
		}
	}
	return true, nil
}

// adoptNTHistoryCostV2 处理 0006 的部分结构已由 Python 建好的情况：
// Python 新库已带 basis_date，Go 只需补 calc_version。两列都缺失时仍走原迁移 SQL。
func adoptNTHistoryCostV2(ctx context.Context, db *sql.DB, d Dialect) (bool, error) {
	exists, err := tableExists(ctx, db, d, "nt_history_cost")
	if err != nil || !exists {
		return false, err
	}
	hasBasis, err := columnExists(ctx, db, d, "nt_history_cost", "basis_date")
	if err != nil {
		return false, err
	}
	hasCalcVersion, err := columnExists(ctx, db, d, "nt_history_cost", "calc_version")
	if err != nil {
		return false, err
	}
	if !hasBasis && !hasCalcVersion {
		return false, nil
	}
	table := d.QuoteIdent("nt_history_cost")
	if !hasBasis {
		stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s VARCHAR(16)", table, d.QuoteIdent("basis_date"))
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return false, fmt.Errorf("补齐 nt_history_cost.basis_date: %w", err)
		}
	}
	if !hasCalcVersion {
		stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s INTEGER NOT NULL DEFAULT 1", table, d.QuoteIdent("calc_version"))
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return false, fmt.Errorf("补齐 nt_history_cost.calc_version: %w", err)
		}
	}
	return true, nil
}

// splitStatements 按分号拆分 SQL，跳过字符串、标识符与 -- 行注释。
// 仅用于非 SQLite 方言（其扩展协议不接受多语句）。
func splitStatements(sqlText string) []string {
	out := make([]string, 0, 64)
	var b strings.Builder
	inSingle, inDouble, inLineComment := false, false, false
	for i := 0; i < len(sqlText); i++ {
		c := sqlText[i]
		switch {
		case inLineComment:
			b.WriteByte(c)
			if c == '\n' {
				inLineComment = false
			}
		case inSingle:
			b.WriteByte(c)
			if c == '\'' {
				if i+1 < len(sqlText) && sqlText[i+1] == '\'' {
					b.WriteByte(sqlText[i+1])
					i++
				} else {
					inSingle = false
				}
			}
		case inDouble:
			b.WriteByte(c)
			if c == '"' {
				if i+1 < len(sqlText) && sqlText[i+1] == '"' {
					b.WriteByte(sqlText[i+1])
					i++
				} else {
					inDouble = false
				}
			}
		case c == '\'':
			inSingle = true
			b.WriteByte(c)
		case c == '"':
			inDouble = true
			b.WriteByte(c)
		case c == '-' && i+1 < len(sqlText) && sqlText[i+1] == '-':
			inLineComment = true
			b.WriteByte(c)
		case c == ';':
			if stmt := strings.TrimSpace(b.String()); stmt != "" {
				out = append(out, stmt)
			}
			b.Reset()
		default:
			b.WriteByte(c)
		}
	}
	if stmt := strings.TrimSpace(b.String()); stmt != "" {
		out = append(out, stmt)
	}
	return out
}
