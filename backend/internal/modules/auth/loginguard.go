package auth

import (
	"strings"
	"sync"
	"time"
)

// 登录失败限流默认值（与 Python app/login_guard.py 一致）。
const (
	DefaultLoginMaxFails   = 5
	DefaultLoginIPMaxFails = 20
	DefaultLoginWindow     = 15 * time.Minute
)

// LoginGuard 按 (IP, 账号) 与 IP 两个维度限制登录失败次数（固定窗口）。
//
// 与 Python 实现保持一致：
//   - 固定窗口内累计失败次数；
//   - 同一 (IP, 账号) 默认 5 次，同一 IP 默认 20 次；
//   - 登录成功只清零该 (IP, 账号)，IP 桶保留到窗口结束；
//   - 只记录失败次数，不保存密码；窗口过期后自动失效；
//   - 单实例进程内状态（与调度器/任务池一致），多副本时各进程独立计数。
type LoginGuard struct {
	maxFails   int
	ipMaxFails int
	window     time.Duration
	now        func() time.Time

	mu        sync.Mutex
	byAccount map[accountKey]*loginBucket
	byIP      map[string]*loginBucket
}

type accountKey struct {
	ip      string
	account string
}

type loginBucket struct {
	count int
	since time.Time
}

const loginPruneThreshold = 1024

// NewLoginGuard 创建限流器；<=0 的配置使用默认值。
func NewLoginGuard(maxFails, ipMaxFails int, window time.Duration) *LoginGuard {
	if maxFails <= 0 {
		maxFails = DefaultLoginMaxFails
	}
	if ipMaxFails <= 0 {
		ipMaxFails = DefaultLoginIPMaxFails
	}
	if window <= 0 {
		window = DefaultLoginWindow
	}
	return &LoginGuard{
		maxFails:   maxFails,
		ipMaxFails: ipMaxFails,
		window:     window,
		now:        time.Now,
		byAccount:  make(map[accountKey]*loginBucket),
		byIP:       make(map[string]*loginBucket),
	}
}

func normalizeLoginAccount(account string) string {
	return strings.ToLower(strings.TrimSpace(account))
}

// RetryAfter 返回还需等待的时长；0 表示放行。
func (g *LoginGuard) RetryAfter(ip, account string) time.Duration {
	if g == nil {
		return 0
	}
	key := accountKey{ip: ip, account: normalizeLoginAccount(account)}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	var wait time.Duration
	check := func(b *loginBucket, limit int) {
		if b == nil || b.count < limit {
			return
		}
		left := b.since.Add(g.window).Sub(now)
		if left > wait {
			wait = left
		}
	}
	check(g.byAccount[key], g.maxFails)
	check(g.byIP[ip], g.ipMaxFails)
	if wait < 0 {
		return 0
	}
	return wait
}

// Fail 记录一次登录失败。
func (g *LoginGuard) Fail(ip, account string) {
	if g == nil {
		return
	}
	key := accountKey{ip: ip, account: normalizeLoginAccount(account)}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.byAccount[key] = bumpBucket(g.byAccount[key], now, g.window)
	g.byIP[ip] = bumpBucket(g.byIP[ip], now, g.window)
	if len(g.byAccount)+len(g.byIP) > loginPruneThreshold {
		g.pruneLocked(now)
	}
}

// Success 登录成功：清掉该 (IP, 账号) 的失败计数（IP 桶保留到窗口结束）。
func (g *LoginGuard) Success(ip, account string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	delete(g.byAccount, accountKey{ip: ip, account: normalizeLoginAccount(account)})
	g.mu.Unlock()
}

// Reset 清空全部计数（测试用）。
func (g *LoginGuard) Reset() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.byAccount = make(map[accountKey]*loginBucket)
	g.byIP = make(map[string]*loginBucket)
	g.mu.Unlock()
}

func bumpBucket(b *loginBucket, now time.Time, window time.Duration) *loginBucket {
	if b == nil || now.Sub(b.since) >= window {
		return &loginBucket{count: 1, since: now}
	}
	b.count++
	return b
}

func (g *LoginGuard) pruneLocked(now time.Time) {
	for k, b := range g.byAccount {
		if now.Sub(b.since) >= g.window {
			delete(g.byAccount, k)
		}
	}
	for k, b := range g.byIP {
		if now.Sub(b.since) >= g.window {
			delete(g.byIP, k)
		}
	}
}
