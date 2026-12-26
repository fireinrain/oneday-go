package logger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotationKeepsOneActiveAndTwoBackups(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过依赖真实轮转的用例")
	}
	dir := t.TempDir()
	out := &syncBuffer{}
	log, closer := New(Config{
		Level:       "info",
		Format:      "json",
		FileEnabled: true,
		Dir:         dir,
		Filename:    "oneday.log",
		MaxSizeMB:   1,
		MaxBackups:  2,
		Stdout:      out,
	})
	if closer == nil {
		t.Fatal("closer = nil, want file writer")
	}

	// 每行约 200B，写 3MB 足以触发多次轮转。
	pad := strings.Repeat("x", 180)
	for i := 0; i < 16000; i++ {
		log.Info("rotate-probe", "i", i, "pad", pad)
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	t.Logf("轮转后目录内文件: %v", names)
	// 至少发生过轮转，否则本用例没有验证到上限。
	if len(entries) < 2 {
		t.Fatalf("日志文件数 = %d，说明未触发轮转: %v", len(entries), names)
	}
	// 1 个活跃 + 2 个归档 = 最多 3 个文件。
	if len(entries) > 3 {
		t.Fatalf("日志文件数 = %d，超过 3 个上限: %v", len(entries), names)
	}
	if _, err := os.Stat(filepath.Join(dir, "oneday.log")); err != nil {
		t.Fatalf("活跃日志文件应存在: %v", err)
	}
}
