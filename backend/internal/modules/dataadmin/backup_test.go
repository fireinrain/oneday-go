package dataadmin

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
)

func newBackupTestManager(t *testing.T) *BackupManager {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "stock.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE t(id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		if _, err := db.Exec(`INSERT INTO t(v) VALUES(?)`, strings.Repeat("x", 200)); err != nil {
			t.Fatal(err)
		}
	}
	return NewBackupManager(db, dbPath)
}

func startAndWait(t *testing.T, mgr *BackupManager) string {
	t.Helper()
	res := mgr.Start(context.Background())
	id, ok := res["task_id"].(string)
	if !ok || id == "" {
		t.Fatalf("start = %v", res)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		st, err := mgr.Get(id)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if st.Finished {
			if st.Status != "done" || st.Progress != 100 {
				t.Fatalf("status = %+v", st)
			}
			return id
		}
		if time.Now().After(deadline) {
			t.Fatal("备份超时")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestBackupLifecycle(t *testing.T) {
	mgr := newBackupTestManager(t)
	id := startAndWait(t, mgr)

	path, filename, err := mgr.Download(id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filename, "stock_backup_") || !strings.HasSuffix(filename, ".zip") {
		t.Fatalf("filename = %s", filename)
	}

	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	defer zr.Close()
	var entry *zip.File
	for _, f := range zr.File {
		if f.Name == "stock.db" {
			entry = f
		}
	}
	if entry == nil {
		t.Fatalf("zip 中缺少 stock.db: %v", zr.File)
	}
	rc, err := entry.Open()
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 16)
	if _, err := rc.Read(head); err != nil {
		t.Fatal(err)
	}
	rc.Close()
	if string(head) != "SQLite format 3\x00" {
		t.Fatalf("快照不是 SQLite 文件: %q", head)
	}

	// 下载完成后释放，任务消失。
	mgr.Release(id)
	if _, err := mgr.Get(id); !errors.Is(err, ErrBackupNotFound) {
		t.Fatalf("release 后应 404: %v", err)
	}
}

func TestBackupExpiryAndCancel(t *testing.T) {
	mgr := newBackupTestManager(t)
	id := startAndWait(t, mgr)

	// 已结束的任务取消是幂等的。
	res, err := mgr.Cancel(id)
	if err != nil || res["finished"] != true {
		t.Fatalf("cancel = %v, %v", res, err)
	}

	// 过期后自动清理。
	mgr.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, err := mgr.Get(id); !errors.Is(err, ErrBackupNotFound) {
		t.Fatalf("expired: %v", err)
	}
}

func TestSQLLiteral(t *testing.T) {
	cases := []struct {
		in    any
		mysql bool
		want  string
	}{
		{nil, false, "NULL"},
		{int64(5), false, "5"},
		{2.5, false, "2.5"},
		{math.NaN(), false, "NULL"},
		{true, false, "1"},
		{"it's", false, "'it''s'"},
		{`a\b`, false, `'a\b'`},
		{`a\b`, true, `'a\\b'`},
		{[]byte("xy"), false, "'xy'"},
	}
	for _, tc := range cases {
		if got := sqlLiteral(tc.in, tc.mysql); got != tc.want {
			t.Errorf("sqlLiteral(%v, %v) = %q, want %q", tc.in, tc.mysql, got, tc.want)
		}
	}
}

func TestLogicalDump(t *testing.T) {
	mgr := newBackupTestManager(t)
	if _, err := mgr.db.Exec(`INSERT INTO t(v) VALUES('it''s a \ test')`); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := mgr.logicalDump(context.Background(), dir); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "data.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `INSERT INTO "t"(`) {
		t.Fatalf("data.sql 不含插入语句: %.200s", string(data))
	}
	if !strings.Contains(string(data), `'it''s a \ test'`) {
		t.Fatalf("字符串转义不正确: %.400s", string(data))
	}

	manifestRaw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest["dialect"] != "sqlite" || manifest["tables"].(float64) < 1 {
		t.Fatalf("manifest = %v", manifest)
	}

	if schema, err := os.ReadFile(filepath.Join(dir, "schema_0001_baseline.sql")); err != nil || len(schema) == 0 {
		t.Fatalf("schema 导出失败: %v", err)
	}
}
