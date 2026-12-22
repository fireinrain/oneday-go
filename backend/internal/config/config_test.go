package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFileDefaults(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Server.Addr != ":8080" {
		t.Errorf("Addr = %q, want :8080", cfg.Server.Addr)
	}
	if cfg.Network.FetchRetry != 2 {
		t.Errorf("FetchRetry = %d, want 2", cfg.Network.FetchRetry)
	}
}

func TestLoadFileTOMLAndEnvOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
[server]
addr = ":9000"
[data]
dir = "mydata"
[network]
fetch_retry = 9
`
	if err := writeFile(path, content); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SERVER_ADDR", ":9100")
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Server.Addr != ":9100" {
		t.Errorf("Addr = %q, want env override :9100", cfg.Server.Addr)
	}
	if want := filepath.Join(dir, "mydata"); cfg.Data.Dir != want {
		t.Errorf("Data.Dir = %q, want %q", cfg.Data.Dir, want)
	}
	// 重试次数硬上限为 3。
	if cfg.Network.FetchRetry != 3 {
		t.Errorf("FetchRetry = %d, want capped 3", cfg.Network.FetchRetry)
	}
}

func TestSQLitePath(t *testing.T) {
	cases := []struct {
		name string
		url  string
		want string
	}{
		{"relative", "sqlite:///rel/stock.db", "rel/stock.db"},
		{"absolute", "sqlite:////abs/stock.db", "/abs/stock.db"},
		{"prefix", "sqlite:data/x.db", "data/x.db"},
		{"plain", "data/plain.db", "data/plain.db"},
		{"memory", "sqlite:///:memory:", ":memory:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			cfg.Database.URL = tc.url
			got, err := cfg.SQLitePath()
			if err != nil {
				t.Fatalf("SQLitePath: %v", err)
			}
			if got != tc.want {
				t.Errorf("SQLitePath(%q) = %q, want %q", tc.url, got, tc.want)
			}
		})
	}

	cfg := Default()
	cfg.Database.URL = "mysql://user:pass@host/db"
	if _, err := cfg.SQLitePath(); err == nil {
		t.Error("mysql URL should return an explicit unsupported error")
	}
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}
