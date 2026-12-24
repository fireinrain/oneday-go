# 架构优化基线报告（Phase 0）

> 对应 `oneday-go架构优化/` 方案。本报告只记录现状与计划，不改业务行为。

## 1. 基线与环境

| 项 | 值 |
|---|---|
| 仓库 | `github.com/fireinrain/oneday-go` |
| 基线提交 | `020633e07a5a7aaef75b4f898c054b8f0268ba12` |
| Go | `go1.27.5 darwin/amd64` |
| 数据库 | SQLite（默认）；方言层支持 PostgreSQL / MySQL |
| 前端 | Vue 3 + TypeScript + Vite |
| 基线工作区 | 干净（仅未跟踪的 `oneday-go架构优化/` 方案目录） |

### 基线命令与结果

```
$ git status --short
?? oneday-go架构优化/

$ gofmt -l .
（无输出）

$ go vet ./...
（通过，无输出）

$ go test ./...
46 个测试包全部通过
```

`go test -race ./...` 在 2026-12-24 的上一轮已全量通过（46 个测试包）。

## 2. 依赖地图（改造前）

### 2.1 应用装配

```
cmd/server/main.go
  └── bootstrap.New(ctx)
        ├── config.Load()
        ├── database.Open / MigrateDialect
        ├── auth.NewSQLRepository + auth.NewService + Init
        ├── tdx.New(TDX_ADDR)
        ├── store.New(db)
        ├── tasks.NewManager(2h)
        ├── cache.New(...)
        ├── jobs.NewCron(...)               （cfg.Scheduler.Enabled）
        ├── transport/http.NewRouter(RouterDeps{...})
        │     ├── 创建 sina/tencent/eastmoney/exchange/coinlore/gate/cls/cnindex/hithink/thsweb 客户端
        │     ├── 创建 klinefill.Ensurer
        │     ├── 创建 calendar/review/diary/usmarket/crypto/fundflow/nationaltm/live/hotrank/
        │     │        watchlist/portfolio/zengzt/cbvolume/track/game/backfill/dataadmin/report/
        │     │        auction/strategy/backtest/indices/xuanxue/sentiment 的 Service 与 Handler
        │     ├── 创建并注册 5 个 Cron Job（nt-sync、hot-rank、cb-rescan、daily、backfill）
        │     └── 注册所有 HTTP 路由与 SPA 兜底
        └── transport/http.NewServer(...)
```

### 2.2 关键源码位置

| 位置 | 行数（改造前） | 问题 |
|---|---:|---|
| `internal/bootstrap/bootstrap.go` | 182 | 只做基础资源装配，未承担 Router 内的全部装配 |
| `internal/transport/http/router.go` | 687 | 同时是路由与隐式 Composition Root：构造 10+ 外部客户端、25+ Service、Cron Job |
| `internal/platform/tasks/tasks.go` | 157 | 每次 Submit 起一个 Goroutine；无队列/并发/超时/取消/关闭接纳；`Wait` 后用 `WaitGroup` 竞态 |
| `internal/jobs/cron.go` | 83 | Job 用 `context.Background()` 运行，不响应应用级取消 |
| `internal/platform/cache/cache.go` | 290 | singleflight 回源使用首个调用者的 Context |
| `internal/modules/review/service.go` | 499 | Service 直接持有 `*store.Store`（只用 3 个方法） |

### 2.3 任务提交点（改造前）

| 文件 | 数量 | 说明 |
|---|---:|---|
| `internal/modules/track/handler.go` | 2 | `Refresh`、`CatchUp` |
| `internal/modules/game/handler.go` | 1 | `New` |
| `internal/modules/backtest/handler.go` | 1 | `Run` |
| `internal/modules/backfill/handler.go` | 1 | `DailyRun` |
| `internal/modules/strategy/handler.go` | 2 | `Pick`、`PickPerfRun` |

全部使用 `h.tasks.Submit(func() (any, error) { ... context.Background() ... })`。

### 2.4 前端任务状态

`web/src/api/index.ts` 中任务状态类型为 `'running' | 'done' | 'error'`；
`useTaskPoll.ts` 只在 `status === 'running'` 时继续轮询。
`Picker.vue:192`、`DataManage.vue:177` 也以 `status !== 'running'` 判断终态。
**若新增 `queued` 状态，这些判断仍会把 `queued` 视为终态**，因此 Task Manager
保持只使用现有三态（排队中的任务对外仍为 `running`，并带 `queued: true` 辅助标记可选）。

### 2.5 行情数据源实例化位置（改造前）

| 来源 | 创建位置 | 主要用途 |
|---|---|---|
| `sina` | router.go | 交易日历抓取、成交额榜 |
| `tencent` | router.go | A 股行情、成交额、热榜/自选/国家投资/竞价/可转债/美股/分时 |
| `eastmoney` | router.go | 三池、板块资金、成交额、指数成交额、自由流通股本、可转债列表、分时 |
| `exchange` | router.go | 交易所官方成交额 |
| `coinlore` / `gate` | router.go | 加密观察 |
| `cls` | router.go | 电报、板块资金、涨停原因 |
| `cnindex` | router.go | 创业板成分 |
| `hithink` | router.go | 盘面动态同花顺两接口 |
| `thsweb` | router.go | 可转债列表第三级 |
| `tdx` | bootstrap.go | 日 K 区间、指数成交额 |

## 3. 风险与执行顺序

| 优先级 | 项 | 计划阶段 |
|---|---|---|
| P0 | Router 拆分、bootstrap 统一装配 | Phase 1 |
| P0 | Task Manager 有界化、Context、超时、panic recover | Phase 2 |
| P0 | Cron Context 与 App Shutdown 顺序、错误聚合 | Phase 3 |
| P1 | Cache singleflight 回源 Context 隔离 | Phase 4 |
| P1 | Review Service 消费方接口试点 | Phase 5 |
| P1 | MarketData 装配迁出与来源策略 | Phase 6 |
| P2 | 领域类型化与架构守卫 | Phase 7 |

## 4. 兼容性约束

- 不改 HTTP 路径、JSON 字段、状态码、权限判断。
- 不改数据库 schema、迁移文件。
- 不改策略算法、交易参数、回测口径、复盘指标。
- 不改前端页面交互与依赖版本。
- 任务 ID 保持 16 位十六进制；任务 JSON 保持 `status/result/error/started/finished`，
  `status` 仍为 `running/done/error`，结果 TTL 默认 2 小时。
