// Package logger 构造项目统一的结构化日志器（log/slog）。
package logger

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	defaultFilePath = "logs/oneday-go.log"
	defaultMaxSize  = 1 << 20 // 1 MiB
	defaultMaxFiles = 3      // 当前文件 + 两个历史文件
	maxFilesLimit   = 100
)

// Config 控制日志级别、格式和滚动文件参数。MaxFiles 包含当前文件。
type Config struct {
	Level        string
	Format       string
	FilePath     string
	MaxSizeBytes int64
	MaxFiles     int
}

// DefaultConfig 返回默认日志配置。
func DefaultConfig() Config {
	return Config{
		Level: "info", Format: "json", FilePath: defaultFilePath,
		MaxSizeBytes: defaultMaxSize, MaxFiles: defaultMaxFiles,
	}
}

// New 创建仅输出到 stdout 的日志器，保留旧接口以兼容现有调用方。
func New(level, format string) *slog.Logger {
	return slog.New(newHandler(level, format, os.Stdout))
}

// NewFromEnv 保留旧的 stdout-only 接口。
func NewFromEnv() *slog.Logger {
	return New(os.Getenv("LOG_LEVEL"), os.Getenv("LOG_FORMAT"))
}

// NewFromEnvWithCloser 创建 stdout + 滚动文件日志器。
// 支持 LOG_LEVEL、LOG_FORMAT、LOG_FILE、LOG_MAX_SIZE_MB、LOG_MAX_FILES。
func NewFromEnvWithCloser() (*slog.Logger, io.Closer, error) {
	cfg := DefaultConfig()
	if v := strings.TrimSpace(os.Getenv("LOG_LEVEL")); v != "" {
		cfg.Level = v
	}
	if v := strings.TrimSpace(os.Getenv("LOG_FORMAT")); v != "" {
		cfg.Format = v
	}
	if v := strings.TrimSpace(os.Getenv("LOG_FILE")); v != "" {
		cfg.FilePath = v
	}
	if v := strings.TrimSpace(os.Getenv("LOG_MAX_SIZE_MB")); v != "" {
		mb, err := strconv.ParseInt(v, 10, 64)
		if err != nil || mb < 1 || mb > int64(^uint64(0)>>1)/(1<<20) {
			return nil, nil, fmt.Errorf("无效的 LOG_MAX_SIZE_MB=%q：必须是正整数", v)
		}
		cfg.MaxSizeBytes = mb << 20
	}
	if v := strings.TrimSpace(os.Getenv("LOG_MAX_FILES")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxFilesLimit {
			return nil, nil, fmt.Errorf("无效的 LOG_MAX_FILES=%q：必须在 1 到 %d 之间", v, maxFilesLimit)
		}
		cfg.MaxFiles = n
	}
	return NewWithConfig(cfg)
}

// NewWithConfig 创建同时写入 stdout 和滚动日志文件的日志器。
// 调用方必须在进程退出前关闭返回的 io.Closer。
func NewWithConfig(cfg Config) (*slog.Logger, io.Closer, error) {
	return newWithConfig(cfg, os.Stdout)
}

func newWithConfig(cfg Config, stdout io.Writer) (*slog.Logger, io.Closer, error) {
	defaults := DefaultConfig()
	if cfg.FilePath == "" {
		cfg.FilePath = defaults.FilePath
	}
	if cfg.MaxSizeBytes <= 0 {
		cfg.MaxSizeBytes = defaults.MaxSizeBytes
	}
	if cfg.MaxFiles <= 0 {
		cfg.MaxFiles = defaults.MaxFiles
	}
	if cfg.MaxFiles > maxFilesLimit {
		return nil, nil, fmt.Errorf("日志文件数量不能超过 %d", maxFilesLimit)
	}
	if stdout == nil {
		stdout = os.Stdout
	}

	file, err := newRollingWriter(cfg.FilePath, cfg.MaxSizeBytes, cfg.MaxFiles)
	if err != nil {
		return nil, nil, fmt.Errorf("创建日志文件 %s: %w", cfg.FilePath, err)
	}
	return slog.New(newHandler(cfg.Level, cfg.Format, io.MultiWriter(stdout, file))), file, nil
}

func newHandler(level, format string, dst io.Writer) slog.Handler {
	var lv slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lv = slog.LevelDebug
	case "warn", "warning":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lv}
	if strings.EqualFold(strings.TrimSpace(format), "text") {
		return slog.NewTextHandler(dst, opts)
	}
	return slog.NewJSONHandler(dst, opts)
}

// rollingWriter 并发安全地按大小滚动日志文件。
// maxFiles 包含当前文件：3 表示 app.log、app.log.1、app.log.2。
type rollingWriter struct {
	mu       sync.Mutex
	file     *os.File
	path     string
	maxSize  int64
	maxFiles int
	size     int64
}

func newRollingWriter(path string, maxSize int64, maxFiles int) (*rollingWriter, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("日志文件路径不能为空")
	}
	if maxSize <= 0 {
		maxSize = defaultMaxSize
	}
	if maxFiles <= 0 {
		maxFiles = defaultMaxFiles
	}
	if maxFiles > maxFilesLimit {
		return nil, fmt.Errorf("日志文件数量不能超过 %d", maxFilesLimit)
	}
	path = filepath.Clean(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建日志目录: %w", err)
	}

	w := &rollingWriter{path: path, maxSize: maxSize, maxFiles: maxFiles}
	if err := w.open(); err != nil {
		return nil, err
	}
	// 异常退出后若当前文件已超限，在启动时先滚动。
	if w.size > w.maxSize {
		if err := w.rotate(); err != nil {
			_ = w.Close()
			return nil, err
		}
	}
	return w, nil
}

func (w *rollingWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.file, w.size = f, info.Size()
	return nil
}

func (w *rollingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		return 0, os.ErrClosed
	}
	if len(p) == 0 {
		return 0, nil
	}
	// 不拆分单条日志；单条记录本身超限时会独占一个文件。
	if w.size > 0 && w.size+int64(len(p)) > w.maxSize {
		if err := w.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rollingWriter) rotate() error {
	if w.file != nil {
		if err := w.file.Close(); err != nil {
			w.file = nil
			return fmt.Errorf("关闭当前日志文件: %w", err)
		}
		w.file = nil
	}

	var rotateErr error
	if w.maxFiles <= 1 {
		rotateErr = removeIfExists(w.path)
	} else {
		rotateErr = removeIfExists(backupPath(w.path, w.maxFiles-1))
		if rotateErr == nil {
			for i := w.maxFiles - 2; i >= 1; i-- {
				if err := renameIfExists(backupPath(w.path, i), backupPath(w.path, i+1)); err != nil {
					rotateErr = err
					break
				}
			}
		}
		if rotateErr == nil {
			rotateErr = renameIfExists(w.path, backupPath(w.path, 1))
		}
	}

	openErr := w.open()
	if rotateErr != nil {
		return rotateErr
	}
	if openErr != nil {
		return fmt.Errorf("重新打开日志文件: %w", openErr)
	}
	return nil
}

func (w *rollingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

func backupPath(path string, index int) string {
	return path + "." + strconv.Itoa(index)
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除日志文件 %s: %w", path, err)
	}
	return nil
}

func renameIfExists(from, to string) error {
	if err := os.Rename(from, to); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("滚动日志文件 %s -> %s: %w", from, to, err)
	}
	return nil
}
