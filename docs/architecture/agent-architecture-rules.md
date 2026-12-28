# 架构优化补充规则

> 与仓库根目录 `AGENTS.md` 配套的架构重构专项规则（来源：`oneday-go架构优化/AGENTS-补充规则.md`）。
> 本文件不覆盖 `AGENTS.md`，两者同时生效。

1. 当前项目继续采用模块化单体；没有经过 ADR 批准，不得拆微服务、引入消息队列或更换 HTTP 框架。
2. `internal/bootstrap` 是唯一 Composition Root。只有 bootstrap 负责创建具体数据库、Redis、行情 Provider、Task Manager、Cron、Service 和 HTTP Server 实例。
3. `internal/transport/http` 只处理 HTTP 协议。禁止在 Router 内实例化具体行情源、缓存客户端、Store、Task Manager、Cron Job 或业务 Service。
4. 重构初期允许暂时保留现有模块 `Register` API；必须先迁出构造和调度逻辑，再按垂直切片把 Echo 适配器迁到 `transport/http`，禁止一次性修改所有模块。
5. `modules/*` 不得依赖 Echo Context、HTTP Response 或具体数据库驱动。Service 只接收 `context.Context` 和业务 DTO/参数。
6. Repository 接口由消费方定义，保持最小化；禁止创建覆盖全系统的通用 Repository 巨型接口。
7. 共享 `store.Store` 在迁移期允许存在。新模块或新用例不得无理由扩大对 `*store.Store` 的依赖；旧模块逐个试点迁移。
8. Task Manager 必须有 Worker 并发上限、队列上限、任务超时、关闭接纳机制、取消路径和 panic recover。不得每次 Submit 无上限创建 Goroutine。
9. Task API 现有 Task ID、JSON 字段、终态语义和两小时 TTL 默认行为属于兼容契约。新增 queued/canceled 状态前必须检查并更新前端和契约测试。
10. 已接纳异步任务不应直接继承 HTTP Request Context；任务执行 Context 由 Task Manager 的应用 root Context 派生，并拥有明确 timeout。
11. Shutdown 必须先停止接收新请求/新任务，再停止 Cron，等待或取消已接纳任务，最后关闭 Redis、Provider 和 DB。不得忽略 Wait/Stop 错误。
12. Cron 的每次 Job 执行必须能收到应用级 Context 和独立 timeout；`SkipIfStillRunning` 只代表单进程防重，不得宣称分布式互斥。
13. Singleflight 的共享回源生命周期不能由某一个 waiter 的 Request Context 决定；waiter 取消与共享 operation 取消必须分离。
14. 行情兜底只能用于数据语义一致的能力；必须保留单位、复权、交易日、更新时间和来源元数据。不得将不同平台的资金流/热榜/事件口径混为同一数据。
15. 结构体替换 `map[string]any` 必须通过 Adapter 边界逐步进行，并验证 NULL、缺失字段、单位、排序、时间和 JSON 兼容。
16. 架构重构默认不改业务算法、交易参数、数据库 schema、HTTP 契约、前端交互和依赖版本。
17. 每个阶段必须单独测试、单独报告、单独提交；不得声称执行过实际未运行的测试。

## 当前落地位置

| 规则 | 落地位置 / 证据 |
|---|---|
| 1 模块化单体 | `docs/architecture/overview.md`、`oneday-go架构优化/adr/ADR-001` |
| 2~4 Composition Root | `backend/internal/bootstrap/{app,wire_database,wire_infra,wire_modules,wire_http,wire_jobs}.go` |
| 5、6、15 模块边界 | 各模块 `ports.go` 定义 Store 小接口；`modules/review/{ports.go,service.go}`、`modules/review/storeadapter`；HTTP 适配在 `transport/http/handlers/<domain>` |
| 7 渐进式 Store | `docs/architecture/backend.md` |
| 8~11 Task/生命周期 | `backend/internal/platform/tasks`、`backend/internal/bootstrap/app.go`、`backend/internal/jobs/cron.go` |
| 12 Cron Context | `backend/internal/jobs/cron.go`、`backend/internal/config/config.go` |
| 13 Singleflight | `backend/internal/platform/cache/cache.go` |
| 14 行情来源 | `backend/internal/platform/marketdata/coordinator.go`、`docs/architecture/marketdata-capabilities.md` |
| 16 不改变契约 | `go test ./...`（含 OpenAPI 契约与路由权限矩阵；测试包数量以实际输出为准） |
| 17 分阶段提交 | `docs/migration/progress.md` |
| 静态守卫 | `backend/internal/archtest/arch_test.go`（当前白名单 0 项） |
