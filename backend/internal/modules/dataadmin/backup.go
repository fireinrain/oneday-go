package dataadmin

import (
	"archive/zip"
	"compress/flate"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ErrBackupNotFound 表示备份任务不存在或已过期。
var ErrBackupNotFound = errors.New("task not found")

// BackupStatus 是备份任务对外状态（JSON 字段与原实现一致）。
type BackupStatus struct {
	TaskID    string  `json:"task_id"`
	Status    string  `json:"status"`
	Progress  int     `json:"progress"`
	Finished  bool    `json:"finished"`
	Cancelled bool    `json:"cancelled"`
	Error     *string `json:"error"`
	ZipSize   *int64  `json:"zip_size"`
	RawSize   *int64  `json:"raw_size"`
	Stamp     *string `json:"stamp"`
}

type backupState struct {
	TaskID    string
	Status    string
	Progress  int
	Finished  bool
	Cancelled bool
	Error     *string
	Created   time.Time
	ZipPath   string
	ZipSize   int64
	RawSize   int64
	Stamp     string
	tmpdir    string
}

// BackupManager 管理唯一的备份任务（与原实现一样同一时间只允许一个）。
type BackupManager struct {
	mu     sync.Mutex
	state  *backupState
	db     *sql.DB
	dbPath string
	dir    string
	now    func() time.Time
	keep   time.Duration
}

// NewBackupManager 创建管理器，并在启动时清空备份目录（幂等）。
func NewBackupManager(db *sql.DB, dbPath string) *BackupManager {
	m := &BackupManager{
		db: db, dbPath: dbPath,
		dir:  filepath.Join(os.TempDir(), "ffs-db-backup"),
		now:  time.Now,
		keep: 60 * time.Minute,
	}
	_ = os.RemoveAll(m.dir)
	_ = os.MkdirAll(m.dir, 0o755)
	return m
}

// Start 提交备份任务；已有任务在跑时返回同一个 task_id。
func (m *BackupManager) Start(_ context.Context) map[string]any {
	m.mu.Lock()
	if m.state != nil && !m.state.Finished {
		id := m.state.TaskID
		m.mu.Unlock()
		return map[string]any{
			"task_id": id, "status": "running",
			"message": "已有备份任务在跑，请等待或使用同一个 task_id 轮询",
		}
	}
	old := m.state
	st := &backupState{
		TaskID: "b" + m.now().Format("20060102150405"),
		Status: "running", Created: m.now(),
	}
	m.state = st
	m.mu.Unlock()

	if old != nil && old.tmpdir != "" {
		_ = os.RemoveAll(old.tmpdir)
	}
	go m.worker(st)
	return map[string]any{"task_id": st.TaskID, "status": "running"}
}

// Get 返回任务状态；不存在或过期返回 ErrBackupNotFound。
func (m *BackupManager) Get(taskID string) (BackupStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, err := m.liveLocked(taskID)
	if err != nil {
		return BackupStatus{}, err
	}
	return viewOf(st), nil
}

// Cancel 取消任务。
func (m *BackupManager) Cancel(taskID string) (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, err := m.liveLocked(taskID)
	if err != nil {
		return nil, err
	}
	if st.Finished {
		return map[string]any{"ok": true, "finished": true, "status": st.Status}, nil
	}
	st.Cancelled = true
	return map[string]any{"ok": true, "finished": false}, nil
}

// Download 返回可下载的 zip 路径与文件名。
func (m *BackupManager) Download(taskID string) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, err := m.liveLocked(taskID)
	if err != nil {
		return "", "", err
	}
	if !st.Finished || st.ZipPath == "" {
		return "", "", ErrBackupNotFound
	}
	if _, err := os.Stat(st.ZipPath); err != nil {
		return "", "", err
	}
	return st.ZipPath, "stock_backup_" + st.Stamp + ".zip", nil
}

// Release 在下载完成后删除产物并清空任务。
func (m *BackupManager) Release(taskID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != nil && m.state.TaskID == taskID {
		if m.state.tmpdir != "" {
			_ = os.RemoveAll(m.state.tmpdir)
		}
		m.state = nil
	}
}

// liveLocked 返回未过期的任务（调用方持锁）。
func (m *BackupManager) liveLocked(taskID string) (*backupState, error) {
	st := m.state
	if st == nil || st.TaskID != taskID {
		return nil, ErrBackupNotFound
	}
	if st.Finished && m.now().Sub(st.Created) > m.keep {
		if st.tmpdir != "" {
			_ = os.RemoveAll(st.tmpdir)
		}
		m.state = nil
		return nil, ErrBackupNotFound
	}
	return st, nil
}

func (m *BackupManager) worker(st *backupState) {
	tmpdir := filepath.Join(m.dir, st.TaskID)
	if err := os.MkdirAll(tmpdir, 0o755); err != nil {
		m.fail(st, err.Error(), 0)
		return
	}
	m.mu.Lock()
	st.tmpdir = tmpdir
	m.mu.Unlock()

	snapshot := filepath.Join(tmpdir, "stock.db")
	_ = os.Remove(snapshot)
	if err := m.snapshot(snapshot); err != nil {
		// 快照失败时把 .db/-wal/-shm 原样打包，至少能拿到原始文件。
		for _, suffix := range []string{"", "-wal", "-shm"} {
			src := m.dbPath + suffix
			if data, rerr := os.ReadFile(src); rerr == nil {
				_ = os.WriteFile(filepath.Join(tmpdir, filepath.Base(src)), data, 0o644)
			}
		}
	}

	if m.isCancelled(st) {
		m.fail(st, "已取消", 0)
		return
	}
	m.setProgress(st, 40)

	stamp := m.now().Format("20060102_1504")
	zipPath := filepath.Join(tmpdir, "stock_backup_"+stamp+".zip")
	entries, _ := os.ReadDir(tmpdir)
	files := make([]string, 0, len(entries))
	rawSize := int64(0)
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) == ".zip" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, filepath.Join(tmpdir, e.Name()))
		rawSize += info.Size()
	}
	total := rawSize
	if total < 1 {
		total = 1
	}

	out, err := os.Create(zipPath)
	if err != nil {
		m.fail(st, err.Error(), 0)
		return
	}
	zw := zip.NewWriter(out)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(w, flate.BestSpeed)
	})

	moved := int64(0)
	cancelled := false
	buf := make([]byte, 1<<20)
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: filepath.Base(path), Method: zip.Deflate})
		if err != nil {
			f.Close()
			continue
		}
		for {
			if m.isCancelled(st) {
				cancelled = true
				break
			}
			n, rerr := f.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					cancelled = true
					break
				}
				moved += int64(n)
				m.setProgress(st, 40+int(moved*55/total))
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				break
			}
		}
		f.Close()
		if cancelled {
			break
		}
	}
	_ = zw.Close()
	_ = out.Close()

	if cancelled {
		_ = os.RemoveAll(tmpdir)
		m.fail(st, "已取消", 0)
		return
	}
	for _, path := range files {
		_ = os.Remove(path)
	}
	info, err := os.Stat(zipPath)
	if err != nil {
		m.fail(st, err.Error(), 0)
		return
	}
	m.mu.Lock()
	st.Finished = true
	st.Status = "done"
	st.Progress = 100
	st.ZipPath = zipPath
	st.ZipSize = info.Size()
	st.RawSize = rawSize
	st.Stamp = stamp
	m.mu.Unlock()
}

// snapshot 用 VACUUM INTO 生成一致性快照（等价于原实现的 sqlite backup API）。
func (m *BackupManager) snapshot(dst string) error {
	_, err := m.db.Exec("VACUUM INTO ?", dst)
	return err
}

func (m *BackupManager) isCancelled(st *backupState) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return st.Cancelled
}

func (m *BackupManager) setProgress(st *backupState, progress int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st.Progress = progress
}

func (m *BackupManager) fail(st *backupState, msg string, progress int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st.Finished = true
	st.Status = "failed"
	st.Error = &msg
	st.Progress = progress
	if st.tmpdir != "" {
		_ = os.RemoveAll(st.tmpdir)
	}
}

func viewOf(st *backupState) BackupStatus {
	v := BackupStatus{
		TaskID: st.TaskID, Status: st.Status, Progress: st.Progress,
		Finished: st.Finished, Cancelled: st.Cancelled, Error: st.Error,
	}
	if st.ZipSize != 0 {
		z := st.ZipSize
		v.ZipSize = &z
	}
	if st.RawSize != 0 {
		r := st.RawSize
		v.RawSize = &r
	}
	if st.Stamp != "" {
		s := st.Stamp
		v.Stamp = &s
	}
	return v
}
