package database

import (
	"context"
	"os"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

// TestMySQLIntegration 需要真实 MySQL；默认跳过。
//
//	运行：MYSQL_TEST_DSN='mysql://root:pass@127.0.0.1:3306/ffs' \
//	      go test ./internal/platform/database -run TestMySQLIntegration -v
func TestMySQLIntegration(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("设置 MYSQL_TEST_DSN 运行 MySQL 集成测试")
	}
	ctx := context.Background()
	db, d, err := OpenTarget(ctx, dsn, 5, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if d.Name() != "mysql" {
		t.Fatalf("dialect = %s", d.Name())
	}

	// 清空当前库（测试库）。
	rows, err := db.QueryContext(ctx,
		`SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	rows.Close()
	if _, err := db.ExecContext(ctx, `SET FOREIGN_KEY_CHECKS=0`); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range tables {
		if _, err := db.ExecContext(ctx, "DROP TABLE IF EXISTS `"+tbl+"`"); err != nil {
			t.Fatal(err)
		}
	}

	// 1) 迁移执行器。
	if err := MigrateDialect(ctx, db, migrations.MySQL, d); err != nil {
		t.Fatalf("MigrateDialect: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name <> 'schema_migrations'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 49 {
		t.Fatalf("tables = %d, want 49", n)
	}

	// 2) Upsert + LastInsertId。
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS ptest`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`CREATE TABLE ptest (id INT AUTO_INCREMENT PRIMARY KEY, k VARCHAR(64) UNIQUE, v INT)`); err != nil {
		t.Fatal(err)
	}
	upsert := `INSERT INTO ptest(k, v) VALUES(?, ?) ` + d.UpsertSuffix([]string{"k"}, []string{"v"})
	if _, err := db.ExecContext(ctx, upsert, "a", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, upsert, "a", 2); err != nil {
		t.Fatal(err)
	}
	var v int
	if err := db.QueryRowContext(ctx, `SELECT v FROM ptest WHERE k = ?`, "a").Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != 2 {
		t.Fatalf("v = %d, want 2", v)
	}
	id, err := InsertReturningID(ctx, db, d, `INSERT INTO ptest(k, v) VALUES(?, ?)`, "b", 3)
	if err != nil || id <= 0 {
		t.Fatalf("id = %d, %v", id, err)
	}

	// 3) 驱动层的冲突语法改写：store 里的 ON CONFLICT / INSERT OR REPLACE 原样可用。
	rawUpsert := `INSERT INTO ptest(k, v) VALUES(?, ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v`
	if _, err := db.ExecContext(ctx, rawUpsert, "c", 5); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, rawUpsert, "c", 6); err != nil {
		t.Fatal(err)
	}
	var vc int
	if err := db.QueryRowContext(ctx, `SELECT v FROM ptest WHERE k = ?`, "c").Scan(&vc); err != nil {
		t.Fatal(err)
	}
	if vc != 6 {
		t.Fatalf("rewritten upsert v = %d, want 6", vc)
	}
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO ptest(k, v) VALUES(?, ?)`, "c", 7); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT v FROM ptest WHERE k = ?`, "c").Scan(&vc); err != nil || vc != 7 {
		t.Fatalf("rewritten replace v = %d, %v", vc, err)
	}

	// 4) 保留字标识符（rank / rows）由驱动层自动引用。
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS ptest2`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE ptest2 (id INT AUTO_INCREMENT PRIMARY KEY, rank INT, rows INT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ptest2(rank, rows) VALUES(?, ?)`, 3, 4); err != nil {
		t.Fatal(err)
	}
	var rk, rw int
	if err := db.QueryRowContext(ctx, `SELECT rank, rows FROM ptest2 WHERE id = ?`, 1).Scan(&rk, &rw); err != nil {
		t.Fatal(err)
	}
	if rk != 3 || rw != 4 {
		t.Fatalf("rank/rows = %d/%d", rk, rw)
	}
}
