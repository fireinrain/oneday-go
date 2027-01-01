package database

import (
	"reflect"
	"testing"
)

func TestDialectFor(t *testing.T) {
	cases := map[string]string{
		"": "sqlite", "sqlite3": "sqlite", "mysql": "mysql",
		"postgres": "postgres", "postgresql": "postgres", "pgx": "postgres",
	}
	for in, want := range cases {
		d, err := DialectFor(in)
		if err != nil || d.Name() != want {
			t.Errorf("DialectFor(%q) = %v, %v", in, d, err)
		}
	}
	if _, err := DialectFor("oracle"); err == nil {
		t.Error("未知方言应报错")
	}
}

func TestRebind(t *testing.T) {
	pg := PostgresDialect()
	cases := map[string]string{
		`SELECT * FROM t WHERE a = ? AND b = ?`:   `SELECT * FROM t WHERE a = $1 AND b = $2`,
		`SELECT 'x?y', "q?", ?`:                   `SELECT 'x?y', "q?", $1`,
		`SELECT 'it''s ?', ?`:                     `SELECT 'it''s ?', $1`,
		`SELECT 1 -- ? 注释` + "\n" + `WHERE a = ?`: `SELECT 1 -- ? 注释` + "\n" + `WHERE a = $1`,
		`SELECT 1`: `SELECT 1`,
	}
	for in, want := range cases {
		if got := pg.Rebind(in); got != want {
			t.Errorf("Rebind(%q)\n got %q\nwant %q", in, got, want)
		}
	}
	// SQLite / MySQL 原样返回。
	if SQLiteDialect().Rebind("a = ?") != "a = ?" || MySQLDialect().Rebind("a = ?") != "a = ?" {
		t.Error("sqlite/mysql 不应改写占位符")
	}
}

func TestUpsertSuffix(t *testing.T) {
	conflict, update := []string{"a", "b"}, []string{"c", "d"}
	cases := []struct {
		d    Dialect
		want string
	}{
		{SQLiteDialect(), "ON CONFLICT(a, b) DO UPDATE SET c = excluded.c, d = excluded.d"},
		{PostgresDialect(), "ON CONFLICT(a, b) DO UPDATE SET c = excluded.c, d = excluded.d"},
		{MySQLDialect(), "ON DUPLICATE KEY UPDATE c = VALUES(c), d = VALUES(d)"},
	}
	for _, tc := range cases {
		if got := tc.d.UpsertSuffix(conflict, update); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.d.Name(), got, tc.want)
		}
	}
	if got := SQLiteDialect().UpsertSuffix(conflict, nil); got != "ON CONFLICT(a, b) DO NOTHING" {
		t.Errorf("sqlite 空更新 = %q", got)
	}
	if got := MySQLDialect().UpsertSuffix(conflict, nil); got != "ON DUPLICATE KEY UPDATE a = a" {
		t.Errorf("mysql 空更新 = %q", got)
	}
}

func TestQuoteIdent(t *testing.T) {
	cases := []struct {
		d    Dialect
		want string
	}{
		{SQLiteDialect(), `"rank"`},
		{PostgresDialect(), `"rank"`},
		{MySQLDialect(), "`rank`"},
	}
	for _, tc := range cases {
		if got := tc.d.QuoteIdent("rank"); got != tc.want {
			t.Errorf("%s: %q", tc.d.Name(), got)
		}
	}
	if got := SQLiteDialect().QuoteIdent(`a"b`); got != `"a""b"` {
		t.Errorf("转义 = %q", got)
	}
	if got := MySQLDialect().QuoteIdent("a`b"); got != "`a``b`" {
		t.Errorf("转义 = %q", got)
	}
}

func TestDialectCapabilities(t *testing.T) {
	if !PostgresDialect().SupportsReturning() {
		t.Error("postgres 应支持 RETURNING")
	}
	if SQLiteDialect().SupportsReturning() || MySQLDialect().SupportsReturning() {
		t.Error("sqlite/mysql 不支持 RETURNING")
	}
	sqls := []string{
		SQLiteDialect().TableExistsQuery(), MySQLDialect().TableExistsQuery(), PostgresDialect().TableExistsQuery(),
	}
	want := []string{"sqlite_master", "information_schema.tables", "information_schema.tables"}
	for _, d := range []Dialect{SQLiteDialect(), MySQLDialect(), PostgresDialect()} {
		if d.ListTablesQuery() == "" {
			t.Errorf("%s: ListTablesQuery 为空", d.Name())
		}
	}
	for i, w := range want {
		if !contains(sqls[i], w) {
			t.Errorf("TableExistsQuery[%d] = %q", i, sqls[i])
		}
	}
	for _, d := range []Dialect{SQLiteDialect(), MySQLDialect(), PostgresDialect()} {
		if d.ColumnExistsQuery() == "" {
			t.Errorf("%s: ColumnExistsQuery 为空", d.Name())
		}
	}
	if !reflect.DeepEqual([]string{SQLiteDialect().BackupStrategy()}, []string{"sqlite snapshot / VACUUM INTO"}) {
		t.Error("backup strategy")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestILike(t *testing.T) {
	if got := SQLiteDialect().ILike("name", "?"); got != "name LIKE ?" {
		t.Errorf("sqlite = %q", got)
	}
	if got := MySQLDialect().ILike("name", "?"); got != "name LIKE ?" {
		t.Errorf("mysql = %q", got)
	}
	if got := PostgresDialect().ILike("name", "?"); got != "name ILIKE ?" {
		t.Errorf("postgres = %q", got)
	}
}

func TestConcat(t *testing.T) {
	if got := SQLiteDialect().Concat("a", "b", "c"); got != "a || b || c" {
		t.Errorf("sqlite = %q", got)
	}
	if got := PostgresDialect().Concat("a", "b"); got != "a || b" {
		t.Errorf("postgres = %q", got)
	}
	if got := MySQLDialect().Concat("a", "b", "c"); got != "CONCAT(a, b, c)" {
		t.Errorf("mysql = %q", got)
	}
}
