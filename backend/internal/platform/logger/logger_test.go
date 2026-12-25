package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNewWithConfigWritesToStdoutAndFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "oneday-go.log")
	var stdout bytes.Buffer

	log, closer, err := newWithConfig(Config{
		Level: "info", Format: "text", FilePath: path, MaxSizeMB: 1, MaxFiles: 3,
	}, &stdout)
	if err != nil {
		t.Fatalf("newWithConfig: %v", err)
	}
	log.Info("logger smoke test", "component", "test")
	if err := closer.Close(); err != nil {
		t.Fatalf("close logger: %v", err)
	}

	if !strings.Contains(stdout.String(), "logger smoke test") {
		t.Fatalf("stdout missing log record: %q", stdout.String())
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	if !strings.Contains(string(content), "logger smoke test") {
		t.Fatalf("file missing log record: %q", content)
	}

	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Errorf("log directory permissions = %04o, want 0700", got)
	}
	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Errorf("initial log file permissions = %04o, want 0600", got)
	}
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestMultiHandlerAttemptsEveryOutputWhenOneFails(t *testing.T) {
	writeErr := errors.New("simulated output failure")
	var fileOutput bytes.Buffer

	handler := newMultiHandler(
		handlerEntry{name: "stdout", handler: newSlogHandler("info", "text", failingWriter{err: writeErr})},
		handlerEntry{name: "file", handler: newSlogHandler("info", "text", &fileOutput)},
	)
	record := slog.NewRecord(time.Now(), slog.LevelInfo, "must reach file", 0)
	err := handler.Handle(context.Background(), record)
	if !errors.Is(err, writeErr) {
		t.Fatalf("Handle error = %v, want wrapped write error", err)
	}
	if !strings.Contains(fileOutput.String(), "must reach file") {
		t.Fatalf("file output was skipped after stdout failure: %q", fileOutput.String())
	}
}

func TestMultiHandlerAttemptsStdoutWhenFileFails(t *testing.T) {
	writeErr := errors.New("simulated file failure")
	var stdout bytes.Buffer

	handler := newMultiHandler(
		handlerEntry{name: "stdout", handler: newSlogHandler("info", "text", &stdout)},
		handlerEntry{name: "file", handler: newSlogHandler("info", "text", failingWriter{err: writeErr})},
	)
	record := slog.NewRecord(time.Now(), slog.LevelInfo, "must reach stdout", 0)
	err := handler.Handle(context.Background(), record)
	if !errors.Is(err, writeErr) {
		t.Fatalf("Handle error = %v, want wrapped write error", err)
	}
	if !strings.Contains(stdout.String(), "must reach stdout") {
		t.Fatalf("stdout output was skipped after file failure: %q", stdout.String())
	}
}

func TestRotationRetainsConfiguredTotalFileCount(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	log, closer, err := newWithConfig(Config{
		Level: "info", Format: "json", FilePath: path, MaxSizeMB: 1, MaxFiles: 3,
	}, io.Discard)
	if err != nil {
		t.Fatalf("newWithConfig: %v", err)
	}

	message := strings.Repeat("x", 800*1024)
	for i := 0; i < 5; i++ {
		log.Info(message, "sequence", i)
		time.Sleep(10 * time.Millisecond)
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("close logger: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var logFiles []os.DirEntry
	for _, entry := range entries {
		name := entry.Name()
		if name == "app.log" || (strings.HasPrefix(name, "app-") && strings.HasSuffix(name, ".log")) {
			logFiles = append(logFiles, entry)
		}
	}
	if got := len(logFiles); got != 3 {
		t.Fatalf("retained log file count = %d, want 3; files=%v", got, names(logFiles))
	}
	for _, entry := range logFiles {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() > 1<<20 {
			t.Errorf("%s size = %d, exceeds 1 MiB", entry.Name(), info.Size())
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s permissions = %04o, want 0600", entry.Name(), info.Mode().Perm())
		}
	}
}

func TestConcurrentWritesProduceValidCompleteRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "app.log")
	log, closer, err := newWithConfig(Config{
		Level: "info", Format: "json", FilePath: path, MaxSizeMB: 10, MaxFiles: 3,
	}, io.Discard)
	if err != nil {
		t.Fatalf("newWithConfig: %v", err)
	}

	const workers = 8
	const writesPerWorker = 50
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < writesPerWorker; i++ {
				log.Info("concurrent record", "worker", worker, "sequence", i)
			}
		}(worker)
	}
	wg.Wait()
	if err := closer.Close(); err != nil {
		t.Fatalf("close logger: %v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(content), []byte("\n"))
	want := workers * writesPerWorker
	if len(lines) != want {
		t.Fatalf("record count = %d, want %d", len(lines), want)
	}
	for i, line := range lines {
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("record %d is not valid JSON: %v", i, err)
		}
	}
}

func TestConfigFromEnvReadsOverrides(t *testing.T) {
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_FORMAT", "text")
	t.Setenv("LOG_FILE", "var/logs/service.log")
	t.Setenv("LOG_MAX_SIZE_MB", "2")
	t.Setenv("LOG_MAX_FILES", "4")

	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	if cfg.Level != "debug" || cfg.Format != "text" || cfg.FilePath != "var/logs/service.log" {
		t.Fatalf("unexpected log config: %+v", cfg)
	}
	if cfg.MaxSizeMB != 2 || cfg.MaxFiles != 4 {
		t.Fatalf("unexpected rotation config: %+v", cfg)
	}
}

func TestConfigFromEnvRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "unknown level", key: "LOG_LEVEL", value: "verbose"},
		{name: "unknown format", key: "LOG_FORMAT", value: "yaml"},
		{name: "non-integer size", key: "LOG_MAX_SIZE_MB", value: "1.5"},
		{name: "zero size", key: "LOG_MAX_SIZE_MB", value: "0"},
		{name: "zero file count", key: "LOG_MAX_FILES", value: "0"},
		{name: "one total file", key: "LOG_MAX_FILES", value: "1"},
		{name: "too many files", key: "LOG_MAX_FILES", value: "101"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LOG_LEVEL", "info")
			t.Setenv("LOG_FORMAT", "json")
			t.Setenv("LOG_FILE", "logs/app.log")
			t.Setenv("LOG_MAX_SIZE_MB", "1")
			t.Setenv("LOG_MAX_FILES", "3")
			t.Setenv(tt.key, tt.value)
			if _, err := ConfigFromEnv(); err == nil {
				t.Fatalf("ConfigFromEnv accepted %s=%q", tt.key, tt.value)
			}
		})
	}
}

func TestExistingLogDirectoryMustBePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not enforced the same way on Windows")
	}
	dir := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "app.log")
	_, closer, err := newWithConfig(Config{
		Level: "info", Format: "text", FilePath: path, MaxSizeMB: 1, MaxFiles: 3,
	}, io.Discard)
	if closer != nil {
		_ = closer.Close()
	}
	if err == nil {
		t.Fatal("expected insecure log directory to be rejected")
	}
}

func names(entries []os.DirEntry) []string {
	result := make([]string, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry.Name())
	}
	return result
}
