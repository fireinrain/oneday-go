// Package cache 提供 Redis 缓存：TTL、按前缀失效、熔断降级与 single-flight。
//
// 与原 Python 实现（app/cache.py）保持一致的行为：
//   - Redis 不可用时直接执行回源函数，不阻塞业务；
//   - 失败后进入冷却期，期间不再探测，避免每个请求都赔上连接超时；
//   - 同一 key 并发未命中时只允许一个调用者回源，其余等待并复用结果。
//
// 不同点（有意修复）：key 由完整参数对象生成，不再只哈希 kwargs，
// 因此位置参数/不同调用方式不会撞进同一个 key。跨语言缓存命中是
// 尽力而为，但前缀失效（如 api:review）对两侧写入的 key 都有效。
package cache

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

// Config 是缓存配置。
type Config struct {
	Enabled       bool
	Addr          string
	DB            int
	Password      string
	DialTimeout   time.Duration
	ReadTimeout   time.Duration
	ProbeCooldown time.Duration
	// LoaderTimeout 是 single-flight 共享回源的上限，独立于调用者 Context。
	LoaderTimeout time.Duration
}

// DefaultConfig 返回默认配置：本地 Redis，2s 超时，30s 冷却。
func DefaultConfig() Config {
	return Config{
		Enabled:       true,
		Addr:          "127.0.0.1:6379",
		DB:            0,
		DialTimeout:   2 * time.Second,
		ReadTimeout:   2 * time.Second,
		ProbeCooldown: 30 * time.Second,
		LoaderTimeout: 2 * time.Minute,
	}
}

// Cache 是带熔断与 single-flight 的 Redis 缓存。
// 零值不可用；请用 New 创建。
type Cache struct {
	cfg    Config
	client *redis.Client
	log    *slog.Logger
	sf     singleflight.Group

	mu        sync.Mutex
	nextProbe time.Time
	closed    bool

	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc
	closeOnce       sync.Once
	closeErr        error
}

// ErrClosed 表示缓存已关闭，不再接收新的共享回源。
var ErrClosed = errors.New("cache: 已关闭")

// New 创建缓存。Enabled=false 时所有操作直接回源。
func New(cfg Config, log *slog.Logger) *Cache {
	lifecycleCtx, lifecycleCancel := context.WithCancel(context.Background())
	c := &Cache{cfg: cfg, log: log, lifecycleCtx: lifecycleCtx, lifecycleCancel: lifecycleCancel}
	if !cfg.Enabled {
		return c
	}
	if cfg.Addr == "" {
		cfg.Addr = "127.0.0.1:6379"
		c.cfg.Addr = cfg.Addr
	}
	if cfg.DialTimeout <= 0 {
		c.cfg.DialTimeout = 2 * time.Second
	}
	if cfg.ReadTimeout <= 0 {
		c.cfg.ReadTimeout = 2 * time.Second
	}
	if cfg.ProbeCooldown <= 0 {
		c.cfg.ProbeCooldown = 30 * time.Second
	}
	if cfg.LoaderTimeout <= 0 {
		c.cfg.LoaderTimeout = 2 * time.Minute
	}
	c.client = redis.NewClient(&redis.Options{
		Addr:         c.cfg.Addr,
		DB:           c.cfg.DB,
		Password:     c.cfg.Password,
		DialTimeout:  c.cfg.DialTimeout,
		ReadTimeout:  c.cfg.ReadTimeout,
		WriteTimeout: c.cfg.ReadTimeout,
		MaxRetries:   0, // 失败交给熔断，不在这里重试
	})
	return c
}

// Enabled 表示是否配置了缓存客户端（不代表当前可用）。
func (c *Cache) Enabled() bool { return c != nil && c.client != nil }

// Available 表示当前是否应尝试访问 Redis（冷却期内返回 false）。
func (c *Cache) Available() bool {
	if !c.Enabled() {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed && time.Now().After(c.nextProbe)
}

func (c *Cache) isClosed() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// Ping 探测 Redis；成功会清除冷却。
func (c *Cache) Ping(ctx context.Context) error {
	if !c.Enabled() {
		return errors.New("cache: 未启用")
	}
	if err := c.client.Ping(ctx).Err(); err != nil {
		c.trip(err)
		return err
	}
	c.mu.Lock()
	c.nextProbe = time.Time{}
	c.mu.Unlock()
	return nil
}

// Close 取消在途共享回源、禁止新的共享回源并释放连接，可重复调用。
func (c *Cache) Close() error {
	if !c.Enabled() {
		return nil
	}
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		c.lifecycleCancel()
		c.closeErr = c.client.Close()
	})
	return c.closeErr
}

// loaderContext 派生共享回源的 Context：来自缓存生命周期（不随首个调用者取消），
// 并带 LoaderTimeout 上限；Close 会取消它。
func (c *Cache) loaderContext() (context.Context, context.CancelFunc) {
	c.mu.Lock()
	parent := c.lifecycleCtx
	c.mu.Unlock()
	if parent == nil {
		parent = context.Background()
	}
	if c.cfg.LoaderTimeout > 0 {
		return context.WithTimeout(parent, c.cfg.LoaderTimeout)
	}
	return context.WithCancel(parent)
}

// Key 生成缓存 key：{prefix}:{scope}:{params 的 md5 前 12 位}。
//
// scope 形如 "review/overview"（模块/函数），位于前缀段，
// 使 InvalidatePrefix("api:review") 能按模块失效。
// params 为完整参数对象（结构体或 map），map 的 key 会被稳定排序。
func Key(prefix, scope string, params any) string {
	if prefix == "" {
		prefix = "api"
	}
	raw, err := json.Marshal(params)
	if err != nil {
		raw = []byte(fmt.Sprintf("%v", params))
	}
	sum := md5.Sum(raw)
	return fmt.Sprintf("%s:%s:%s", prefix, scope, hex.EncodeToString(sum[:])[:12])
}

// GetOrSet 先读缓存，未命中则执行 fn 并写入（ttl <= 0 表示不缓存）。
//
// Redis 故障时降级为直接调用 fn，不返回缓存错误。
// 共享回源的生命周期：回源 Context 由缓存生命周期派生并带 LoaderTimeout 上限，
// 不随首个调用者（leader）或任意 waiter 的取消而取消。所有 waiter 都可以各自取消等待；
// 即使全部 waiter 都已取消，已启动的回源仍会在上限内跑完并写入缓存（供后续请求复用）。
// Cache.Close 会取消在途回源，并让之后的新请求返回 ErrClosed。
func (c *Cache) GetOrSet(ctx context.Context, key string, ttl time.Duration, fn func(context.Context) (any, error)) (any, error) {
	if !c.Enabled() || ttl <= 0 {
		return fn(ctx)
	}
	if c.isClosed() {
		return nil, ErrClosed
	}
	if !c.Available() {
		// Redis 熔断/不可用：直接回源（契约不变）。
		return fn(ctx)
	}
	if v, ok := c.get(ctx, key); ok {
		return v, nil
	}

	ch := c.sf.DoChan(key, func() (any, error) {
		loaderCtx, cancel := c.loaderContext()
		defer cancel()
		// 等锁期间可能已被其他调用者填好。
		if v, ok := c.get(loaderCtx, key); ok {
			return v, nil
		}
		v, err := fn(loaderCtx)
		if err != nil {
			return nil, err
		}
		c.set(loaderCtx, key, v, ttl)
		return v, nil
	})

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		return res.Val, res.Err
	}
}

// GetOrSetJSON 与 GetOrSet 语义相同，但缓存的是原始 JSON 字节：
// 回源结果只编码一次；命中时直接返回 json.RawMessage 交给响应层写出，
// 不再解码为嵌套 map 后再重新编码（大响应体的主要开销）。
//
// 缓存里存的就是响应数据的 JSON 文本，与旧版本 SetJSON 写入的格式兼容。
func (c *Cache) GetOrSetJSON(ctx context.Context, key string, ttl time.Duration,
	fn func(context.Context) (any, error)) (json.RawMessage, error) {
	if !c.Enabled() || ttl <= 0 {
		return marshalRaw(fn, ctx)
	}
	if c.isClosed() {
		return nil, ErrClosed
	}
	if !c.Available() {
		return marshalRaw(fn, ctx)
	}
	if raw, ok := c.getRaw(ctx, key); ok {
		return raw, nil
	}

	ch := c.sf.DoChan(key, func() (any, error) {
		loaderCtx, cancel := c.loaderContext()
		defer cancel()
		if raw, ok := c.getRaw(loaderCtx, key); ok {
			return raw, nil
		}
		v, err := fn(loaderCtx)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		c.setRaw(loaderCtx, key, raw, ttl)
		return json.RawMessage(raw), nil
	})

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		switch x := res.Val.(type) {
		case json.RawMessage:
			return x, nil
		case []byte:
			return json.RawMessage(x), nil
		default:
			raw, err := json.Marshal(x)
			if err != nil {
				return nil, err
			}
			return raw, nil
		}
	}
}

func marshalRaw(fn func(context.Context) (any, error), ctx context.Context) (json.RawMessage, error) {
	v, err := fn(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// getRaw 直接读取并校验缓存中的原始 JSON 字节。
func (c *Cache) getRaw(ctx context.Context, key string) (json.RawMessage, bool) {
	raw, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			c.trip(err)
		}
		return nil, false
	}
	if !json.Valid(raw) {
		return nil, false
	}
	return json.RawMessage(raw), true
}

// setRaw 把已编码好的 JSON 字节直接写入 Redis。
func (c *Cache) setRaw(ctx context.Context, key string, raw []byte, ttl time.Duration) {
	if err := c.client.Set(ctx, key, raw, ttl).Err(); err != nil {
		c.trip(err)
	}
}

// InvalidatePrefix 删除匹配前缀的 key，返回删除数量。
//
// 边界过滤与原实现一致：api:review 不会误删 api:reviewx。
func (c *Cache) InvalidatePrefix(ctx context.Context, prefix string) (int, error) {
	if !c.Available() {
		return 0, nil
	}
	var (
		n     int
		batch []string
	)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		deleted, err := c.client.Del(ctx, batch...).Result()
		if err != nil {
			return err
		}
		n += int(deleted)
		batch = batch[:0]
		return nil
	}

	iter := c.client.Scan(ctx, 0, prefix+"*", 500).Iterator()
	head := len(prefix)
	for iter.Next(ctx) {
		k := iter.Val()
		if len(k) > head && k[head] != '/' && k[head] != ':' {
			continue
		}
		batch = append(batch, k)
		if len(batch) >= 500 {
			if err := flush(); err != nil {
				c.trip(err)
				return n, err
			}
		}
	}
	if err := iter.Err(); err != nil {
		c.trip(err)
		return n, err
	}
	if err := flush(); err != nil {
		c.trip(err)
		return n, err
	}
	if n > 0 && c.log != nil {
		c.log.Info("缓存已失效", "prefix", prefix, "keys", n)
	}
	return n, nil
}

// GetJSON 读取并反序列化缓存值；未命中/不可用/脏值返回 false。
func (c *Cache) GetJSON(ctx context.Context, key string, dst any) bool {
	if !c.Available() {
		return false
	}
	raw, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			c.trip(err)
		}
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

// SetJSON 以 JSON 写入缓存；ttl <= 0 或缓存不可用时不写。
func (c *Cache) SetJSON(ctx context.Context, key string, v any, ttl time.Duration) {
	if !c.Available() || ttl <= 0 {
		return
	}
	c.set(ctx, key, v, ttl)
}

func (c *Cache) get(ctx context.Context, key string) (any, bool) {
	raw, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			c.trip(err)
		}
		return nil, false
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		// 脏值按未命中处理。
		return nil, false
	}
	return v, true
}

func (c *Cache) set(ctx context.Context, key string, v any, ttl time.Duration) {
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	if err := c.client.Set(ctx, key, raw, ttl).Err(); err != nil {
		c.trip(err)
	}
}

// trip 打开冷却期：之后的请求直接回源，不再探测 Redis。
func (c *Cache) trip(err error) {
	c.mu.Lock()
	alreadyOpen := time.Now().Before(c.nextProbe)
	c.nextProbe = time.Now().Add(c.cfg.ProbeCooldown)
	c.mu.Unlock()
	if !alreadyOpen && c.log != nil {
		c.log.Warn("Redis 熔断，暂时直接回源", "err", err, "cooldown", c.cfg.ProbeCooldown)
	}
}
