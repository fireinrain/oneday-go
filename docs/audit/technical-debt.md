# 技术债清单

> 架构优化（`oneday-go架构优化/` Phase 0~7）完成后的剩余项。
> 已解决项见 [known-issues](../migration/known-issues.md)，现状见
> [status](../migration/status.md)。

## 1. 架构遗留（有合理理由，后续可逐步处理）

| 项 | 现状 | 原因 / 计划 |
|---|---|---|
| 多数模块的 Store 接口含 `store.*` 类型 | 20 个模块通过 `ports.go` 定义自己的 `Store` 小接口，但部分方法签名仍引用 `store.*` 类型（如 `store.PoolKind`、`store.KlineLite`） | 这些是迁移期的数据契约类型，接口本身已由消费方定义且不再持有 `*store.Store`；后续可按需把这些类型也迁到模块内 |
| `map[string]any` 透传 | Review 的池记录用命名类型 `PoolStock`（保留原列透传），Backtest 的交易/指标仍为 map | 原 Python `dict(row)` 透传语义和动态字段要求；类型化须逐个字段核对 JSON 兼容性（AGENTS 规则 15） |
| 模块内具体外部行情抓取器 | 部分模块自带抓取器（如 `live/sources.go`、`nationaltm` 的东财股东抓取器），由 bootstrap 注入 | 已在 bootstrap 统一装配；后续可继续抽到 `platform/marketdata` |
| 已接受的行为差异 | K-010、K-013、K-019、K-022、K-027 | 已有决策记录，不再改动（K-023 已按 D-023 修订修正；K-028 已按 D-026 修订实现 socks5 代理池） |

## 2. 验证遗留

| 项 | 现状 |
|---|---|
| 4 个前端页面交互逐项验证 | 资金趋势、数据管理、国家投资、策略选股「待测试」 |
| 各模块最终验收 | 功能矩阵多为「测试通过」，尚未逐项标记「已验收」 |
| 部署与回滚演练 | 未做最终演练 |
| 默认跳过的集成测试 | `PG_TEST_DSN` / `MYSQL_TEST_DSN`（需 `-p 1`）、通达信真实行情（`TDX_INTEGRATION=1`）、hithink 真实 Key（`HITHINK_API_KEY`） |

## 3. 已在本轮完善的可测性

- `internal/archtest`：静态依赖守卫（7 条包依赖规则 + 禁止模块内 `*store.Store`，白名单 0 项）。
- `tasks`：任务对外状态新增 `queued`（排队中），前端同步支持；任务错误文本脱敏
  （password/token/api_key/Authorization/Bearer/DSN 凭证等）并截断 500 字节。
- `internal/bootstrap/app_test.go`：完整装配端到端、Shutdown 生命周期、Cron 注册数。
- `internal/platform/tasks`：并发上限、队列满、关闭、超时、取消、panic、TTL、容量清理、并发安全。
- `internal/platform/cache`：single-flight 生命周期与超时、Close。
- `internal/modules/review`：Fake Repository 单测、HTTP 契约测试、Store Adapter 集成测试。
