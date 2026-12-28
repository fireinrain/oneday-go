# 技术债清单

> 架构优化（`oneday-go架构优化/` Phase 0~7）完成后的剩余项。
> 已解决项见 [known-issues](../migration/known-issues.md)，现状见
> [status](../migration/status.md)。

## 1. 架构遗留（有合理理由，后续可逐步处理）

| 项 | 现状 | 原因 / 计划 |
|---|---|---|
| 多数模块的 Store 接口含 `store.*` 类型 | 22 个模块通过 `ports.go` 定义自己的 `Store` 小接口，但部分方法签名仍引用 `store.*` 类型（如 `store.PoolKind`、`store.KlineLite`） | 这些是迁移期的数据契约类型，接口本身已由消费方定义且不再持有 `*store.Store`；后续可按需把这些类型也迁到模块内 |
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

## 4. 后端性能与生命周期优化清单（2026-12-27 审查）

> 触发背景：完成 `prev_row` 修正（commit `9e5ee8d`）后对 `backend/internal` 全量静态审查。
> 结论：无正确性缺陷，问题集中在「按股票/按持仓/按日期逐条查库」「批量写 SQL 形态不稳定」
> 「后台 goroutine 不接 root Context」「热路径重复序列化」四类。
> 第 1~11 条本轮已实现（见下表），第 12~15 条为渐进项，暂不改动。

### 4.1 已实现（第 1~11 条）

| # | 问题 | 改造方式 | 主要位置 |
|---|---|---|---|
| 1 | 选股/策略/小游戏/回测/跟踪逐只拉全量日线再取所需字段 | 新增 `store/klinebatch.go`：`KlineCloseAndNext`（400 只一批，两条 SQL 取当日收盘与之后首根日线开盘）、`KlineMaxDate`、`KlineRecent`、`LatestKlineMany`；`strategy.BuildPicks` 改为一次批量取数；`game` 改 `KlineRecent(500)`；`backtest` 兜底改按窗口取；`track` 按入池日/涨停日起取 | `store/klinebatch.go`、`strategy/{picker,strategy,ports}.go`、`game/{service,ports}.go`、`backtest/service.go`、`track/engine.go` |
| 2 | 国家队分析 N+1：逐股查 VWAP、逐行更新成本、逐股 upsert 基础信息 | VWAP 按 `ts_code|end_date` 记忆化（`RunAnalysis`/`RepairAnalysis` 共用）；`UpdateNTPositionCostsBatch`（事务 + 预编译语句）；`UpsertNTStockBasics` | `store/nationaltm.go`、`nationaltm/{engine,ports}.go` |
| 3 | 批量写库 SQL 文本随机（`map` 迭代列顺序导致跨行不同 SQL、无法复用执行计划） | `SaveDailyKline` 改走 `upsertGrouped`；`upsertGrouped` 重建为「按排序后列集合分组」的统一实现，新增 `insertIgnoreGrouped` | `store/{pickperf,dataadmin}.go` |
| 4 | 组合刷新逐持仓查最新价、逐行回写 | `LatestKlineMany` 批量取价，缺失代码按需补抓后重查一次；`SetPortfolioPositionPrices` 事务批量回写；`RefreshAll` 保留「价格未变不写库」语义 | `store/{klinebatch,portfolio}.go`、`portfolio/{service,ports}.go` |
| 5 | 涨停跟踪入池逐只 3 次查询（存在性、日线、插入） | `TrackExistingCodes` + `KlineSeriesMany` + `AddTrackPools`（`insertIgnoreGrouped`），先内存过滤再批量落库 | `store/track.go`、`track/{engine,ports}.go` |
| 6 | 竞价验证逐日查竞价数据与下一交易日 | `CallAuctionRowsForDates` 一次取区间；`NextOpenDaysMap` 一次读日历区间推导每日下一交易日；单测与逐日 `NextOpenDays` 结果对拍 | `store/tradeday.go`、`auction/{validation,ports}.go` |
| 7 | 后台 goroutine 不接 root Context，Shutdown 不等待；任务表无界 | `KlineJobManager`/`BackupManager`/`NTJobManager` 增加 `SetRootContext`/`Shutdown`，`bootstrap` 统一在停机时调用；`NTJobManager` 仅保留最近 50 条已结束任务 | `dataadmin/{klinejob,backup}.go`、`nationaltm/ntjob.go`、`bootstrap/{app,wire_infra,wire_modules}.go` |
| 8 | 认证中间件每请求 2 次查库（session + user） | `ResolveToken` 加 30s / 512 条主体短缓存；登出、改密、改用户/删用户即时失效 | `auth/service.go`、`auth/cache_test.go` |
| 9 | 缓存命中仍反序列化后再序列化 | 新增 `cache.GetOrSetJSON`：直接读写原始 JSON 字节，命中零编解码；10 个 handler 接入 | `platform/cache/cache.go`、`handlers/{indices,calendar,review,nationaltm,crypto,usmarket,zengzt,cbvolume,fundflow,auction}/handler.go` |
| 10 | 备份回退路径 `os.ReadFile`/`os.WriteFile` 整文件进内存 | 改 `copyFileStream`（`io.Copy` 流式复制） | `dataadmin/backup.go` |
| 11 | `report` 缺报计算在请求路径使用 `context.Background()` | `missingDays`/`expectedDates`/`isOpenDay` 透传请求 ctx | `report/service.go` |

说明与已知取舍：

- `GetOrSetJSON` 写入的缓存值就是响应片段原始 JSON 字节，与旧 `SetJSON` 兼容；`auction` 的 `force`
  分支仍走 `SetJSON`，`GetOrSetJSON` 命中旧格式对象时按默认分支重新 `Marshal`。
- `hotrank`/`live`/`watchlist` 模块内部对缓存值做 `any` 类型断言，本轮未改为原始字节缓存。
- `klinejob` 逐只抓取仍有 300ms 间隔的串行循环，未并发化（上游限流未评估，避免触发封禁）。
- 新增单测：`store/klinebatch_test.go`、`platform/cache/cache_test.go`（`GetOrSetJSON`）、
  `auth/cache_test.go`（查询次数与失效）、`nationaltm/ntjob_test.go`（Shutdown 取消与任务表有界）。

### 4.2 渐进项（第 12~15 条，本轮不做）

| # | 问题 | 观测数据 | 建议路径 |
|---|---|---|---|
| 12 | 巨型文件与 `map[string]any` 泛滥 | `game` 880、`fundflow` 872、`track` 821、`portfolio` 785、`hotrank` 677、`report` 671 行；约 120 处 `map` 切片 | 先按模块把返回契约固化为命名 DTO，逐字段核对 JSON 兼容后替换 |
| 13 | HTTP 抓取重试逻辑重复 | `hotrank/sources.go`、`live/sources.go`、`indices/source.go`、`report/github.go` 各自实现 | 抽到 `platform/marketdata` 的共享 HTTP 客户端（超时/重试/退避/UA） |
| 14 | 错误吞掉偏多 | ~~非测试代码 `_ =` / `, _ :=` 约 185 处~~ → 61 处（均为可忽略类别） | **已处理（2026-12-27）**，详见 4.3 |
| 15 | 日更步骤全串行 | `bootstrap/wire_daily.go` 轻量 9 步 / 重活 11 步 | 先梳理步骤间数据依赖，再按依赖分层并发；风险最高，放最后 |

### 4.3 第 14 条落地（2026-12-27）

按「写库、外部请求、文件操作优先；类型断言/字符串解析/资源关闭可忽略但必须留注释或统一助手」处理，
非测试代码的 `_ =` / `, _ :=` 从 186 处降到 61 处。剩余 61 处全部属于：类型断言、`Atoi`/`Sscan` 等
展示字段解析兜底、资源 `Close`、已注释的 `sql.ErrTxDone`，以及日志助手内部对错误的兜底处理。

已收敛的类别：

| 类别 | 处理方式 | 位置 |
|---|---|---|
| 调度元数据/抓取标记读写（`SetMeta`/`SetFetchMeta`/`GetMeta`/`GetFetchMeta`） | 新增带日志的读写助手，失败记录 Warn 不静默；`wire_jobs` 注册任务失败记录 Warn | `jobs/market.go`、`auction/capture.go`、`cbvolume/detect.go`、`dataadmin/service.go`、`backfill/service.go`、`bootstrap/wire_jobs.go` |
| 数据库写入 | 池写入、榜单落库、涨停原因、条件单标记等写失败改为返回错误或记录 Warn 并注明降级 | `dataadmin/service.go`、`fundflow/service.go`、`bootstrap/wire_modules.go`、`dataadmin/klinejob.go`、`handlers/calendar/handler.go` |
| 外部数据源失败 | 东财→新浪→本地的降级链、自由流通股本分页抓取、懒补日线/成交额等失败记录原因后再降级 | `fundflow/service.go`、`eastmoney/freefloat.go`、`game/service.go`、`backtest/service.go`、`review/service.go`、`strategy/strategy.go` |
| 文件操作 | 备份目录创建/临时目录读取/zip 打包读写与 Close/schema 导出/manifest 序列化失败不再跳过，改为任务失败或记录日志；清理类失败记录 Debug/Warn | `dataadmin/backup.go` |
| 缓存失效 | `InvalidatePrefix` 失败记录 Warn | `auction/capture.go`、`backfill/service.go`、`handlers/cbvolume/handler.go`、`auction/capture.go` |
| 响应写入 | `httpx` 错误响应写出失败记录 Warn | `shared/httpx/httpx.go` |
| 事务回滚 | 新增 `store.rollbackTx`：`sql.ErrTxDone` 视为正常，其余失败记录 Warn | `store/tx.go` 及全部 `store/*.go` |
| JSON 解析 | 元数据/统计指标解析失败记录 Debug/Warn 后按空值继续；统计序列化失败返回错误 | `game/service.go`、`track/{service,engine}.go`、`strategy/picker.go` |
| 读库失败 | 股票名称、行业映射、历史成本、任务最大日期、上一交易日等读失败记录 Warn 后降级 | `game/service.go`、`auction/{service,validation}.go`、`nationaltm/{service,engine}.go`、`dataadmin/health.go` |

验证：`gofmt -l internal` 无输出，`go vet ./...`、`go build ./...`、`go test ./...` 全部通过。
