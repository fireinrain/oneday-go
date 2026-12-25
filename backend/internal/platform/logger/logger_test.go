package logger

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestNewWithConfigWritesToStdoutAndFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "app.log")
	var stdout bytes.Buffer

	log, closer, err := newWithConfig(Config{
		Level: "info", Format: "text", FilePath: path, MaxSizeBytes: 1024, MaxFiles: 3,
	}, &stdout)
	if err != nil {
		t.Fatalf("newWithConfig: %v", err)
	}
	log.Info("hello logger", "component", "test")
	if err := closer.Close(); err != nil {
		t.Fatalf("close logger: %v", err)
	}

	if !strings.Contains(stdout.String(), "hello logger") {
		t.Fatalf("stdout missing log entry: %q", stdout.String())
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	if !strings.Contains(string(content), "hello logger") {
		t.Fatalf("log file missing entry: %q", content)
	}
}

func TestRollingWriterKeepsAtMostConfiguredFileCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	w, err := newRollingWriter(path, 5, 3)
	if err != nil {
		t.Fatalf("newRollingWriter: %v", err)
	}
	for _, entry := range []string{"first\n", "second\n", "third\n"} {
		if _, err := w.Write([]byte(entry)); err != nil {
			t.Fatalf("write %q: %v", entry, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	for _, name := range []string{"app.log", "app.log.1", "app.log.2"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), name)); err != nil {
			t.Errorf("expected retained file %s: %v", name, err)
		}
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Errorf("unexpected fourth file: %v", err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "third\n" {
		t.Errorf("current log = %q, want third entry", current)
	}
}

func TestRollingWriterRotatesOversizedExistingFileOnStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	if err := os.WriteFile(path, []byte("123456"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := newRollingWriter(path, 5, 3)
	if err != nil {
		t.Fatalf("newRollingWriter: %v", err)
	}
	defer w.Close()

	backup, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if string(backup) != "123456" {
		t.Errorf("backup = %q, want original content", backup)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 0 {
		t.Errorf("new current size = %d, want 0", info.Size())
	}
}

func TestRollingWriterConcurrentWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	w, err := newRollingWriter(path, 1<<20, 3)
	if err != nil {
		t.Fatalf("newRollingWriter: %v", err)
	}
	defer w.Close()

	const goroutines, writes = 8, 50
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < writes; i++ {
				if _, err := w.Write([]byte(fmt.Sprintf("%d:%d\n", id, i))); err != nil {
					t.Errorf("concurrent write: %v", err)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
