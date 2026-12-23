package database

import (
	"context"
	"os"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/migrations"
)

// TestPostgresIntegration 需要真实 PostgreSQL；默认跳过。
//
//	运行：PG_TEST_DSN='postgres://postgres:pass@127.0.0.1:5432/ffs?sslmode=disable' \
//	      go test ./internal/platform/database -run TestPostgresIntegration -v
func TestPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("PG_TEST_DSN")
	if dsn == "" {
		t.Skip("设置 PG_TEST_DSN 运行 PostgreSQL 集成测试")
	}
	ctx := context.Background()
	db, d, err := OpenTarget(ctx, dsn, 5, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if d.Name() != "postgres" {
		t.Fatalf("dialect = %s", d.Name())
	}

	// 1) 迁移执行器：清空 schema 后跑方言迁移集。
	if _, err := db.ExecContext(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateDialect(ctx, db, migrations.Postgres, d); err != nil {
		t.Fatalf("MigrateDialect: %v", err)
	}
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema='public' AND table_name <> 'schema_migrations'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 49 {
		t.Fatalf("tables = %d, want 49", tables)
	}

	// 2) 占位符重写 + Upsert + RETURNING。
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS ptest`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE ptest (id SERIAL PRIMARY KEY, k TEXT UNIQUE, v INTEGER)`); err != nil {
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
		t.Fatalf("returning id = %d, %v", id, err)
	}
}
