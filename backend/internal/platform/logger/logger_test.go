package logger

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// syncBuffer 是可并发安全读取的缓冲区，用于断言 stdout 内容。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestNewWritesToStdoutAndFile(t *testing.T) {
	dir := t.TempDir()
	out := &syncBuffer{}
	log, closer := New(Config{
		Level:       "info",
		Format:      "json",
		FileEnabled: true,
		Dir:         dir,
		Filename:    "oneday.log",
		MaxSizeMB:   2,
		MaxBackups:  2,
		Stdout:      out,
	})
	if closer == nil {
		t.Fatal("closer = nil, want file writer")
	}
	defer func() { _ = closer.Close() }()

	log.Info("hello", "k", "v")

	if s := out.String(); !strings.Contains(s, `"msg":"hello"`) {
		t.Errorf("stdout = %q, want json line with msg", s)
	}

	data, err := os.ReadFile(filepath.Join(dir, "oneday.log"))
	if err != nil {
		t.Fatalf("读取日志文件: %v", err)
	}
	if !strings.Contains(string(data), `"msg":"hello"`) {
		t.Errorf("文件内容 = %q, want json line with msg", data)
	}
}

func TestNewFileDisabledOnlyStdout(t *testing.T) {
	dir := t.TempDir()
	out := &syncBuffer{}
	log, closer := New(Config{
		Level:       "info",
		Format:      "text",
		FileEnabled: false,
		Dir:         dir,
		Stdout:      out,
	})
	if closer != nil {
		t.Error("closer != nil, want nil when file disabled")
	}

	log.Info("stdout-only")

	if s := out.String(); !strings.Contains(s, "stdout-only") {
		t.Errorf("stdout = %q, want log line", s)
	}
	if _, err := os.Stat(filepath.Join(dir, "oneday.log")); !os.IsNotExist(err) {
		t.Error("日志文件不应被创建")
	}
}

func TestNewFallsBackWhenDirUnwritable(t *testing.T) {
	// 用一个必然创建失败的目录名（父路径是普通文件）。
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(blocker, "logs")

	out := &syncBuffer{}
	log, closer := New(Config{
		Level:       "info",
		Format:      "text",
		FileEnabled: true,
		Dir:         dir,
		Stdout:      out,
	})
	if closer != nil {
		t.Error("closer != nil, want nil fallback")
	}

	log.Info("fallback")
	if s := out.String(); !strings.Contains(s, "fallback") {
		t.Errorf("stdout = %q, want log line even when file unavailable", s)
	}
}

func TestNewRespectsLevel(t *testing.T) {
	out := &syncBuffer{}
	log, _ := New(Config{
		Level:  "error",
		Format: "text",
		Stdout: out,
	})

	log.Debug("hidden-debug")
	log.Info("hidden-info")
	log.Error("visible-error")

	s := out.String()
	if strings.Contains(s, "hidden-debug") || strings.Contains(s, "hidden-info") {
		t.Errorf("低于 error 级别的日志不应输出: %q", s)
	}
	if !strings.Contains(s, "visible-error") {
		t.Errorf("stdout = %q, want visible-error", s)
	}
}

func TestNewDefaultFormatIsJSON(t *testing.T) {
	out := &syncBuffer{}
	log, _ := New(Config{Level: "info", Format: "unknown", Stdout: out})

	log.Info("x")
	if s := out.String(); !strings.HasPrefix(s, `{"time":`) {
		t.Errorf("stdout = %q, want json output for unknown format", s)
	}
}

func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"debug":   slog.LevelDebug,
		"DEBUG":   slog.LevelDebug,
		"info":    slog.LevelInfo,
		"warn":    slog.LevelWarn,
		"warning": slog.LevelWarn,
		"error":   slog.LevelError,
		"":        slog.LevelInfo,
		"verbose": slog.LevelInfo,
	}
	for in, want := range cases {
		if got := parseLevel(in); got != want {
			t.Errorf("parseLevel(%q) = %v, want %v", in, got, want)
		}
	}
}
