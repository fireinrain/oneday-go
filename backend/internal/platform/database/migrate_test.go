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

func TestWencaiGlobalScopeMigrationUpgrade(t *testing.T) {
	ctx := context.Background()
	db := openMemory(t)
	defer db.Close()

	// 模拟已执行到 0006 的旧库：只创建与 0007 相关的两张表及其运行/入选表。
	oldSchema, err := fs.ReadFile(migrations.FS, "0003_wencai_subscriptions.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, string(oldSchema)); err != nil {
		t.Fatalf("create old wencai schema: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version VARCHAR(191) PRIMARY KEY, applied_at VARCHAR(64) NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") || e.Name() >= "0007" {
			continue
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, applied_at) VALUES(?, '2026-01-01T00:00:00Z')`, e.Name()); err != nil {
			t.Fatal(err)
		}
	}

	// 旧多账号数据：同一问句分别被 user 1 / user 2 收藏与订阅，并各自带运行与入选记录。
	if _, err := db.ExecContext(ctx, `
		INSERT INTO wencai_favorite (id, user_id, question, query_type, question_hash, created_at) VALUES
			(11, 1, '今日涨停', 'stock', 'h1', 't1'),
			(12, 2, '今日涨停', 'stock', 'h1', 't2'),
			(13, 2, '主力资金净流入', 'stock', 'h2', 't3');
		INSERT INTO wencai_subscription (id, user_id, name, question, query_type, question_hash, created_at, updated_at) VALUES
			(21, 1, 'A', '今日涨停', 'stock', 'h1', 't1', 't1'),
			(22, 2, 'A2', '今日涨停', 'stock', 'h1', 't2', 't2'),
			(23, 2, 'B', '主力资金净流入', 'stock', 'h2', 't3', 't3');
		INSERT INTO wencai_subscription_run (id, subscription_id, trade_date, question, status) VALUES
			(31, 21, '20261225', '今日涨停', 'success'),
			(32, 22, '20261225', '今日涨停', 'success'),
			(33, 23, '20261225', '主力资金净流入', 'success');
		INSERT INTO wencai_subscription_pick (id, run_id, subscription_id, trade_date, code, created_at) VALUES
			(41, 31, 21, '20261225', '605555', 't1'),
			(42, 32, 22, '20261225', '605555', 't2'),
			(43, 33, 23, '20261225', '000001', 't3');
	`); err != nil {
		t.Fatalf("seed old data: %v", err)
	}

	if err := Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	for _, table := range []string{"wencai_favorite", "wencai_subscription"} {
		rows, err := db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var cid int
			var name, ctype string
			var notnull, pk int
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				t.Fatal(err)
			}
			if name == "user_id" {
				t.Fatalf("%s 仍包含 user_id 列", table)
			}
		}
		rows.Close()
	}

	var favIDs string
	if err := db.QueryRowContext(ctx,
		`SELECT GROUP_CONCAT(id, ',') FROM (SELECT id FROM wencai_favorite ORDER BY id)`).Scan(&favIDs); err != nil {
		t.Fatal(err)
	}
	if favIDs != "11,13" {
		t.Fatalf("favorites after dedupe = %s, want 11,13", favIDs)
	}
	var subIDs, runIDs, pickIDs string
	if err := db.QueryRowContext(ctx,
		`SELECT GROUP_CONCAT(id, ',') FROM (SELECT id FROM wencai_subscription ORDER BY id)`).Scan(&subIDs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT GROUP_CONCAT(id, ',') FROM (SELECT id FROM wencai_subscription_run ORDER BY id)`).Scan(&runIDs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT GROUP_CONCAT(id, ',') FROM (SELECT id FROM wencai_subscription_pick ORDER BY id)`).Scan(&pickIDs); err != nil {
		t.Fatal(err)
	}
	if subIDs != "21,23" || runIDs != "31,33" || pickIDs != "41,43" {
		t.Fatalf("after dedupe subs=%s runs=%s picks=%s, want 21,23 / 31,33 / 41,43", subIDs, runIDs, pickIDs)
	}
	// 全局唯一约束生效：同 question_hash 不能再插入。
	if _, err := db.ExecContext(ctx,
		`INSERT INTO wencai_favorite (question, query_type, question_hash, created_at) VALUES ('重复', 'stock', 'h1', 't4')`); err == nil {
		t.Fatal("wencai_favorite 应存在全局 question_hash 唯一约束")
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO wencai_subscription (name, question, query_type, question_hash, created_at, updated_at) VALUES ('重复', '今日涨停', 'stock', 'h1', 't4', 't4')`); err == nil {
		t.Fatal("wencai_subscription 应存在全局 question_hash 唯一约束")
	}
}

func TestMigrateSharedPythonSchema(t *testing.T) {
	ctx := context.Background()
	db := openMemory(t)
	defer db.Close()

	// 模拟 Python 最新结构：问财四表已存在且没有 user_id；nt_history_cost 已有 basis_date。
	ddl := []string{
		`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT)`,
		`CREATE TABLE wencai_favorite (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			question TEXT NOT NULL,
			query_type VARCHAR(16) NOT NULL DEFAULT 'stock',
			question_hash VARCHAR(64) NOT NULL,
			note VARCHAR(200),
			created_at VARCHAR(64) NOT NULL,
			CONSTRAINT uq_wencai_favorite UNIQUE (question_hash)
		)`,
		`CREATE TABLE wencai_subscription (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name VARCHAR(120) NOT NULL DEFAULT '',
			question TEXT NOT NULL,
			query_type VARCHAR(16) NOT NULL DEFAULT 'stock',
			question_hash VARCHAR(64) NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			last_run_date VARCHAR(16),
			last_status VARCHAR(24),
			last_message TEXT,
			last_row_count INTEGER NOT NULL DEFAULT 0,
			created_at VARCHAR(64) NOT NULL,
			updated_at VARCHAR(64) NOT NULL,
			CONSTRAINT uq_wencai_subscription UNIQUE (question_hash)
		)`,
		`CREATE TABLE wencai_subscription_run (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			subscription_id INTEGER NOT NULL,
			trade_date VARCHAR(16) NOT NULL,
			question TEXT NOT NULL,
			status VARCHAR(24) NOT NULL
		)`,
		`CREATE TABLE wencai_subscription_pick (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			run_id INTEGER NOT NULL,
			subscription_id INTEGER NOT NULL,
			code VARCHAR(16) NOT NULL
		)`,
		`CREATE TABLE nt_history_cost (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts_code TEXT NOT NULL,
			holder_name TEXT NOT NULL,
			hist_cost REAL,
			total_invest REAL,
			total_shares REAL,
			first_buy_date TEXT,
			basis_date TEXT,
			calc_date TEXT
		)`,
	}
	for _, stmt := range ddl {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("create python schema: %v", err)
		}
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO wencai_favorite (id, question, query_type, question_hash, created_at)
		VALUES (7, '今日涨停', 'stock', 'h1', 't1');
		INSERT INTO wencai_subscription (id, name, question, query_type, question_hash, created_at, updated_at)
		VALUES (9, 'A', '今日涨停', 'stock', 'h1', 't1', 't1');
		INSERT INTO nt_history_cost (ts_code, holder_name, hist_cost, basis_date)
		VALUES ('600000', 'holder', 10.5, '20261231');
	`); err != nil {
		t.Fatalf("seed python data: %v", err)
	}

	files := map[string][]byte{
		"0001_baseline.sql": []byte(`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT);`),
	}
	for _, name := range []string{wencaiSubscriptionsMigration, ntHistoryCostV2Migration, wencaiGlobalScopeMigration} {
		b, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = b
	}
	fsys := fstest.MapFS{}
	for name, body := range files {
		fsys[name] = &fstest.MapFile{Data: body}
	}

	if err := Migrate(ctx, db, fsys); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	for _, version := range []string{wencaiSubscriptionsMigration, ntHistoryCostV2Migration, wencaiGlobalScopeMigration} {
		var n int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, version).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("schema_migrations 未登记 %s: %d", version, n)
		}
	}
	for _, table := range []string{"wencai_favorite", "wencai_subscription"} {
		rows, err := db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var cid int
			var name, ctype string
			var notnull, pk int
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				t.Fatal(err)
			}
			if name == "user_id" {
				t.Fatalf("%s 不应再包含 user_id", table)
			}
		}
		rows.Close()
	}
	var favID, subID, calcVersion int
	if err := db.QueryRowContext(ctx, `SELECT id FROM wencai_favorite WHERE question_hash='h1'`).Scan(&favID); err != nil {
		t.Fatalf("收藏数据未保留: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM wencai_subscription WHERE question_hash='h1'`).Scan(&subID); err != nil {
		t.Fatalf("订阅数据未保留: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT calc_version FROM nt_history_cost WHERE ts_code='600000'`).Scan(&calcVersion); err != nil {
		t.Fatalf("calc_version 未补齐: %v", err)
	}
	if favID != 7 || subID != 9 || calcVersion != 1 {
		t.Fatalf("favID=%d subID=%d calcVersion=%d, want 7/9/1", favID, subID, calcVersion)
	}
}

func TestWencaiLegacySchemaAdoptedThenUpgraded(t *testing.T) {
	ctx := context.Background()
	db := openMemory(t)
	defer db.Close()

	if _, err := db.ExecContext(ctx, `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatal(err)
	}
	oldSchema, err := fs.ReadFile(migrations.FS, wencaiSubscriptionsMigration)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, string(oldSchema)); err != nil {
		t.Fatalf("create legacy wencai schema: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO wencai_favorite (id, user_id, question, query_type, question_hash, created_at)
		VALUES (11, 1, '今日涨停', 'stock', 'h1', 't1');
		INSERT INTO wencai_subscription (id, user_id, name, question, query_type, question_hash, created_at, updated_at)
		VALUES (21, 1, 'A', '今日涨停', 'stock', 'h1', 't1', 't1');
	`); err != nil {
		t.Fatalf("seed legacy data: %v", err)
	}
	globalSchema, err := fs.ReadFile(migrations.FS, wencaiGlobalScopeMigration)
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{
		"0001_baseline.sql":          &fstest.MapFile{Data: []byte(`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT);`)},
		wencaiSubscriptionsMigration: &fstest.MapFile{Data: oldSchema},
		wencaiGlobalScopeMigration:   &fstest.MapFile{Data: globalSchema},
	}
	if err := Migrate(ctx, db, fsys); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	for _, version := range []string{wencaiSubscriptionsMigration, wencaiGlobalScopeMigration} {
		var n int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, version).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("schema_migrations 未登记 %s", version)
		}
	}
	var favID, subID int
	if err := db.QueryRowContext(ctx, `SELECT id FROM wencai_favorite WHERE question_hash='h1'`).Scan(&favID); err != nil {
		t.Fatalf("收藏数据未保留: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM wencai_subscription WHERE question_hash='h1'`).Scan(&subID); err != nil {
		t.Fatalf("订阅数据未保留: %v", err)
	}
	if favID != 11 || subID != 21 {
		t.Fatalf("favID=%d subID=%d, want 11/21", favID, subID)
	}
	hasUserID, err := columnExists(ctx, db, SQLiteDialect(), "wencai_favorite", "user_id")
	if err != nil {
		t.Fatal(err)
	}
	if hasUserID {
		t.Fatal("0007 后 wencai_favorite 仍包含 user_id")
	}
}
