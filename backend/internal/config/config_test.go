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

func TestLogConfigDefaults(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Log.Level != "info" {
		t.Errorf("Log.Level = %q, want info", cfg.Log.Level)
	}
	if cfg.Log.Format != "json" {
		t.Errorf("Log.Format = %q, want json", cfg.Log.Format)
	}
	if !cfg.Log.FileEnabled {
		t.Error("Log.FileEnabled = false, want true")
	}
	if cfg.Log.Filename != "oneday.log" {
		t.Errorf("Log.Filename = %q, want oneday.log", cfg.Log.Filename)
	}
	if cfg.Log.MaxSizeMB != 2 {
		t.Errorf("Log.MaxSizeMB = %d, want 2", cfg.Log.MaxSizeMB)
	}
	// 1 个活跃 + 2 个归档 = 最多 3 个文件。
	if cfg.Log.MaxBackups != 2 {
		t.Errorf("Log.MaxBackups = %d, want 2", cfg.Log.MaxBackups)
	}
	if want := filepath.Join(cfg.Data.Dir, "logs"); cfg.Log.Dir != want {
		t.Errorf("Log.Dir = %q, want %q", cfg.Log.Dir, want)
	}
}

func TestLogConfigTOMLAndEnvOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
[data]
dir = "mydata"
[log]
level = "warn"
format = "json"
file_enabled = false
max_size_mb = 8
max_backups = 5
`
	if err := writeFile(path, content); err != nil {
		t.Fatal(err)
	}

	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_FILE_ENABLED", "true")
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Log.Level != "debug" {
		t.Errorf("Log.Level = %q, want env override debug", cfg.Log.Level)
	}
	if cfg.Log.Format != "json" {
		t.Errorf("Log.Format = %q, want json", cfg.Log.Format)
	}
	if !cfg.Log.FileEnabled {
		t.Error("Log.FileEnabled = false, want env override true")
	}
	if cfg.Log.MaxSizeMB != 8 {
		t.Errorf("Log.MaxSizeMB = %d, want 8", cfg.Log.MaxSizeMB)
	}
	if cfg.Log.MaxBackups != 5 {
		t.Errorf("Log.MaxBackups = %d, want 5", cfg.Log.MaxBackups)
	}
	// 目录留空时跟随配置文件相对的 data 目录。
	if want := filepath.Join(dir, "mydata", "logs"); cfg.Log.Dir != want {
		t.Errorf("Log.Dir = %q, want %q", cfg.Log.Dir, want)
	}
}

func TestLogConfigExplicitDirWins(t *testing.T) {
	t.Setenv("LOG_DIR", "/var/log/oneday")
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Log.Dir != "/var/log/oneday" {
		t.Errorf("Log.Dir = %q, want /var/log/oneday", cfg.Log.Dir)
	}
}

func TestLogConfigNonPositiveFallsBack(t *testing.T) {
	t.Setenv("LOG_MAX_SIZE_MB", "0")
	t.Setenv("LOG_MAX_BACKUPS", "-1")
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Log.MaxSizeMB != 2 {
		t.Errorf("Log.MaxSizeMB = %d, want fallback 2", cfg.Log.MaxSizeMB)
	}
	if cfg.Log.MaxBackups != 2 {
		t.Errorf("Log.MaxBackups = %d, want fallback 2", cfg.Log.MaxBackups)
	}
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}
