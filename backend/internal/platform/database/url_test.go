package database

import "testing"

func TestParseURL(t *testing.T) {
	cases := []struct {
		raw, driver string
		dialect     string
		dsnHas      string
	}{
		{"", "", "", ""},
		{"data/stock.db", "sqlite", "sqlite", "data/stock.db"},
		{"sqlite:///rel/stock.db", "sqlite", "sqlite", "rel/stock.db"},
		{"sqlite:////abs/stock.db", "sqlite", "sqlite", "/abs/stock.db"},
		{"sqlite:///tmp/x.db", "sqlite", "sqlite", "tmp/x.db"},
		{"postgresql://u:p@h:5432/db?sslmode=disable", "postgres", "postgres", "postgres://"},
		{"postgresql+psycopg2://u:p@h/db", "postgres", "postgres", "postgres://"},
		{"mysql+pymysql://u:p@h:3306/db?charset=utf8mb4", "mysql", "mysql", "parseTime=true"},
	}
	for _, tc := range cases {
		if tc.raw == "" {
			if _, err := ParseURL(tc.raw); err == nil {
				t.Error("空连接串应报错")
			}
			continue
		}
		got, err := ParseURL(tc.raw)
		if err != nil {
			t.Errorf("ParseURL(%q): %v", tc.raw, err)
			continue
		}
		if got.Driver != tc.driver || got.Dialect.Name() != tc.dialect || !containsStr(got.DSN, tc.dsnHas) {
			t.Errorf("ParseURL(%q) = %+v", tc.raw, got)
		}
	}
	if _, err := ParseURL("oracle://x"); err == nil {
		t.Error("未知方言应报错")
	}
}

func TestSplitStatements(t *testing.T) {
	sqlText := `-- 注释中的 ; 不拆分
CREATE TABLE a (x TEXT);
INSERT INTO a VALUES ('a;b');
INSERT INTO a VALUES ('it''s ; ok');
CREATE INDEX i ON a (x);`
	got := splitStatements(sqlText)
	if len(got) != 4 {
		t.Fatalf("stmts = %d: %#v", len(got), got)
	}
	if got[1] != "INSERT INTO a VALUES ('a;b')" {
		t.Errorf("stmt[1] = %q", got[1])
	}
	if got[2] != "INSERT INTO a VALUES ('it''s ; ok')" {
		t.Errorf("stmt[2] = %q", got[2])
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
