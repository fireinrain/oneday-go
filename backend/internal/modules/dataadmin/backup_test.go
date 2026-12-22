package dataadmin

import (
	"archive/zip"
	"context"
	"errors"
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
