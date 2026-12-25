// Package logger 构造项目统一的结构化日志器（log/slog）。
package logger

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/natefinch/lumberjack.v2"
)

const (
	defaultFilePath = "logs/oneday-go.log"
	defaultMaxSize  = 1 // MiB
	defaultMaxFiles = 3 // 当前文件 + 两个备份
	maxLogSizeMB    = 1024
	maxLogFiles     = 100
)

// Config 控制日志级别、格式和滚动文件参数。
// MaxFiles 包含当前文件，例如 3 表示当前文件和两个历史文件。
type Config struct {
	Level     string
	Format    string
	FilePath  string
	MaxSizeMB int
	MaxFiles  int
}

// DefaultConfig 返回项目默认日志配置。
func DefaultConfig() Config {
	return Config{
		Level: "info", Format: "json", FilePath: defaultFilePath,
		MaxSizeMB: defaultMaxSize, MaxFiles: defaultMaxFiles,
	}
}

// New 创建仅输出到 stdout 的日志器，保留原有接口以兼容旧调用方。
func New(level, format string) *slog.Logger {
	if strings.TrimSpace(level) == "" {
		level = "info"
	}
	if strings.TrimSpace(format) == "" {
		format = "json"
	}
	if _, err := parseLevel(level); err != nil {
		level = "info"
	}
	return slog.New(newSlogHandler(level, format, os.Stdout))
}

// NewFromEnv 创建仅输出到 stdout 的日志器，保留原有接口以兼容旧调用方。
func NewFromEnv() *slog.Logger {
	return New(os.Getenv("LOG_LEVEL"), os.Getenv("LOG_FORMAT"))
}

// NewFromEnvWithCloser 从环境变量创建 stdout + 滚动文件日志器。
// 调用方必须在进程退出前关闭返回的 io.Closer。
func NewFromEnvWithCloser() (*slog.Logger, io.Closer, error) {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return nil, nil, err
	}
	return NewWithConfig(cfg)
}

// ConfigFromEnv 读取日志环境变量并校验配置。
//
// 支持 LOG_LEVEL、LOG_FORMAT、LOG_FILE、LOG_MAX_SIZE_MB 和 LOG_MAX_FILES。
func ConfigFromEnv() (Config, error) {
	cfg := DefaultConfig()
	if value := strings.TrimSpace(os.Getenv("LOG_LEVEL")); value != "" {
		cfg.Level = value
	}
	if value := strings.TrimSpace(os.Getenv("LOG_FORMAT")); value != "" {
		cfg.Format = value
	}
	if value := strings.TrimSpace(os.Getenv("LOG_FILE")); value != "" {
		cfg.FilePath = value
	}
	if value := strings.TrimSpace(os.Getenv("LOG_MAX_SIZE_MB")); value != "" {
		size, err := strconv.Atoi(value)
		if err != nil {
			return Config{}, fmt.Errorf("LOG_MAX_SIZE_MB 必须是整数: %w", err)
		}
		if size < 1 || size > maxLogSizeMB {
			return Config{}, fmt.Errorf("LOG_MAX_SIZE_MB 必须在 1 到 %d 之间", maxLogSizeMB)
		}
		cfg.MaxSizeMB = size
	}
	if value := strings.TrimSpace(os.Getenv("LOG_MAX_FILES")); value != "" {
		count, err := strconv.Atoi(value)
		if err != nil {
			return Config{}, fmt.Errorf("LOG_MAX_FILES 必须是整数: %w", err)
		}
		if count < 2 || count > maxLogFiles {
			return Config{}, fmt.Errorf("LOG_MAX_FILES 必须在 2 到 %d 之间", maxLogFiles)
		}
		cfg.MaxFiles = count
	}
	return normalizeConfig(cfg)
}

// NewWithConfig 创建同时写入 stdout 和滚动日志文件的日志器。
func NewWithConfig(cfg Config) (*slog.Logger, io.Closer, error) {
	return newWithConfig(cfg, os.Stdout)
}

func newWithConfig(cfg Config, stdout io.Writer) (*slog.Logger, io.Closer, error) {
	cfg, err := normalizeConfig(cfg)
	if err != nil {
		return nil, nil, err
	}
	if stdout == nil {
		return nil, nil, errors.New("stdout writer 不能为空")
	}
	if err := prepareLogFile(cfg.FilePath); err != nil {
		return nil, nil, fmt.Errorf("准备日志文件: %w", err)
	}

	fileWriter := &lumberjack.Logger{
		Filename:   cfg.FilePath,
		MaxSize:    cfg.MaxSizeMB,
		MaxBackups: cfg.MaxFiles - 1,
		// 备份文件名使用 UTC 时间，便于跨环境排查和排序。
		LocalTime: false,
		Compress:  false,
	}
	handler := newMultiHandler(
		handlerEntry{name: "stdout", handler: newSlogHandler(cfg.Level, cfg.Format, stdout)},
		handlerEntry{name: "file", handler: newSlogHandler(cfg.Level, cfg.Format, fileWriter)},
	)
	return slog.New(handler), fileWriter, nil
}

func normalizeConfig(cfg Config) (Config, error) {
	defaults := DefaultConfig()
	if strings.TrimSpace(cfg.Level) == "" {
		cfg.Level = defaults.Level
	}
	cfg.Level = strings.ToLower(strings.TrimSpace(cfg.Level))
	if _, err := parseLevel(cfg.Level); err != nil {
		return Config{}, err
	}

	if strings.TrimSpace(cfg.Format) == "" {
		cfg.Format = defaults.Format
	}
	cfg.Format = strings.ToLower(strings.TrimSpace(cfg.Format))
	if cfg.Format != "json" && cfg.Format != "text" {
		return Config{}, fmt.Errorf("LOG_FORMAT 只支持 json 或 text，收到 %q", cfg.Format)
	}

	if strings.TrimSpace(cfg.FilePath) == "" {
		cfg.FilePath = defaults.FilePath
	}
	cfg.FilePath = filepath.Clean(strings.TrimSpace(cfg.FilePath))
	if cfg.FilePath == "." || filepath.Base(cfg.FilePath) == "." {
		return Config{}, errors.New("日志文件路径必须指向一个文件")
	}

	if cfg.MaxSizeMB == 0 {
		cfg.MaxSizeMB = defaults.MaxSizeMB
	}
	if cfg.MaxSizeMB < 1 || cfg.MaxSizeMB > maxLogSizeMB {
		return Config{}, fmt.Errorf("LOG_MAX_SIZE_MB 必须在 1 到 %d 之间", maxLogSizeMB)
	}

	if cfg.MaxFiles == 0 {
		cfg.MaxFiles = defaults.MaxFiles
	}
	// lumberjack 将 MaxBackups=0 定义为“不限制备份数量”，因此最少保留两个文件。
	if cfg.MaxFiles < 2 || cfg.MaxFiles > maxLogFiles {
		return Config{}, fmt.Errorf("LOG_MAX_FILES 必须在 2 到 %d 之间", maxLogFiles)
	}
	return cfg, nil
}

func parseLevel(value string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("LOG_LEVEL 不支持 %q（可选 debug/info/warn/error）", value)
	}
}

func newSlogHandler(level, format string, dst io.Writer) slog.Handler {
	lv, err := parseLevel(level)
	if err != nil {
		lv = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lv}
	if strings.EqualFold(strings.TrimSpace(format), "text") {
		return slog.NewTextHandler(dst, opts)
	}
	return slog.NewJSONHandler(dst, opts)
}

// prepareLogFile 预先检查文件路径和写权限，避免服务启动后才发现日志路径不可写。
// 日志必须位于专用目录中；新目录使用 0700，已有目录若对 group/other 开放则拒绝启动。
func prepareLogFile(path string) error {
	dir := filepath.Dir(path)
	if dir == "." || dir == string(filepath.Separator) {
		return fmt.Errorf("日志文件必须放在专用目录中，例如 %q", defaultFilePath)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建日志目录 %q: %w", dir, err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("检查日志目录 %q: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("日志路径的父级 %q 不是目录", dir)
	}
	if permissions := info.Mode().Perm(); permissions&0o077 != 0 {
		return fmt.Errorf(
			"日志目录 %q 权限为 %04o，可能暴露日志内容；请将目录权限设置为 0700",
			dir, permissions,
		)
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("日志文件 %q 不允许是符号链接", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("检查日志文件 %q: %w", path, err)
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("打开日志文件 %q: %w", path, err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("设置日志文件权限 %q: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("关闭日志文件预检句柄 %q: %w", path, err)
	}
	return nil
}

type handlerEntry struct {
	name    string
	handler slog.Handler
}

// multiHandler 将同一条记录分别交给每个 Handler。
// 单个输出端失败不会阻止其他输出端写入。
type multiHandler struct {
	entries []handlerEntry
}

func newMultiHandler(entries ...handlerEntry) *multiHandler {
	copied := append([]handlerEntry(nil), entries...)
	return &multiHandler{entries: copied}
}

func (h *multiHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, entry := range h.entries {
		if entry.handler.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (h *multiHandler) Handle(ctx context.Context, record slog.Record) error {
	var errs []error
	for _, entry := range h.entries {
		if !entry.handler.Enabled(ctx, record.Level) {
			continue
		}
		if err := entry.handler.Handle(ctx, record.Clone()); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", entry.name, err))
		}
	}
	return errors.Join(errs...)
}

func (h *multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	entries := make([]handlerEntry, len(h.entries))
	for i, entry := range h.entries {
		entries[i] = handlerEntry{name: entry.name, handler: entry.handler.WithAttrs(attrs)}
	}
	return &multiHandler{entries: entries}
}

func (h *multiHandler) WithGroup(name string) slog.Handler {
	entries := make([]handlerEntry, len(h.entries))
	for i, entry := range h.entries {
		entries[i] = handlerEntry{name: entry.name, handler: entry.handler.WithGroup(name)}
	}
	return &multiHandler{entries: entries}
}
