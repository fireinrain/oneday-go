# OpenCode Prompt｜Phase 4：Cache Singleflight Context 隔离

请阅读 `01-现状审计.md` 的 Cache 部分，并先检查当前 cache.go 是否仍有同样实现。

目标：一个 waiter 的 Context 取消不应意外终止其他 waiter 共享的回源；所有 waiter 可以独立停止等待。

要求：
- 分开 waiter Context 与 shared loader Context。
- shared loader Context 由 Cache/应用生命周期控制并设置 timeout。
- Cache Close 后不允许接收新 loader，并取消在途 loader（若现有结构支持）。
- Redis 故障降级行为、缓存 key 规则、TTL、前缀失效契约不变。
- 对所有 waiter 取消后的 shared work 是否继续，写出明确策略并测试。

测试：同 key 单次回源、leader waiter cancel、follower cancel、全部 waiter cancel、loader timeout、cache close、Redis 不可用 fallback、race。

不要引入新缓存库，不要更改业务缓存 key 或 TTL。
