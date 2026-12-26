// Package logger 构造项目统一的结构化日志器（log/slog）。
//
// 输出策略：stdout 与文件并存（stdout 交给容器采集，文件由程序自行轮转留存）。
// 文件按大小轮转，默认单文件 2MB、保留 2 个归档，即「1 个活跃 + 2 个归档 = 3 个文件」。
package logger

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	lumberjack "github.com/themulle/lumberjack/v2"
)

// Config 是日志器的构造参数。
// 由调用方（bootstrap）从全局配置映射而来，本包不依赖 config。
type Config struct {
	// Level：debug / info / warn / error，其它值按 info 处理。
	Level string
	// Format：text / json，其它值按 json 处理。
	Format string
	// FileEnabled 为 false 时只写 Stdout。
	FileEnabled bool
	// Dir 是日志目录；为空时由调用方给出默认值。
	Dir string
	// Filename 是当前写入的日志文件名（归档文件在此基础上加时间戳）。
	Filename string
	// MaxSizeMB 是单个日志文件的大小上限（MB）。
	MaxSizeMB int
	// MaxBackups 是保留的归档文件数（不含当前活跃文件）。
	// MaxBackups=2 表示总文件数最多 3 个。
	MaxBackups int
	// Stdout 是控制台输出目标；为空时使用 os.Stdout。
	Stdout io.Writer
}

// New 按配置创建日志器，并返回需要随应用关闭的 Closer。
//
// 文件不可用（目录不可创建、不可写）时自动降级为仅 stdout，
// 返回的 Closer 为 nil，绝不因为日志文件问题阻断启动。
func New(cfg Config) (*slog.Logger, io.Closer) {
	stdout := cfg.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}

	file := openFile(cfg)

	var w io.Writer = stdout
	if file != nil {
		// stdout 放在前面：文件写入失败时控制台输出已完成，不会连带丢失。
		w = io.MultiWriter(stdout, file)
	}

	opts := &slog.HandlerOptions{Level: parseLevel(cfg.Level)}
	var h slog.Handler
	if strings.EqualFold(strings.TrimSpace(cfg.Format), "text") {
		h = slog.NewTextHandler(w, opts)
	} else {
		h = slog.NewJSONHandler(w, opts)
	}

	if file != nil {
		return slog.New(h), file
	}
	return slog.New(h), nil
}

// openFile 打开（惰性创建的）轮转日志文件；不可用时返回 nil。
func openFile(cfg Config) io.WriteCloser {
	if !cfg.FileEnabled {
		return nil
	}
	dir := cfg.Dir
	if dir == "" {
		return nil
	}
	filename := cfg.Filename
	if filename == "" {
		filename = "oneday.log"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}
	path := filepath.Join(dir, filename)

	// 预检可写性：lumberjack 惰性打开文件，若不预检，
	// 目录只读等问题会拖到第一条日志才暴露。
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return nil
	}
	_ = f.Close()

	maxSize := cfg.MaxSizeMB
	if maxSize <= 0 {
		maxSize = 2
	}
	maxBackups := cfg.MaxBackups
	if maxBackups <= 0 {
		maxBackups = 2
	}

	return &lumberjack.Logger{
		Filename:   path,
		MaxSize:    maxSize,
		MaxBackups: maxBackups,
		LocalTime:  true,
	}
}

// parseLevel 把配置文本转换为 slog 级别。
func parseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
