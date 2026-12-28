package database

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestMigrateFreshAndLegacy(t *testing.T) {
	ctx := context.Background()
	fsys := fstest.MapFS{
		"0001_baseline.sql": &fstest.MapFile{Data: []byte(`
			CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT);
			CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE);
		`)},
		"0002_add_role.sql": &fstest.MapFile{Data: []byte(`
			ALTER TABLE users ADD COLUMN role TEXT DEFAULT 'viewer';
			CREATE INDEX idx_users_role ON users(role);
		`)},
	}

	t.Run("fresh", func(t *testing.T) {
		db := openMemory(t)
		defer db.Close()

		if err := Migrate(ctx, db, fsys); err != nil {
			t.Fatalf("Migrate: %v", err)
		}
		// 幂等：再跑一次不报错。
		if err := Migrate(ctx, db, fsys); err != nil {
			t.Fatalf("Migrate again: %v", err)
		}
		if ok, _ := tableExists(ctx, db, SQLiteDialect(), "users"); !ok {
			t.Fatal("users 表未创建")
		}
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Fatalf("schema_migrations = %d, want 2", n)
		}
	})

	t.Run("legacy database skips baseline", func(t *testing.T) {
		db := openMemory(t)
		defer db.Close()

		// 模拟 Python 已初始化的库：基线表已存在。
		if _, err := db.ExecContext(ctx, `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT)`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE)`); err != nil {
			t.Fatal(err)
		}
		if err := Migrate(ctx, db, fsys); err != nil {
			t.Fatalf("Migrate: %v", err)
		}
		var n int
		_ = db.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE version='0001_baseline.sql'`).Scan(&n)
		if n != 1 {
			t.Fatalf("基线未登记: %d", n)
		}
		var role string
		if err := db.QueryRowContext(ctx, `SELECT COALESCE(role,'') FROM users LIMIT 1`).Scan(&role); err != nil && err != sql.ErrNoRows {
			t.Fatalf("后续迁移未执行: %v", err)
		}
	})
}

func TestMySQLMigrationsDoNotContainSQLiteAutoincrement(t *testing.T) {
	entries, err := fs.ReadDir(migrations.MySQL, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		b, err := fs.ReadFile(migrations.MySQL, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "AUTOINCREMENT") {
			t.Errorf("MySQL 迁移 %s 含 SQLite 专属 AUTOINCREMENT", entry.Name())
		}
		if strings.Contains(string(b), "INDEX IF NOT EXISTS") {
			t.Errorf("MySQL 迁移 %s 含不支持的 INDEX IF NOT EXISTS", entry.Name())
		}
	}
}

func openMemory(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return db
}
