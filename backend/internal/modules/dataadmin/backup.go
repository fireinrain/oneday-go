package dataadmin

import (
	"archive/zip"
	"compress/flate"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/migrations"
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
	mu      sync.Mutex
	state   *backupState
	db      *sql.DB
	dbPath  string
	dir     string
	now     func() time.Time
	keep    time.Duration
	dialect database.Dialect

	// rootCtx 由 SetRootContext 注入；Shutdown 时取消并等待后台任务。
	rootCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewBackupManager 创建管理器，并在启动时清空备份目录（幂等）。
func NewBackupManager(db *sql.DB, dbPath string) *BackupManager {
	m := &BackupManager{
		db: db, dbPath: dbPath,
		dir:     filepath.Join(os.TempDir(), "ffs-db-backup"),
		now:     time.Now,
		keep:    60 * time.Minute,
		dialect: database.SQLiteDialect(),
		rootCtx: context.Background(),
	}
	if err := os.RemoveAll(m.dir); err != nil {
		slog.Default().Warn("备份目录清理失败", "dir", m.dir, "error", err)
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		slog.Default().Warn("备份目录创建失败，备份任务启动时会再次重试", "dir", m.dir, "error", err)
	}
	return m
}

// SetRootContext 注入应用 root Context；取消它会中断进行中的备份。
func (m *BackupManager) SetRootContext(ctx context.Context) *BackupManager {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	m.rootCtx, m.cancel = context.WithCancel(ctx)
	m.mu.Unlock()
	return m
}

func (m *BackupManager) workerContext() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rootCtx == nil {
		return context.Background()
	}
	return m.rootCtx
}

// Shutdown 取消进行中的备份并等待后台 goroutine 退出（或 ctx 到期）。
func (m *BackupManager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	if m.state != nil && !m.state.Finished {
		m.state.Cancelled = true
	}
	m.mu.Unlock()
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SetDialect 设置数据库方言（非 SQLite 时走逻辑导出）。
func (m *BackupManager) SetDialect(d database.Dialect) *BackupManager {
	if d != nil {
		m.dialect = d
	}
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
		removeTempDir(old.tmpdir)
	}
	m.wg.Add(1)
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
			removeTempDir(m.state.tmpdir)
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
			removeTempDir(st.tmpdir)
		}
		m.state = nil
		return nil, ErrBackupNotFound
	}
	return st, nil
}

func (m *BackupManager) worker(st *backupState) {
	defer m.wg.Done()
	ctx := m.workerContext()
	tmpdir := filepath.Join(m.dir, st.TaskID)
	if err := os.MkdirAll(tmpdir, 0o755); err != nil {
		m.failErr(st, "创建备份临时目录失败，请稍后重试", err)
		return
	}
	m.mu.Lock()
	st.tmpdir = tmpdir
	m.mu.Unlock()

	if ctx.Err() != nil {
		m.fail(st, "已取消", 0)
		return
	}
	if m.dialect.Name() == "sqlite" {
		snapshot := filepath.Join(tmpdir, "stock.db")
		if err := os.Remove(snapshot); err != nil && !os.IsNotExist(err) {
			m.failErr(st, "清理旧快照失败，请稍后重试", err)
			return
		}
		if err := m.snapshot(snapshot); err != nil {
			// 快照失败时把 .db/-wal/-shm 原样打包，至少能拿到原始文件（流式复制，不整文件读入内存）。
			for _, suffix := range []string{"", "-wal", "-shm"} {
				src := m.dbPath + suffix
				if rerr := copyFileStream(src, filepath.Join(tmpdir, filepath.Base(src))); rerr != nil && !os.IsNotExist(rerr) {
					continue
				}
			}
		}
	} else {
		// PostgreSQL / MySQL：无法在进程内做物理快照，改为逻辑导出
		// （data.sql + 方言 schema + manifest），可直接恢复到空库。
		if err := m.logicalDump(ctx, tmpdir); err != nil {
			m.failErr(st, "导出数据库失败，请稍后重试", err)
			return
		}
	}

	if m.isCancelled(st) {
		m.fail(st, "已取消", 0)
		return
	}
	m.setProgress(st, 40)

	stamp := m.now().Format("20060102_1504")
	zipPath := filepath.Join(tmpdir, "stock_backup_"+stamp+".zip")
	entries, err := os.ReadDir(tmpdir)
	if err != nil {
		m.failErr(st, "读取备份临时目录失败，请稍后重试", err)
		return
	}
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
		m.failErr(st, "创建备份文件失败，请稍后重试", err)
		return
	}
	zw := zip.NewWriter(out)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(w, flate.BestSpeed)
	})

	moved := int64(0)
	cancelled := false
	var packErr error
	buf := make([]byte, 1<<20)
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			packErr = fmt.Errorf("打开待打包文件 %s: %w", filepath.Base(path), err)
			break
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: filepath.Base(path), Method: zip.Deflate})
		if err != nil {
			f.Close() // 只读句柄，关闭失败不影响后续错误上报
			packErr = fmt.Errorf("写入 zip 头 %s: %w", filepath.Base(path), err)
			break
		}
		for {
			if m.isCancelled(st) {
				cancelled = true
				break
			}
			n, rerr := f.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					packErr = fmt.Errorf("写入 zip 内容 %s: %w", filepath.Base(path), werr)
					break
				}
				moved += int64(n)
				m.setProgress(st, 40+int(moved*55/total))
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				packErr = fmt.Errorf("读取待打包文件 %s: %w", filepath.Base(path), rerr)
				break
			}
		}
		f.Close() // 只读句柄，关闭失败无业务影响
		if cancelled || packErr != nil {
			break
		}
	}
	if err := zw.Close(); err != nil && packErr == nil && !cancelled {
		packErr = fmt.Errorf("关闭 zip 失败: %w", err)
	}
	if err := out.Close(); err != nil && packErr == nil && !cancelled {
		packErr = fmt.Errorf("关闭备份文件失败: %w", err)
	}

	if cancelled {
		removeTempDir(tmpdir)
		m.fail(st, "已取消", 0)
		return
	}
	if packErr != nil {
		removeTempDir(tmpdir)
		m.failErr(st, "打包备份文件失败，请稍后重试", packErr)
		return
	}
	for _, path := range files {
		if err := os.Remove(path); err != nil {
			slog.Default().Debug("清理已打包的临时文件失败", "path", path, "error", err)
		}
	}
	info, err := os.Stat(zipPath)
	if err != nil {
		m.failErr(st, "读取备份文件信息失败，请稍后重试", err)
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

// logicalDump 逻辑导出：逐表 INSERT + 方言 schema + manifest。
func (m *BackupManager) logicalDump(ctx context.Context, dir string) error {
	rows, err := m.db.QueryContext(ctx, m.dialect.ListTablesQuery())
	if err != nil {
		return err
	}
	tables := make([]string, 0, 64)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		tables = append(tables, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	out, err := os.Create(filepath.Join(dir, "data.sql"))
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := fmt.Fprintf(out, "-- oneday-go logical backup\n-- dialect: %s\n-- created: %s\n\n",
		m.dialect.Name(), m.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)); err != nil {
		return fmt.Errorf("写入 data.sql 头失败: %w", err)
	}

	total := 0
	for i, table := range tables {
		n, err := dumpTable(ctx, m.db, m.dialect, out, table)
		if err != nil {
			return fmt.Errorf("导出 %s: %w", table, err)
		}
		total += n
		if i%8 == 0 {
			m.setProgress(m.state, 10+int(float64(i)/float64(len(tables)+1)*20))
		}
	}

	fsys := backupSchemaFS(m.dialect)
	if fsys != nil {
		if err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".sql") {
				return nil
			}
			body, rerr := fs.ReadFile(fsys, path)
			if rerr != nil {
				return fmt.Errorf("读取内嵌 schema %s: %w", path, rerr)
			}
			return os.WriteFile(filepath.Join(dir, "schema_"+filepath.Base(path)), body, 0o644)
		}); err != nil {
			return fmt.Errorf("导出 schema 文件失败: %w", err)
		}
	}

	manifest, err := json.MarshalIndent(map[string]any{
		"dialect": m.dialect.Name(), "tables": len(tables), "rows": total,
		"created_at": m.now().In(timeutil.CN).Format(timeutil.DateTimeLayout),
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("生成 manifest.json 失败: %w", err)
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0o644)
}

func backupSchemaFS(d database.Dialect) fs.FS {
	switch d.Name() {
	case "postgres":
		return migrations.Postgres
	case "mysql":
		return migrations.MySQL
	default:
		return migrations.FS
	}
}

// dumpTable 把单表写成 INSERT 语句，返回行数。
func dumpTable(ctx context.Context, db *sql.DB, d database.Dialect, w io.Writer, table string) (int, error) {
	rows, err := db.QueryContext(ctx, "SELECT * FROM "+d.QuoteIdent(table))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = d.QuoteIdent(c)
	}
	colSQL := strings.Join(quoted, ", ")

	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	mysql := d.Name() == "mysql"
	n := 0
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return n, err
		}
		lits := make([]string, len(vals))
		for i, v := range vals {
			lits[i] = sqlLiteral(v, mysql)
		}
		if _, err := fmt.Fprintf(w, "INSERT INTO %s(%s) VALUES(%s);\n",
			d.QuoteIdent(table), colSQL, strings.Join(lits, ", ")); err != nil {
			return n, err
		}
		n++
	}
	return n, rows.Err()
}

// sqlLiteral 把驱动值写成 SQL 字面量。
// 注：本项目数据无二进制列；[]byte 按文本处理。
func sqlLiteral(v any, mysql bool) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "NULL"
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case []byte:
		return quoteLiteral(string(x), mysql)
	case string:
		return quoteLiteral(x, mysql)
	case time.Time:
		return quoteLiteral(x.In(timeutil.CN).Format(timeutil.DateTimeLayout), mysql)
	default:
		return quoteLiteral(fmt.Sprint(x), mysql)
	}
}

// quoteLiteral 转义字符串字面量（MySQL 还需转义反斜杠）。
func quoteLiteral(s string, mysql bool) string {
	if mysql {
		s = strings.ReplaceAll(s, "\\", "\\\\")
	}
	s = strings.ReplaceAll(s, "'", "''")
	return "'" + s + "'"
}

// snapshot 用 VACUUM INTO 生成一致性快照（等价于原实现的 sqlite backup API）。
func (m *BackupManager) snapshot(dst string) error {
	_, err := m.db.Exec("VACUUM INTO ?", dst)
	return err
}

func (m *BackupManager) isCancelled(st *backupState) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st.Cancelled {
		return true
	}
	return m.rootCtx != nil && m.rootCtx.Err() != nil
}

// copyFileStream 把 src 流式复制到 dst（不整文件读入内存）。
func copyFileStream(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close() // 复制已失败，关闭错误不再覆盖原始错误
		return err
	}
	return out.Close()
}

func (m *BackupManager) setProgress(st *backupState, progress int) {
	if st == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st.Progress = progress
}

// failErr 记录原始错误到服务端日志，任务状态只保存稳定文案。
func (m *BackupManager) failErr(st *backupState, msg string, err error) {
	slog.Default().Error("备份任务失败", "task_id", st.TaskID, "error", err)
	m.fail(st, msg, 0)
}

func (m *BackupManager) fail(st *backupState, msg string, progress int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st.Finished = true
	st.Status = "failed"
	st.Error = &msg
	st.Progress = progress
	if st.tmpdir != "" {
		removeTempDir(st.tmpdir)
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

// removeTempDir 清理备份临时目录；失败只记录告警，不影响任务状态返回。
func removeTempDir(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		slog.Default().Warn("备份临时目录清理失败", "dir", dir, "error", err)
	}
}
