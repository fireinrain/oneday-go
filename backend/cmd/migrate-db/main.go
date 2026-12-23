// Command migrate-db 把 SQLite 数据迁移到 PostgreSQL 或 MySQL。
//
// 用法：
//
//	go run ./cmd/migrate-db \
//	  -from sqlite:///data/stock.db \
//	  -to postgres://user:pass@host:5432/ffs?sslmode=disable
//
// 特性：
//   - 目标库自动执行方言迁移（可用 -migrate=false 关闭）；
//   - 按表分批写入，主键冲突时跳过（可断点续传、可重复执行）；
//   - 完成后按表校验行数。
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

func main() {
	from := flag.String("from", "", "源连接串（SQLite），如 sqlite:///data/stock.db")
	to := flag.String("to", "", "目标连接串（PostgreSQL/MySQL）")
	batch := flag.Int("batch", 500, "每批写入行数")
	doMigrate := flag.Bool("migrate", true, "是否在目标库执行迁移")
	verify := flag.Bool("verify", true, "完成后校验行数")
	tablesFlag := flag.String("tables", "", "只迁移指定表（逗号分隔），默认全部")
	flag.Parse()

	if *from == "" || *to == "" {
		fmt.Fprintln(os.Stderr, "-from 与 -to 必填")
		os.Exit(2)
	}
	ctx := context.Background()
	if err := run(ctx, *from, *to, *batch, *doMigrate, *verify, *tablesFlag); err != nil {
		fmt.Fprintln(os.Stderr, "迁移失败:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, from, to string, batch int, doMigrate, verify bool, tablesFlag string) error {
	srcTarget, err := database.ParseURL(from)
	if err != nil {
		return err
	}
	if srcTarget.Driver != "sqlite" {
		return fmt.Errorf("源库目前只支持 SQLite，得到 %s", srcTarget.Driver)
	}
	if srcTarget.DSN != ":memory:" {
		if _, err := os.Stat(srcTarget.DSN); err != nil {
			return fmt.Errorf("源库不存在: %s（绝对路径请用 sqlite:////abs/path）", srcTarget.DSN)
		}
	}
	src, err := database.Open(srcTarget.DSN)
	if err != nil {
		return fmt.Errorf("打开源库: %w", err)
	}
	defer src.Close()

	dst, dialect, err := database.OpenTarget(ctx, to, 10, 5, 0)
	if err != nil {
		return fmt.Errorf("打开目标库: %w", err)
	}
	defer dst.Close()

	if doMigrate {
		migFS := migrationFS(dialect)
		if migFS == nil {
			return fmt.Errorf("未知目标方言 %s", dialect.Name())
		}
		if err := database.MigrateDialect(ctx, dst, migFS, dialect); err != nil {
			return fmt.Errorf("目标库迁移: %w", err)
		}
	}

	tables, err := sourceTables(ctx, src)
	if err != nil {
		return err
	}
	if tablesFlag != "" {
		want := make(map[string]bool)
		for _, t := range strings.Split(tablesFlag, ",") {
			want[strings.TrimSpace(t)] = true
		}
		filtered := tables[:0]
		for _, t := range tables {
			if want[t] {
				filtered = append(filtered, t)
			}
		}
		tables = filtered
	}

	total := 0
	for _, table := range tables {
		n, err := copyTable(ctx, src, dst, dialect, table, batch)
		if err != nil {
			return fmt.Errorf("表 %s: %w", table, err)
		}
		total += n
		fmt.Printf("%-32s %8d rows\n", table, n)
	}
	fmt.Printf("完成：%d 张表，共处理 %d 行\n", len(tables), total)

	if verify {
		return verifyCounts(ctx, src, dst, dialect, tables)
	}
	return nil
}

// copyTable 分批把源表写入目标库（主键冲突跳过）。
func copyTable(ctx context.Context, src, dst *sql.DB, d database.Dialect, table string, batch int) (int, error) {
	cols, pk, err := tableColumns(ctx, src, table)
	if err != nil {
		return 0, err
	}
	if len(cols) == 0 {
		return 0, nil
	}
	if batch < 1 {
		batch = 500
	}

	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = d.QuoteIdent(c)
	}
	rowPH := "(" + strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",") + ")"
	conflict := pk
	if len(conflict) == 0 {
		conflict = []string{cols[0]}
	}
	suffix := d.UpsertSuffix(conflict, nil)

	rows, err := src.QueryContext(ctx, `SELECT `+quoteSQLite(cols)+` FROM `+quoteSQLiteOne(table))
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	written := 0
	values := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}

	buf := make([]any, 0, batch*len(cols))
	n := 0
	flush := func() error {
		if n == 0 {
			return nil
		}
		ph := strings.TrimSuffix(strings.Repeat(rowPH+",", n), ",")
		query := "INSERT INTO " + d.QuoteIdent(table) + "(" + strings.Join(quoted, ", ") + ") VALUES " + ph + " " + suffix
		tx, err := dst.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, query, buf...); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		written += n
		buf = buf[:0]
		n = 0
		return nil
	}

	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return written, err
		}
		for _, v := range values {
			buf = append(buf, v)
		}
		n++
		if n >= batch {
			if err := flush(); err != nil {
				return written, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return written, err
	}
	return written, flush()
}

// verifyCounts 比较源/目标行数。
func verifyCounts(ctx context.Context, src, dst *sql.DB, d database.Dialect, tables []string) error {
	bad := 0
	for _, t := range tables {
		var want, got int
		if err := src.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quoteSQLiteOne(t)).Scan(&want); err != nil {
			return err
		}
		if err := dst.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+d.QuoteIdent(t)).Scan(&got); err != nil {
			return err
		}
		if want != got {
			bad++
			fmt.Printf("校验失败 %-28s 源=%d 目标=%d\n", t, want, got)
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d 张表行数不一致", bad)
	}
	fmt.Println("校验通过：所有表行数一致")
	return nil
}

func sourceTables(ctx context.Context, src *sql.DB) ([]string, error) {
	rows, err := src.QueryContext(ctx,
		`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migrations' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0, 64)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// tableColumns 返回列名与主键列。
func tableColumns(ctx context.Context, src *sql.DB, table string) ([]string, []string, error) {
	rows, err := src.QueryContext(ctx, `PRAGMA table_info(`+quoteSQLiteOne(table)+`)`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	type pkCol struct {
		ord  int
		name string
	}
	cols := make([]string, 0, 16)
	pks := make([]pkCol, 0, 4)
	for rows.Next() {
		var (
			cid, notNull, pk int
			name, ctype      string
			dflt             any
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			return nil, nil, err
		}
		cols = append(cols, name)
		if pk > 0 {
			pks = append(pks, pkCol{ord: pk, name: name})
		}
	}
	for i := 1; i < len(pks); i++ {
		for j := i; j > 0 && pks[j].ord < pks[j-1].ord; j-- {
			pks[j], pks[j-1] = pks[j-1], pks[j]
		}
	}
	pkNames := make([]string, len(pks))
	for i, p := range pks {
		pkNames[i] = p.name
	}
	return cols, pkNames, rows.Err()
}

func migrationFS(d database.Dialect) fs.FS {
	switch d.Name() {
	case "sqlite":
		return migrations.FS
	case "postgres":
		return migrations.Postgres
	case "mysql":
		return migrations.MySQL
	default:
		return nil
	}
}

func quoteSQLite(cols []string) string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = quoteSQLiteOne(c)
	}
	return strings.Join(out, ", ")
}

func quoteSQLiteOne(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
