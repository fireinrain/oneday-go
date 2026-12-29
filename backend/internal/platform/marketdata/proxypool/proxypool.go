// Package proxypool 提供大盘实时资金流接口的 socks5 代理池（cn 节点）。
//
// 与 Python app/proxy_pool.py 行为一致：
//   - 数据源：可通过 SourceURL 配置自定义 SOCKS5 列表（每行形如
//     `socks5://ip:port #cn`，只保留 `#cn` 节点）。原 GitHub ProxyClean 源已 404，
//     默认不配置（SourceURL 为空）即禁用自动拉取，仅复用 Redis/内存中的已有节点；
//   - 节点列表持久化到 Redis（key `proxy_pool:socks5_cn`，TTL 24h）；
//   - 请求策略：直连优先（东财放行时自动回归直连，零额外开销）；直连失败后
//     先试上次成功的 sticky 节点（1 小时内有效），再按列表顺序轮转；
//     失败节点冷却 120s，避免反复打挂；
//   - 只有请求「特定数据」（当前为 fundflow.RealtimeCapitalFlow 的大盘实时资金
//     流分时）直连失败时才走代理，不会影响其它行情源。
//
// 出网使用 golang.org/x/net/proxy 的 SOCKS5 拨号器（域名由代理解析，等同
// Python 的 socks5h://，避免本地 DNS 污染）。
package proxypool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"
)

// 默认常量与 Python 一致。
const (
	// DefaultSourceURL 默认为空：原 ProxyClean 源已失效，避免每 30 分钟无效请求和告警。
	// 需要时通过 Options.SourceURL 配置可用的 socks5 列表源。
	DefaultSourceURL       = ""
	DefaultRedisKey        = "proxy_pool:socks5_cn"
	DefaultMaxAttempts     = 6
	DefaultDirectTimeout   = 4 * time.Second
	DefaultProxyTimeout    = 5 * time.Second
	DefaultCooldown        = 120 * time.Second
	DefaultStickyTTL       = time.Hour
	DefaultRefreshInterval = 6 * time.Hour
	DefaultSourceTimeout   = 8 * time.Second
)

// Cache 是节点列表持久化所需的最小缓存能力（*platform/cache.Cache 满足）。
type Cache interface {
	GetJSON(ctx context.Context, key string, dst any) bool
	SetJSON(ctx context.Context, key string, v any, ttl time.Duration)
}

// Options 是代理池配置；零值使用与 Python 一致的默认值。
type Options struct {
	SourceURL          string
	RedisKey           string
	MaxAttempts        int
	DirectTimeout      time.Duration
	ProxyTimeout       time.Duration
	Cooldown           time.Duration
	StickyTTL          time.Duration
	RefreshInterval    time.Duration
	SourceTimeout      time.Duration
	Log                *slog.Logger
	Cache              Cache
	Now                func() time.Time
	SourceClient       *http.Client
	DirectClient       *http.Client
	ProxyClientFactory func(node string) (*http.Client, error)
}

func (o Options) withDefaults() Options {
	if o.RedisKey == "" {
		o.RedisKey = DefaultRedisKey
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = DefaultMaxAttempts
	}
	if o.DirectTimeout <= 0 {
		o.DirectTimeout = DefaultDirectTimeout
	}
	if o.ProxyTimeout <= 0 {
		o.ProxyTimeout = DefaultProxyTimeout
	}
	if o.Cooldown <= 0 {
		o.Cooldown = DefaultCooldown
	}
	if o.StickyTTL <= 0 {
		o.StickyTTL = DefaultStickyTTL
	}
	if o.RefreshInterval <= 0 {
		o.RefreshInterval = DefaultRefreshInterval
	}
	if o.SourceTimeout <= 0 {
		o.SourceTimeout = DefaultSourceTimeout
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return o
}

// Pool 是 socks5 代理池（并发安全）。
type Pool struct {
	opts Options

	mu             sync.Mutex
	proxies        []string
	sticky         string
	stickyAt       time.Time
	cooldown       map[string]time.Time
	lastRefresh    time.Time
	proxyClients   map[string]*http.Client
	disabledLogged bool
}

// New 创建代理池。
func New(opts Options) *Pool {
	p := &Pool{
		opts:         opts.withDefaults(),
		cooldown:     make(map[string]time.Time),
		proxyClients: make(map[string]*http.Client),
	}
	if p.opts.SourceClient == nil {
		p.opts.SourceClient = &http.Client{Timeout: p.opts.SourceTimeout}
	}
	if p.opts.DirectClient == nil {
		p.opts.DirectClient = &http.Client{}
	}
	if p.opts.ProxyClientFactory == nil {
		p.opts.ProxyClientFactory = newSOCKS5Client
	}
	return p
}

var proxyLineRe = regexp.MustCompile(`socks5://([0-9.]+:\d+)\s*#?\s*(cn|CN)?`)

// ParseProxies 从 SOCKS5.txt 文本中提取 `#cn` 节点（去重、保持顺序）。
func ParseProxies(text string) []string {
	nodes := make([]string, 0)
	seen := make(map[string]bool)
	for _, line := range strings.Split(text, "\n") {
		m := proxyLineRe.FindStringSubmatch(line)
		if m == nil || !strings.EqualFold(m[2], "cn") {
			continue
		}
		addr := m[1]
		if !seen[addr] {
			seen[addr] = true
			nodes = append(nodes, addr)
		}
	}
	return nodes
}

// ListCNProxies 返回当前节点列表副本。
func (p *Pool) ListCNProxies() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, len(p.proxies))
	copy(out, p.proxies)
	return out
}

// LastRefreshTS 返回上次刷新时间（零值表示未刷新）。
func (p *Pool) LastRefreshTS() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastRefresh
}

// RefreshProxies 拉取并更新 cn 节点清单；未配置源时跳过拉取，网络不可用时回退 Redis/旧内存。
// 返回当前可用的节点数。
func (p *Pool) RefreshProxies(ctx context.Context) int {
	if p.opts.SourceURL == "" {
		if cached := p.loadRedis(ctx); len(cached) > 0 {
			p.replaceProxies(cached, true)
			p.mu.Lock()
			p.lastRefresh = p.opts.Now()
			p.mu.Unlock()
			p.opts.Log.Info("proxy_pool: 未配置代理源，复用 redis 节点", "count", len(cached))
			return len(cached)
		}
		p.mu.Lock()
		p.lastRefresh = p.opts.Now()
		n := len(p.proxies)
		first := !p.disabledLogged
		p.disabledLogged = true
		p.mu.Unlock()
		if first {
			p.opts.Log.Info("proxy_pool: 未配置可用代理源，已禁用自动拉取，仅使用直连/已有节点")
		}
		return n
	}
	nodes, err := p.fetchList(ctx)
	if err != nil {
		p.opts.Log.Warn("proxy_pool: 拉取失败", "error", truncate(err.Error(), 120))
		cached := p.loadRedis(ctx)
		if len(cached) > 0 {
			p.replaceProxies(cached, true)
			p.opts.Log.Info("proxy_pool: 已从 redis 复用节点", "count", len(cached))
			return len(cached)
		}
		return len(p.ListCNProxies())
	}

	p.replaceProxies(nodes, true)
	p.mu.Lock()
	p.lastRefresh = p.opts.Now()
	p.mu.Unlock()
	p.saveRedis(ctx, nodes)
	p.opts.Log.Info("proxy_pool: cn 节点", "count", len(nodes), "nodes", strings.Join(nodes, ", "))
	return len(nodes)
}

// replaceProxies 原子替换节点列表，并关闭已不在列表中的代理客户端空闲连接，
// 避免列表反复刷新后 proxyClients 只增不减、遗留大量 Transport/连接。
func (p *Pool) replaceProxies(nodes []string, resetCooldown bool) {
	keep := make(map[string]struct{}, len(nodes))
	for _, n := range nodes {
		keep[n] = struct{}{}
	}
	var stale []*http.Client
	p.mu.Lock()
	p.proxies = nodes
	if resetCooldown {
		p.cooldown = make(map[string]time.Time)
	}
	for node, c := range p.proxyClients {
		if _, ok := keep[node]; !ok {
			stale = append(stale, c)
			delete(p.proxyClients, node)
		}
	}
	p.mu.Unlock()
	for _, c := range stale {
		c.CloseIdleConnections()
	}
}

// TryLoad 进程/定时触发：Redis 有数据直接用，否则在线刷新。
func (p *Pool) TryLoad(ctx context.Context) int {
	p.mu.Lock()
	if !p.lastRefresh.IsZero() && p.opts.Now().Sub(p.lastRefresh) < p.opts.RefreshInterval {
		n := len(p.proxies)
		p.mu.Unlock()
		return n
	}
	p.mu.Unlock()

	if cached := p.loadRedis(ctx); len(cached) > 0 {
		p.replaceProxies(cached, true)
		p.mu.Lock()
		p.lastRefresh = p.opts.Now()
		p.mu.Unlock()
		p.opts.Log.Info("proxy_pool: 复用 Redis 节点", "count", len(cached))
		return len(cached)
	}
	return p.RefreshProxies(ctx)
}

// Stale 表示距上次刷新是否已超过 RefreshInterval（从未刷新视为 stale）。
func (p *Pool) Stale() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastRefresh.IsZero() || p.opts.Now().Sub(p.lastRefresh) > p.opts.RefreshInterval
}

func (p *Pool) fetchList(ctx context.Context) ([]string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, p.opts.SourceTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, p.opts.SourceURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.opts.SourceClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	nodes := ParseProxies(string(body))
	if len(nodes) == 0 {
		return nil, errors.New("源返回空列表")
	}
	return nodes, nil
}

func (p *Pool) saveRedis(ctx context.Context, nodes []string) {
	if p.opts.Cache == nil {
		return
	}
	p.opts.Cache.SetJSON(ctx, p.opts.RedisKey, nodes, p.opts.RefreshInterval*4)
}

func (p *Pool) loadRedis(ctx context.Context) []string {
	if p.opts.Cache == nil {
		return nil
	}
	var nodes []string
	if !p.opts.Cache.GetJSON(ctx, p.opts.RedisKey, &nodes) {
		return nil
	}
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if n != "" {
			out = append(out, n)
		}
	}
	return out
}

// candidates 返回候选序列："" 表示直连；其后是 sticky 与列表节点（跳过冷却），
// 最多 MaxAttempts 个。全部节点冷却中时重置一次冷却。
func (p *Pool) candidates() []string {
	p.mu.Lock()
	ps := append([]string(nil), p.proxies...)
	sticky := p.sticky
	stickyAt := p.stickyAt
	cooldown := make(map[string]time.Time, len(p.cooldown))
	for k, v := range p.cooldown {
		cooldown[k] = v
	}
	p.mu.Unlock()

	order := []string{""}
	now := p.opts.Now()
	if sticky != "" && now.Sub(stickyAt) < p.opts.StickyTTL {
		order = append(order, sticky)
	}
	for _, node := range ps {
		if node == sticky {
			continue
		}
		if until, ok := cooldown[node]; ok && until.After(now) {
			continue
		}
		order = append(order, node)
	}
	if len(order) == 1 && len(ps) > 0 {
		p.opts.Log.Info("proxy_pool: 全部节点冷却中，重置一次")
		p.mu.Lock()
		p.cooldown = make(map[string]time.Time)
		p.mu.Unlock()
		for _, node := range ps {
			if node != sticky {
				order = append(order, node)
			}
		}
	}
	if len(order) > p.opts.MaxAttempts {
		order = order[:p.opts.MaxAttempts]
	}
	return order
}

func (p *Pool) markOK(node string) {
	p.mu.Lock()
	p.sticky = node
	p.stickyAt = p.opts.Now()
	p.mu.Unlock()
}

func (p *Pool) markFail(node string) {
	p.mu.Lock()
	key := node
	if key == "" {
		key = "direct"
	}
	p.cooldown[key] = p.opts.Now().Add(p.opts.Cooldown)
	if node != "" && p.sticky == node {
		p.sticky = ""
	}
	p.mu.Unlock()
}

func (p *Pool) clientFor(node string) (*http.Client, error) {
	p.mu.Lock()
	if c, ok := p.proxyClients[node]; ok {
		p.mu.Unlock()
		return c, nil
	}
	p.mu.Unlock()

	c, err := p.opts.ProxyClientFactory(node)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.proxyClients[node] = c
	p.mu.Unlock()
	return c, nil
}

func newSOCKS5Client(node string) (*http.Client, error) {
	dialer, err := proxy.SOCKS5("tcp", node, nil, proxy.Direct)
	if err != nil {
		return nil, err
	}
	ctxDialer, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return nil, fmt.Errorf("socks5 拨号器不支持 Context")
	}
	tr := &http.Transport{
		DialContext:         ctxDialer.DialContext,
		MaxIdleConns:        10,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &http.Client{Transport: tr}, nil
}

func (p *Pool) fetch(ctx context.Context, node, rawURL string, params url.Values, headers map[string]string) (map[string]any, error) {
	timeout := p.opts.DirectTimeout
	client := p.opts.DirectClient
	tag := "直连"
	if node != "" {
		timeout = p.opts.ProxyTimeout
		tag = "s5 " + node
		var err error
		client, err = p.clientFor(node)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", tag, err)
		}
	}
	target := rawURL
	if len(params) > 0 {
		sep := "?"
		if strings.Contains(rawURL, "?") {
			sep = "&"
		}
		target = rawURL + sep + params.Encode()
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s HTTP %d", tag, resp.StatusCode)
	}
	var payload struct {
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if len(payload.Data) == 0 {
		if node == "" {
			return nil, errors.New("直连返回空 data")
		}
		return nil, errors.New("代理返回空 data")
	}
	return payload.Data, nil
}

// FetchCapitalFlow 按 urls 顺序直连尝试，全部失败或 data 为空后改走 socks5 代理，
// 返回东财接口的 data 字典。直连试完全部 urls；代理节点只用 urls[0]（与 Python 一致）。
// 全部候选失败时返回错误，由调用方决定是否降级/空响应。
func (p *Pool) FetchCapitalFlow(ctx context.Context, urls []string, params url.Values,
	headers map[string]string) (map[string]any, error) {
	if len(urls) == 0 {
		return nil, errors.New("proxy_pool: 未提供 URL")
	}
	p.mu.Lock()
	hasPool := len(p.proxies) > 0
	p.mu.Unlock()
	if !hasPool {
		p.TryLoad(ctx)
	}

	var last error
	for _, node := range p.candidates() {
		tested := urls
		if node != "" {
			tested = urls[:1]
		}
		for _, u := range tested {
			tag := "直连"
			if node != "" {
				tag = "s5 " + node
			}
			data, err := p.fetch(ctx, node, u, params, headers)
			if err == nil {
				p.markOK(node)
				p.opts.Log.Info("proxy_pool: 成功", "node", tag)
				return data, nil
			}
			last = err
			p.markFail(node)
			p.opts.Log.Info("proxy_pool: 失败", "node", tag, "error", truncate(err.Error(), 100))
		}
	}
	return nil, fmt.Errorf("fund flow 全候选失败: %v", last)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
