package database

import "testing"

func TestMySQLRewrite(t *testing.T) {
	cases := []struct{ in, want string }{
		{
			`INSERT INTO t(a, b) VALUES(?, ?) ON CONFLICT(a) DO UPDATE SET b = excluded.b`,
			`INSERT INTO t(a, b) VALUES(?, ?) ON DUPLICATE KEY UPDATE b = VALUES(b)`,
		},
		{
			`INSERT INTO t(a, b, c) VALUES(?, ?, ?) ON CONFLICT(a, b) DO UPDATE SET c = excluded.c, b = excluded.b`,
			`INSERT INTO t(a, b, c) VALUES(?, ?, ?) ON DUPLICATE KEY UPDATE c = VALUES(c), b = VALUES(b)`,
		},
		{
			`INSERT OR REPLACE INTO nt_stock_basic(ts_code, name) VALUES(?, ?)`,
			`REPLACE INTO nt_stock_basic(ts_code, name) VALUES(?, ?)`,
		},
		{
			`SELECT * FROM t WHERE a = ?`,
			`SELECT * FROM t WHERE a = ?`,
		},
		{
			`SELECT * FROM t ORDER BY rank, rows DESC`,
			"SELECT * FROM t ORDER BY `rank`, `rows` DESC",
		},
		{
			`SELECT rank_chg, my_rank FROM t`,
			`SELECT rank_chg, my_rank FROM t`,
		},
		{
			"SELECT 'rank', `rank`, rank -- rank\nFROM t",
			"SELECT 'rank', `rank`, `rank` -- rank\nFROM t",
		},
		{
			`SELECT value FROM meta WHERE key = ?`,
			"SELECT value FROM meta WHERE `key` = ?",
		},
		{
			`INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			"INSERT INTO meta(`key`, value) VALUES(?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)",
		},
		{
			`CREATE TABLE IF NOT EXISTS schema_migrations (version VARCHAR(191) PRIMARY KEY, applied_at VARCHAR(64) NOT NULL)`,
			"CREATE TABLE IF NOT EXISTS schema_migrations (version VARCHAR(191) PRIMARY KEY, applied_at VARCHAR(64) NOT NULL)",
		},
	}
	for _, tc := range cases {
		if got := mysqlRewrite(tc.in); got != tc.want {
			t.Errorf("mysqlRewrite(%q)\n got %q\nwant %q", tc.in, got, tc.want)
		}
	}
}
