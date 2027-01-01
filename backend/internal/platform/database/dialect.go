// Package database 的方言层：集中处理 SQLite / MySQL / PostgreSQL 的 SQL 差异。
//
// 设计见 docs/architecture/database-dialects.md。运行时已支持 SQLite / MySQL / PostgreSQL，
// 方言接口与 SQL 生成覆盖三套迁移集。
package database

import (
	"fmt"
	"strconv"
	"strings"
)

// Dialect 描述一种数据库方言的 SQL 差异。
type Dialect interface {
	Name() string
	// Rebind 把 ? 占位符改写为该方言的形式（PostgreSQL 为 $1..）。
	Rebind(query string) string
	// UpsertSuffix 生成冲突处理子句（不含前导空格）。
	UpsertSuffix(conflict, updateCols []string) string
	// QuoteIdent 引用标识符。
	QuoteIdent(s string) string
	// TableExistsQuery 返回检查表是否存在的 SQL（占位符 ? 为表名）。
	TableExistsQuery() string
	// ColumnExistsQuery 返回检查列是否存在的 SQL（占位符 ? 依次为表名、列名）。
	ColumnExistsQuery() string
	// ListTablesQuery 返回业务表清单（排除迁移表与内部表）。
	ListTablesQuery() string
	// Concat 生成字符串拼接表达式。
	Concat(parts ...string) string
	// ILike 生成大小写不敏感的模糊匹配（PostgreSQL 用 ILIKE）。
	ILike(expr, placeholder string) string
	// SupportsReturning 是否支持 INSERT ... RETURNING。
	SupportsReturning() bool
	// BackupStrategy 描述备份方式（文档/运维用）。
	BackupStrategy() string
}

// DialectFor 按名称返回方言。
func DialectFor(name string) (Dialect, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "sqlite", "sqlite3":
		return SQLiteDialect(), nil
	case "mysql", "mariadb":
		return MySQLDialect(), nil
	case "postgres", "postgresql", "pgx":
		return PostgresDialect(), nil
	default:
		return nil, fmt.Errorf("未知数据库方言 %q", name)
	}
}

// SQLiteDialect 返回 SQLite 方言。
func SQLiteDialect() Dialect { return sqliteDialect{} }

// MySQLDialect 返回 MySQL 方言。
func MySQLDialect() Dialect { return mysqlDialect{} }

// PostgresDialect 返回 PostgreSQL 方言。
func PostgresDialect() Dialect { return postgresDialect{} }

// ---------------- SQLite ----------------

type sqliteDialect struct{}

func (sqliteDialect) Name() string           { return "sqlite" }
func (sqliteDialect) Rebind(q string) string { return q }

func (sqliteDialect) UpsertSuffix(conflict, updateCols []string) string {
	if len(updateCols) == 0 {
		return "ON CONFLICT(" + strings.Join(conflict, ", ") + ") DO NOTHING"
	}
	sets := make([]string, 0, len(updateCols))
	for _, c := range updateCols {
		sets = append(sets, c+" = excluded."+c)
	}
	return "ON CONFLICT(" + strings.Join(conflict, ", ") + ") DO UPDATE SET " + strings.Join(sets, ", ")
}

func (sqliteDialect) QuoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func (sqliteDialect) TableExistsQuery() string {
	return `SELECT COUNT(1) FROM sqlite_master WHERE type='table' AND name=?`
}

func (sqliteDialect) ColumnExistsQuery() string {
	return `SELECT COUNT(1) FROM pragma_table_info(?) WHERE name = ?`
}

func (sqliteDialect) ListTablesQuery() string {
	return `SELECT name FROM sqlite_master WHERE type='table'
		AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migrations' ORDER BY name`
}

func (sqliteDialect) Concat(parts ...string) string { return strings.Join(parts, " || ") }

func (sqliteDialect) ILike(expr, placeholder string) string {
	return expr + " LIKE " + placeholder
}

func (sqliteDialect) SupportsReturning() bool { return false }
func (sqliteDialect) BackupStrategy() string  { return "sqlite snapshot / VACUUM INTO" }

// ---------------- MySQL ----------------

type mysqlDialect struct{}

func (mysqlDialect) Name() string           { return "mysql" }
func (mysqlDialect) Rebind(q string) string { return q }

func (mysqlDialect) UpsertSuffix(conflict, updateCols []string) string {
	sets := make([]string, 0, len(updateCols))
	for _, c := range updateCols {
		sets = append(sets, c+" = VALUES("+c+")")
	}
	if len(sets) == 0 && len(conflict) > 0 {
		// MySQL 要求至少一个赋值；无实际更新列时写成自身。
		sets = append(sets, conflict[0]+" = "+conflict[0])
	}
	return "ON DUPLICATE KEY UPDATE " + strings.Join(sets, ", ")
}

func (mysqlDialect) QuoteIdent(s string) string {
	return "`" + strings.ReplaceAll(s, "`", "``") + "`"
}

func (mysqlDialect) TableExistsQuery() string {
	return `SELECT COUNT(1) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name = ?`
}

func (mysqlDialect) ColumnExistsQuery() string {
	return `SELECT COUNT(1) FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`
}

func (mysqlDialect) ListTablesQuery() string {
	return `SELECT table_name FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'
		AND table_name <> 'schema_migrations' ORDER BY table_name`
}

func (mysqlDialect) Concat(parts ...string) string {
	return "CONCAT(" + strings.Join(parts, ", ") + ")"
}

func (mysqlDialect) ILike(expr, placeholder string) string {
	return expr + " LIKE " + placeholder
}

func (mysqlDialect) SupportsReturning() bool { return false }
func (mysqlDialect) BackupStrategy() string  { return "mysqldump" }

// ---------------- PostgreSQL ----------------

type postgresDialect struct{}

func (postgresDialect) Name() string           { return "postgres" }
func (postgresDialect) Rebind(q string) string { return rebindDollar(q) }

func (postgresDialect) UpsertSuffix(conflict, updateCols []string) string {
	if len(updateCols) == 0 {
		return "ON CONFLICT(" + strings.Join(conflict, ", ") + ") DO NOTHING"
	}
	sets := make([]string, 0, len(updateCols))
	for _, c := range updateCols {
		sets = append(sets, c+" = excluded."+c)
	}
	return "ON CONFLICT(" + strings.Join(conflict, ", ") + ") DO UPDATE SET " + strings.Join(sets, ", ")
}

func (postgresDialect) QuoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func (postgresDialect) TableExistsQuery() string {
	return `SELECT COUNT(1) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_name = ?`
}

func (postgresDialect) ColumnExistsQuery() string {
	return `SELECT COUNT(1) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = ? AND column_name = ?`
}

func (postgresDialect) ListTablesQuery() string {
	return `SELECT table_name FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
		AND table_name <> 'schema_migrations' ORDER BY table_name`
}

func (postgresDialect) Concat(parts ...string) string { return strings.Join(parts, " || ") }

func (postgresDialect) ILike(expr, placeholder string) string {
	return expr + " ILIKE " + placeholder
}

func (postgresDialect) SupportsReturning() bool { return true }
func (postgresDialect) BackupStrategy() string  { return "pg_dump" }

// rebindDollar 把 ? 改写为 $1、$2…；跳过字符串、标识符和注释中的 ?。
func rebindDollar(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 8)
	n := 0
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch {
		case c == '\'':
			// 单引号字符串，'' 为转义。
			b.WriteByte(c)
			for i++; i < len(query); i++ {
				b.WriteByte(query[i])
				if query[i] != '\'' {
					continue
				}
				if i+1 < len(query) && query[i+1] == '\'' {
					i++
					b.WriteByte(query[i])
					continue
				}
				break
			}
		case c == '"':
			// 双引号标识符，"" 为转义。
			b.WriteByte(c)
			for i++; i < len(query); i++ {
				b.WriteByte(query[i])
				if query[i] != '"' {
					continue
				}
				if i+1 < len(query) && query[i+1] == '"' {
					i++
					b.WriteByte(query[i])
					continue
				}
				break
			}
		case c == '-' && i+1 < len(query) && query[i+1] == '-':
			// 行注释到行尾。
			for ; i < len(query) && query[i] != '\n'; i++ {
				b.WriteByte(query[i])
			}
			if i < len(query) {
				b.WriteByte('\n')
			}
		case c == '?':
			n++
			b.WriteString("$")
			b.WriteString(strconv.Itoa(n))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
