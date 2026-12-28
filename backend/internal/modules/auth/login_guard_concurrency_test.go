package auth

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// 并发登录失败必须原子累计，达到账号阈值后所有后续请求都被限流；
// 只清零成功账号自身，IP 桶与其他账号互不影响。
func TestLoginGuardConcurrentFailures(t *testing.T) {
	const fails = 25
	g := NewLoginGuard(5, 100, time.Minute)
	g.now = func() time.Time { return time.Date(2026, 1, 8, 10, 0, 0, 0, time.UTC) }

	gate := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < fails; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-gate
			g.Fail("203.0.113.10", " Victim@Example.com ")
			_ = g.RetryAfter("203.0.113.10", "victim@example.com")
		}(i)
	}
	close(gate)
	wg.Wait()

	if wait := g.RetryAfter("203.0.113.10", "victim@example.com"); wait <= 0 {
		t.Fatal("达到阈值后应返回等待时长")
	}
	if wait := g.RetryAfter("203.0.113.10", "other@example.com"); wait > 0 {
		t.Fatal("其他账号不应被账号阈值限流")
	}
	if wait := g.RetryAfter("203.0.113.11", "victim@example.com"); wait > 0 {
		t.Fatal("其他 IP 不应被该 IP 的失败记录限流")
	}

	g.Success("203.0.113.10", "victim@example.com")
	if wait := g.RetryAfter("203.0.113.10", "victim@example.com"); wait > 0 {
		t.Fatalf("成功登录应清零该账号失败计数, wait=%v", wait)
	}

	// IP 级上限仍保留，并保护同一 IP 下未被单独限流的账号。
	g2 := NewLoginGuard(100, 3, time.Minute)
	g2.now = g.now
	var wg2 sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg2.Add(1)
		go func(i int) {
			defer wg2.Done()
			g2.Fail("198.51.100.7", fmt.Sprintf("user-%d", i))
		}(i)
	}
	wg2.Wait()
	if wait := g2.RetryAfter("198.51.100.7", "another"); wait <= 0 {
		t.Fatal("达到 IP 阈值后应限流该 IP 的新账号")
	}
}
