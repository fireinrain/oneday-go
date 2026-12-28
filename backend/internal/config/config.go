// Package config 负责加载与校验后端运行配置。
//
// 配置来源优先级（与迁移前的 Python 项目保持一致）：
//  1. 环境变量
//  2. TOML 配置文件（默认 configs/config.toml，可用 FFS_CONFIG 指定）
//  3. 代码内默认值
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config 是后端的完整运行配置。
type Config struct {
	Server    ServerConfig    `toml:"server"`
	Data      DataConfig      `toml:"data"`
	Database  DatabaseConfig  `toml:"database"`
	Admin     AdminConfig     `toml:"admin"`
	Network   NetworkConfig   `toml:"network"`
	CORS      CORSConfig      `toml:"cors"`
	Cache     CacheConfig     `toml:"cache"`
	Reports   ReportsConfig   `toml:"reports"`
	Scheduler SchedulerConfig `toml:"scheduler"`
	Hithink   HithinkConfig   `toml:"hithink"`
	Wencai    WencaiConfig    `toml:"wencai"`
	Tasks     TasksConfig     `toml:"tasks"`
	Auth      AuthConfig      `toml:"auth"`
	Log       LogConfig       `toml:"log"`
}

// LogConfig 是结构化日志的输出配置。
// stdout 与文件并存：stdout 交给容器采集，文件由程序自行轮转留存。
type LogConfig struct {
	// Level：debug / info / warn / error（默认 info）。
	Level string `toml:"level"`
	// Format：text / json（默认 text；容器部署建议 json）。
	Format string `toml:"format"`
	// FileEnabled 是否同时写日志文件（默认 true）。
	FileEnabled bool `toml:"file_enabled"`
	// Dir 是日志目录；为空时跟随数据目录（<data.dir>/logs）。
	Dir string `toml:"dir"`
	// Filename 是当前日志文件名（默认 oneday.log）。
	Filename string `toml:"filename"`
	// MaxSizeMB 是单文件大小上限（MB，默认 2）。
	MaxSizeMB int `toml:"max_size_mb"`
	// MaxBackups 是保留的归档文件数（不含活跃文件，默认 2 → 总文件数 3）。
	MaxBackups int `toml:"max_backups"`
}

// ServerConfig 控制 HTTP 服务的监听与生命周期。
type ServerConfig struct {
	Addr            string `toml:"addr"`
	ReadTimeoutSec  int    `toml:"read_timeout_sec"`
	WriteTimeoutSec int    `toml:"write_timeout_sec"`
	IdleTimeoutSec  int    `toml:"idle_timeout_sec"`
	ShutdownSec     int    `toml:"shutdown_sec"`
	MaxHeaderBytes  int    `toml:"max_header_bytes"`
	BodyLimitBytes  int64  `toml:"body_limit_bytes"`
}

// DataConfig 指定数据目录（SQLite 库、缓存、报告等）。
type DataConfig struct {
	Dir string `toml:"dir"`
}

// DatabaseConfig 指定数据库连接串，语义与 Python 项目的 STOCK_DATABASE_URL 一致。
type DatabaseConfig struct {
	URL string `toml:"url"`
}

// AdminConfig 是内置超级管理员的初始账号。
type AdminConfig struct {
	Email    string `toml:"email"`
	Password string `toml:"password"`
}

// NetworkConfig 控制上游行情抓取的超时与重试。
type NetworkConfig struct {
	FetchRetry   int `toml:"fetch_retry"`
	FetchTimeout int `toml:"fetch_timeout"`
}

// CORSConfig 控制跨域来源；生产环境应显式配置，而不是使用 "*"。
type CORSConfig struct {
	AllowOrigins []string `toml:"allow_origins"`
}

// CacheConfig 是 Redis 缓存配置。
type CacheConfig struct {
	Enabled          bool   `toml:"enabled"`
	Addr             string `toml:"addr"`
	DB               int    `toml:"db"`
	Password         string `toml:"password"`
	DialTimeoutSec   int    `toml:"dial_timeout_sec"`
	ProbeCooldownSec int    `toml:"probe_cooldown_sec"`
	LoaderTimeoutSec int    `toml:"loader_timeout_sec"`
}

// HithinkConfig 是同花顺官方金融数据服务配置。
type HithinkConfig struct {
	APIKey string `toml:"api_key"`
}

// WencaiConfig 是同花顺问财网页查询（wencai-go）的客户端配置。
// Cookie 属于敏感凭证，只能通过配置文件或 WENCAI_COOKIE 提供，不得提交到仓库，
// 也不得写入日志。
type WencaiConfig struct {
	Cookie        string `toml:"cookie"`
	ProxyURL      string `toml:"proxy_url"`
	TimeoutSec    int    `toml:"timeout_sec"`
	MinIntervalMS int    `toml:"min_interval_ms"`
	MaxRetries    int    `toml:"max_retries"`
}

// SchedulerConfig 控制后台调度。
type SchedulerConfig struct {
	Enabled       bool `toml:"enabled"`
	JobTimeoutSec int  `toml:"job_timeout_sec"`
}

// AuthConfig 是登录安全相关配置。
type AuthConfig struct {
	// AllowLegacyToken 是否接受旧版派生稳定令牌（默认 false）。
	AllowLegacyToken bool `toml:"allow_legacy_token"`
	// LoginMaxFails：同一 (IP, 账号) 在窗口内的最大失败次数（默认 5）。
	LoginMaxFails int `toml:"login_max_fails"`
	// LoginIPMaxFails：同一 IP 在窗口内的最大失败次数（默认 20）。
	LoginIPMaxFails int `toml:"login_ip_max_fails"`
	// LoginWindowSec：限流窗口秒数（默认 900）。
	LoginWindowSec int `toml:"login_window_sec"`
	// CookieSecure 强制会话 Cookie 带 Secure（HTTPS 代理未传 X-Forwarded-Proto 时使用）。
	// 请求本身为 TLS 或反向代理传入 X-Forwarded-Proto: https 时会自动启用。
	CookieSecure bool `toml:"cookie_secure"`
}

// TasksConfig 是后台任务池（模块内固定 Worker + 有界队列）的配置。
type TasksConfig struct {
	Workers          int `toml:"workers"`
	QueueSize        int `toml:"queue_size"`
	TaskTimeoutSec   int `toml:"task_timeout_sec"`
	ShutdownGraceSec int `toml:"shutdown_grace_sec"`
	ResultTTLSec     int `toml:"result_ttl_sec"`
	MaxRetainedTasks int `toml:"max_retained_tasks"`
}

// ReportsConfig 是每日报告归档配置。
// Dir 为空时由服务自动探测（../stock-report、/app/stock-report）。
type ReportsConfig struct {
	Dir          string `toml:"dir"`
	GitHubRepo   string `toml:"github_repo"`
	GitHubBranch string `toml:"github_branch"`
	GitHubToken  string `toml:"github_token"`
}

// Default 返回内置默认配置。
func Default() Config {
	return Config{
		Server: ServerConfig{
			Addr:            ":8080",
			ReadTimeoutSec:  15,
			WriteTimeoutSec: 60,
			IdleTimeoutSec:  60,
			ShutdownSec:     10,
			MaxHeaderBytes:  1 << 20, // 1 MiB
			BodyLimitBytes:  4 << 20, // 4 MiB
		},
		Data: DataConfig{Dir: "data"},
		Database: DatabaseConfig{
			URL: "",
		},
		Admin: AdminConfig{
			Email:    "admin@admin.com",
			Password: "admin123",
		},
		Network: NetworkConfig{
			FetchRetry:   2,
			FetchTimeout: 20,
		},
		// 默认不放开跨域：生产前端与后端同源；只有显式配置才启用 CORS。
		CORS: CORSConfig{AllowOrigins: nil},
		Cache: CacheConfig{
			Enabled:          true,
			Addr:             "127.0.0.1:6379",
			DB:               0,
			DialTimeoutSec:   2,
			ProbeCooldownSec: 30,
			LoaderTimeoutSec: 120,
		},
		Reports: ReportsConfig{
			GitHubRepo:   "fireinrain/oneday-go",
			GitHubBranch: "main",
		},
		Wencai: WencaiConfig{
			TimeoutSec:    25,
			MinIntervalMS: 500,
			MaxRetries:    1,
		},
		Scheduler: SchedulerConfig{Enabled: true, JobTimeoutSec: 3600},
		Tasks: TasksConfig{
			Workers:          4,
			QueueSize:        64,
			TaskTimeoutSec:   7200,
			ShutdownGraceSec: 5,
			ResultTTLSec:     7200,
			MaxRetainedTasks: 1000,
		},
		Auth: AuthConfig{
			AllowLegacyToken: false,
			LoginMaxFails:    5,
			LoginIPMaxFails:  20,
			LoginWindowSec:   900,
			CookieSecure:     false,
		},
		Log: LogConfig{
			Level:       "info",
			Format:      "json",
			FileEnabled: true,
			Filename:    "oneday.log",
			MaxSizeMB:   2,
			MaxBackups:  2,
		},
	}
}

// Load 使用默认路径加载配置：FFS_CONFIG 指定的文件，否则 configs/config.toml。
func Load() (*Config, error) {
	path := os.Getenv("FFS_CONFIG")
	if path == "" {
		path = filepath.Join("configs", "config.toml")
	}
	return LoadFile(path)
}

// LoadFile 读取指定 TOML 文件并叠加环境变量。文件不存在时只使用默认值与环境变量。
func LoadFile(path string) (*Config, error) {
	cfg := Default()

	if path != "" {
		if _, err := os.Stat(path); err == nil {
			md, err := toml.DecodeFile(path, &cfg)
			if err != nil {
				return nil, fmt.Errorf("解析配置文件 %s: %w", path, err)
			}
			// 相对数据目录以配置文件所在目录为基准，与 Python 项目一致。
			if cfg.Data.Dir != "" && !filepath.IsAbs(cfg.Data.Dir) {
				cfg.Data.Dir = filepath.Join(filepath.Dir(path), cfg.Data.Dir)
			}
			_ = md // 元数据当前未使用，保留以便未来做未知键校验
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("读取配置文件 %s: %w", path, err)
		}
	}

	applyEnv(&cfg)

	if cfg.Server.Addr == "" {
		cfg.Server.Addr = ":8080"
	}
	if cfg.Network.FetchRetry < 1 {
		cfg.Network.FetchRetry = 1
	}
	const fetchRetryMax = 3
	if cfg.Network.FetchRetry > fetchRetryMax {
		cfg.Network.FetchRetry = fetchRetryMax
	}

	// 日志：目录默认跟随数据目录；文件大小与归档数做下限兜底。
	// 问财客户端：超时与节流有下限兜底，避免对上游造成高频请求。
	if cfg.Wencai.TimeoutSec <= 0 {
		cfg.Wencai.TimeoutSec = 25
	}
	if cfg.Wencai.MinIntervalMS < 200 {
		cfg.Wencai.MinIntervalMS = 200
	}
	if cfg.Wencai.MaxRetries < 0 {
		cfg.Wencai.MaxRetries = 0
	}
	if cfg.Wencai.MaxRetries > 3 {
		cfg.Wencai.MaxRetries = 3
	}

	if cfg.Log.Dir == "" && cfg.Data.Dir != "" {
		cfg.Log.Dir = filepath.Join(cfg.Data.Dir, "logs")
	}
	if cfg.Log.Filename == "" {
		cfg.Log.Filename = "oneday.log"
	}
	if cfg.Log.MaxSizeMB <= 0 {
		cfg.Log.MaxSizeMB = 2
	}
	if cfg.Log.MaxBackups <= 0 {
		cfg.Log.MaxBackups = 2
	}
	if cfg.Log.Format == "" {
		cfg.Log.Format = "json"
	}
	if cfg.Log.Level == "" {
		cfg.Log.Level = "info"
	}
	return &cfg, nil
}

func applyEnv(cfg *Config) {
	if v := os.Getenv("SERVER_ADDR"); v != "" {
		cfg.Server.Addr = v
	}
	if v := os.Getenv("STOCK_DATA_DIR"); v != "" {
		cfg.Data.Dir = v
	}
	if v := os.Getenv("STOCK_DATABASE_URL"); v != "" {
		cfg.Database.URL = v
	}
	if v := os.Getenv("ADMIN_EMAIL"); v != "" {
		cfg.Admin.Email = v
	}
	if v := os.Getenv("ADMIN_PASSWORD"); v != "" {
		cfg.Admin.Password = v
	}
	if v := os.Getenv("CORS_ALLOW_ORIGINS"); v != "" {
		cfg.CORS.AllowOrigins = splitAndTrim(v)
	}
	if v := os.Getenv("STOCK_FETCH_RETRY"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Network.FetchRetry = n
		}
	}
	if v := os.Getenv("CACHE_ENABLED"); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "no", "off":
			cfg.Cache.Enabled = false
		default:
			cfg.Cache.Enabled = true
		}
	}
	if v := os.Getenv("REDIS_ADDR"); v != "" {
		cfg.Cache.Addr = v
	}
	if v := os.Getenv("REDIS_PASSWORD"); v != "" {
		cfg.Cache.Password = v
	}
	if v := os.Getenv("CACHE_LOADER_TIMEOUT_SEC"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Cache.LoaderTimeoutSec = n
		}
	}
	if v := os.Getenv("REDIS_DB"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Cache.DB = n
		}
	}
	if v := os.Getenv("HITHINK_API_KEY"); v != "" {
		cfg.Hithink.APIKey = v
	}
	if v := os.Getenv("WENCAI_COOKIE"); v != "" {
		cfg.Wencai.Cookie = v
	}
	if v := os.Getenv("WENCAI_PROXY_URL"); v != "" {
		cfg.Wencai.ProxyURL = v
	}
	if v := os.Getenv("WENCAI_TIMEOUT_SEC"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Wencai.TimeoutSec = n
		}
	}
	if v := os.Getenv("WENCAI_MIN_INTERVAL_MS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Wencai.MinIntervalMS = n
		}
	}
	if v := os.Getenv("WENCAI_MAX_RETRIES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Wencai.MaxRetries = n
		}
	}
	if v := os.Getenv("SCHEDULER_ENABLED"); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "no", "off":
			cfg.Scheduler.Enabled = false
		default:
			cfg.Scheduler.Enabled = true
		}
	}
	if v := os.Getenv("TASKS_WORKERS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Tasks.Workers = n
		}
	}
	if v := os.Getenv("TASKS_QUEUE_SIZE"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Tasks.QueueSize = n
		}
	}
	if v := os.Getenv("TASKS_TIMEOUT_SEC"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Tasks.TaskTimeoutSec = n
		}
	}
	if v := os.Getenv("TASKS_SHUTDOWN_GRACE_SEC"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Tasks.ShutdownGraceSec = n
		}
	}
	if v := os.Getenv("TASKS_RESULT_TTL_SEC"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Tasks.ResultTTLSec = n
		}
	}
	if v := os.Getenv("TASKS_MAX_RETAINED"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Tasks.MaxRetainedTasks = n
		}
	}
	if v := os.Getenv("AUTH_ALLOW_LEGACY_TOKEN"); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			cfg.Auth.AllowLegacyToken = true
		default:
			cfg.Auth.AllowLegacyToken = false
		}
	}
	if v := os.Getenv("LOGIN_MAX_FAILS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Auth.LoginMaxFails = n
		}
	}
	if v := os.Getenv("LOGIN_IP_MAX_FAILS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Auth.LoginIPMaxFails = n
		}
	}
	if v := os.Getenv("LOGIN_WINDOW_SEC"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Auth.LoginWindowSec = n
		}
	}
	if v := os.Getenv("AUTH_COOKIE_SECURE"); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			cfg.Auth.CookieSecure = true
		default:
			cfg.Auth.CookieSecure = false
		}
	}
	if v := os.Getenv("STOCK_REPORT_DIR"); v != "" {
		cfg.Reports.Dir = v
	}
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		cfg.Log.Level = v
	}
	if v := os.Getenv("LOG_FORMAT"); v != "" {
		cfg.Log.Format = v
	}
	if v := os.Getenv("LOG_FILE_ENABLED"); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "no", "off":
			cfg.Log.FileEnabled = false
		default:
			cfg.Log.FileEnabled = true
		}
	}
	if v := os.Getenv("LOG_DIR"); v != "" {
		cfg.Log.Dir = v
	}
	if v := os.Getenv("LOG_MAX_SIZE_MB"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Log.MaxSizeMB = n
		}
	}
	if v := os.Getenv("LOG_MAX_BACKUPS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Log.MaxBackups = n
		}
	}
	if v := os.Getenv("GITHUB_REPO"); v != "" {
		cfg.Reports.GitHubRepo = v
	}
	if v := os.Getenv("GITHUB_BRANCH"); v != "" {
		cfg.Reports.GitHubBranch = v
	}
	if v := os.Getenv("GITHUB_TOKEN"); v != "" {
		cfg.Reports.GitHubToken = v
	} else if v := os.Getenv("GH_TOKEN"); v != "" {
		cfg.Reports.GitHubToken = v
	}
}

func splitAndTrim(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// DataDir 返回数据目录的绝对路径（不存在时创建）。
func (c *Config) DataDir() (string, error) {
	dir := c.Data.Dir
	if dir == "" {
		dir = "data"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("解析数据目录 %s: %w", dir, err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", fmt.Errorf("创建数据目录 %s: %w", abs, err)
	}
	return abs, nil
}

// SQLitePath 解析数据库配置，返回 SQLite 文件路径。
//
// 支持与 Python 项目相同的写法：留空使用 <data>/stock.db；
// sqlite:///rel.db、sqlite:////abs/stock.db、sqlite:path 或直接路径。
// MySQL / PostgreSQL 由 bootstrap 的数据库方言层直接处理 mysql:// 与 postgres:// URL，
// 不会走本方法；本方法只解析 SQLite 路径，遇到其他 scheme 返回明确错误而不是静默降级。
func (c *Config) SQLitePath() (string, error) {
	raw := strings.TrimSpace(c.Database.URL)
	if raw == "" {
		dir, err := c.DataDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "stock.db"), nil
	}

	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "sqlite:///") {
		p := raw[len("sqlite:///"):]
		if p == ":memory:" {
			return p, nil
		}
		return filepath.Clean(p), nil
	}
	if strings.HasPrefix(lower, "sqlite:") {
		p := strings.TrimPrefix(raw, "sqlite:")
		p = strings.TrimPrefix(p, "//")
		if p == ":memory:" {
			return p, nil
		}
		return filepath.Clean(p), nil
	}
	if strings.Contains(raw, "://") {
		scheme := raw[:strings.Index(raw, "://")]
		return "", fmt.Errorf("SQLitePath 不解析数据库方言 %q：MySQL/PostgreSQL 请在 [database].url 使用 mysql:// 或 postgres://，SQLite 使用 sqlite:///...", scheme)
	}
	return filepath.Clean(raw), nil
}
