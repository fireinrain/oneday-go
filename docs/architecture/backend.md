# 后端架构

> 本文描述**当前**的 Go 后端结构。历史设计过程见 `docs/migration/`。

## 目录结构

```
backend/
├── cmd/
│   ├── server/main.go                  # 入口：加载应用、监听信号、Shutdown
│   └── migrate-db/main.go              # SQLite → PostgreSQL/MySQL 数据迁移工具
├── internal/
│   ├── bootstrap/                      # 唯一 Composition Root
│   │   ├── app.go                      # App、New、Shutdown（幂等、聚合错误）
│   │   ├── wire_database.go           # 打开数据库与迁移
│   │   ├── wire_infra.go              # Cache / Tasks / Cron / 全部行情 Provider
│   │   ├── wire_modules.go            # 业务 Service/Handler 与 RouteMount
│   │   ├── wire_http.go               # Router + Server
│   │   └── wire_jobs.go               # Cron 任务注册
│   ├── archtest/arch_test.go          # 包依赖静态守卫（go test 自动执行）
│   ├── config/config.go                # TOML + 环境变量
│   ├── platform/
│   │   ├── database/                   # 连接、方言层、迁移执行器、备份导出
│   │   ├── cache/                      # Redis 缓存 + 熔断 + single-flight
│   │   ├── tasks/                      # 进程内任务池（Submit/Get/Wait）
│   │   ├── logger/                     # slog
│   │   └── marketdata/                 # 行情源适配器
│   │       ├── marketdata.go          # 小接口：Quote/Kline/Instrument/Closer
│   │       ├── tdx/                    # 通达信（首选数据源）
│   │       ├── tencent/  eastmoney/  sina/  cls/  cnindex/  exchange/
│   │       ├── hithink/                # 同花顺官方金融数据服务（129 个 REST 路径）
│   │       ├── thsweb/                 # 同花顺网页端点
│   │       ├── coinlore/  gate/        # 加密 / 美股
│   │       ├── proxypool/              # socks5 代理池（实时资金流直连失败时降级）
│   │       └── klinefill/              # 按需补齐日线
│   ├── store/                          # 共享数据访问（交易日、meta、日线…）
│   ├── shared/
│   │   ├── apperr/                     # 应用错误
│   │   ├── dbval/                      # 动态行值转换
│   │   ├── httpx/                      # 响应信封、错误处理、分页
│   │   ├── marketclock/                # 市场状态
│   │   ├── marketcycle/                # 情绪周期
│   │   ├── numutil/                    # Python 兼容舍入
│   │   └── timeutil/                   # 东八区与日期格式
│   ├── strategy/                       # 策略公共因子、成交假设、负面清单
│   ├── jobs/                           # 调度任务（cron、日更、回补、可转债重扫…）
│   ├── transport/http/
│   │   ├── server.go                   # http.Server 生命周期与优雅关闭
│   │   ├── router.go                   # Echo 组装、中间件顺序、路由注册
│   │   ├── middleware/accesslog.go      # 访问日志
│   │   └── handler/health.go            # /api/health、/api/ready
│   ├── modules/                        # 业务模块（纯 Service / 模型 / ports，不依赖 Echo）
│   │   ├── auction/  auth/  backfill/  backtest/  calendar/  cbvolume/
│   │   ├── crypto/  dataadmin/  diary/  fundflow/  game/  hotrank/
│   │   ├── indices/  live/  marketamount/  nationaltm/  portfolio/
│   │   ├── report/  review/（含 storeadapter/）  sentiment/  strategy/
│   │   └── track/  usmarket/  watchlist/  xuanxue/  zengzt/
│   └── transport/http/handlers/       # HTTP 适配（每域一包：handler.go / routes.go）
│       ├── auction/  auth/  backfill/  backtest/  calendar/  cbvolume/
│       ├── crypto/  dataadmin/  diary/  fundflow/  game/  hotrank/
│       ├── indices/  live/  nationaltm/  portfolio/  report/  review/
│       └── sentiment/  strategy/  track/  usmarket/  watchlist/
│           xuanxue/  zengzt/
├── configs/config.toml
├── migrations/                         # 基线 + 方言迁移脚本
├── Dockerfile
├── Makefile
└── go.mod
```

## 业务模块模板

每个领域一个目录，避免「万能 Service」：

```
modules/<domain>/          # 业务层：只依赖 context / shared / 本模块 ports
├── model.go / dto.go / service.go / ports.go（Store、Filter 等小接口）
├── *_test.go
└── storeadapter/（仅 review 试点：用共享 store.Store 实现 Repository）

transport/http/handlers/<domain>/   # HTTP 适配层
├── handler.go             # Echo Handler：绑定 → 校验 → 调 Service → 响应
├── routes.go              # Register(g *echo.Group, h *Handler, mw...)
└── *_test.go
```

并非每个模块都需要全部文件：只在存在替换、隔离或测试需求时才定义接口。
迁移时一个模块必须完成：原行为分析 → DTO/模型 → Repository →
Service → Handler → 路由 → 测试 → 行为对照。

## 中间件顺序

当前（外层 → 内层，见 `transport/http/router.go`）：

1. `RequestID`：最先执行，日志与错误响应都带请求 ID。
2. `Recover`：兜住 panic。
3. `AccessLog`：方法、路径、状态、耗时、请求 ID。
4. `CORS`：仅在配置了 `cors.allow_origins` 时启用（显式来源 + `AllowCredentials`，预检尽早返回；禁止 `*` 与凭证混用）。
5. `CSRFGuard`：Cookie 会话的写请求必须携带同源 `Origin`/`Referer`（或显式允许的 CORS 来源）；Bearer/未带 Cookie 的请求放行。同源协议按「直连 TLS → `CF-Visitor` → `X-Forwarded-Proto` → http」判定，避免多层 HTTPS 代理下把同源写请求误判为 403。
6. `BodyLimit`：请求体大小限制。
7. `RequireUser`：全站登录门禁，白名单为健康检查、就绪检查与 `/api/auth/*`（原第三方全网热度代理不再免登录）。

认证/授权在业务路由组上按需添加（`auth.RequirePermission`）；
限流、超时按接口风险单独评估。

当前受权限点保护的业务路由（显式权限，不再依赖“仅登录”）：
- 只读分析接口统一 `data:read`：`/api/review/*`、`/api/ff/*`（GET）、`/api/indices/*`、`/api/sentiment/*`、`/api/hot-rank/*`（GET）、`/api/live/*`、`/api/nt/*`（GET）、`/api/us-market/snapshot`、`/api/crypto/snapshot`、`/api/xuanxue/*`、`/api/data/status`；
- `data:write`：`/api/ff/fetch` 与 `/api/ff/import`、`/api/hot-rank/capture`、`/api/nt/*`（POST）、`/api/admin/backfill/*`、`/api/data/*` 写接口；
- `/api/track/*` 读写拆分：GET（pool/ready/summary/backtest-stats/task）→ `data:read`；POST/DELETE（refresh/catch-up/confirm/exit/purge/add/pool-from）→ `data:write`；
- `/api/watchlist/*`（含查询、行情、分组、导入、批量删除）→ `watchlist:write`；`/api/zengzt/pool`、`/api/cb-volume/*` → `watchlist:write`；
- `/api/diary/*`（含查询、导出、自动填充、导入、清空）→ `diary:write`；
- `/api/portfolio/*` → `portfolio:write`；`/api/game/*` → `game:play`；`/api/reports/*` → `reports:read`；`/api/users*` → `user:manage`；
- 备份与清理北交所（`/api/data/backup*`、`/api/data/purge-beijing`）→ `user:manage`（仅 `super_admin`）。
只读观察员（`viewer`，仅 `data:read`、`reports:read`）可直接调用只读分析接口，调用写接口与未授权业务接口返回 403；未登录返回 401。
角色权限矩阵：`super_admin` 拥有全部权限（含 `user:manage` 用户管理）；`admin` 与超级管理员的唯一差别是**没有** `user:manage`，其余业务权限全部相同；前端「数据管理 → 用户管理」「数据备份」「清理北交所」仅 `user:manage` 可见。
前端 `web/src/auth.ts` 的 `PAGE_PERMISSIONS` 覆盖全部 16 个业务页面（只读分析页统一 `data:read`，`/watchlist` 与 `/track` 页面本身要求 `data:read`，页内写按钮按 `data:write` / `watchlist:write` / `user:manage` 隐藏）；`useWatchlistToggle` 在无 `watchlist:write` 时不拉 `/api/watchlist`，预警引擎仅对具备 `watchlist:write` 的账号发起行情扫描。

## 错误模型

- `apperr.Error`：`Status`（HTTP）、`Code`（业务码）、`Message`（对外稳定文案）、`Err`（内部原因，不对外）。
- 上游/第三方故障用 `apperr.Upstream("稳定文案", err)`（502）或 `apperr.ServiceUnavailable("稳定文案", err)`（503）包装，禁止在 `Message` 拼接 `err.Error()`；`apperr.PublicMessage(err, fallback)` 供非错误返回字段（`error` / `warnings`）取安全文案。
- Echo 的 `HTTPStatusCoder`（404/405/413 等）统一转成信封；4xx 保留安全业务消息，5xx 一律使用稳定中文文案，不透传 `HTTPError.Message`。
- 未知错误：记录结构化日志（含 request ID），对外固定「服务器内部错误」。
- 失败信封附带 `request_id`（来自 `X-Request-ID`），供用户报障时对照服务端日志。

## 问财收藏 / 策略订阅 / 回测

- 表：`migrations/0003_wencai_subscriptions.sql`（`wencai_favorite`、`wencai_subscription`、`wencai_subscription_run`、`wencai_subscription_pick`，另生于 postgres/mysql 方言目录）；`0007_wencai_global_scope.sql`（三方言）移除 `wencai_favorite` / `wencai_subscription` 的 `user_id` 与用户级唯一约束，改为全局 `question_hash` 唯一。系统定位为个人使用，问财收藏与策略订阅是全局共享数据，不按账号隔离。
- 接口（均要求 `pick:run` 权限，不注入用户维度，所有登录账号共享同一份收藏/订阅）：
  `GET/POST /api/wencai/favorites`、`DELETE /api/wencai/favorites/:fid`；
  `GET/POST /api/wencai/subscriptions`、`PUT/DELETE /api/wencai/subscriptions/:sid`、`POST /api/wencai/subscriptions/:sid/run`、`GET /api/wencai/subscriptions/:sid`、`GET /api/wencai/subscriptions/:sid/runs/:rid`。
- 订阅创建/修改时先试查一次（`PerPage=1, Refresh=true`）：仅支持 `query_type=stock`；结果 >100 只返回 422「结果集过大，不适合作为策略订阅」且不落库；=0 或上游暂态失败（429/502/504）仍保存并返回 warning。
- 每日自动运行：`jobs.WencaiSubscriptionJob` 每 5 分钟检查，仅周一至周五 15:40–23:55 触发 `RunDueSubscriptions`；实际交易日由 `tradingDayStatus` 判断（交易日历只落库开市日，周末/节假日无行时用「不晚于当天的最近开市日 < 当天」判定为非交易日）。同一订阅同一交易日 upsert；成功/空/过大跳过，失败最多 3 次、间隔 15 分钟。
- 手动「立即运行」不受收盘窗口限制、强制回源；非交易日归属最近交易日。
- 回测口径：入选价取问财行「最新价」（兜底「收盘价」），至今涨跌幅 = 最新 `daily_kline.close` 相对入选价；仅当日线日期 ≥ 入选日才计算，否则留空显示「暂无行情」；每次运行与订阅最近 60 次均计算等权均收益/胜率/最佳/最差。

## 配置

环境变量 > `configs/config.toml` > 默认值。关键变量：
`FFS_CONFIG`、`SERVER_ADDR`、`STOCK_DATA_DIR`、`STOCK_DATABASE_URL`、
`ADMIN_EMAIL`、`ADMIN_PASSWORD`、`CORS_ALLOW_ORIGINS`、`TDX_ADDR`、
`HITHINK_API_KEY`、`WENCAI_COOKIE`、`WENCAI_PROXY_URL`、`WENCAI_TIMEOUT_SEC`、
`WENCAI_MIN_INTERVAL_MS`、`WENCAI_MAX_RETRIES`、`LOG_LEVEL`、`LOG_FORMAT`、`LOG_FILE_ENABLED`、`LOG_DIR`、
`LOG_MAX_SIZE_MB`、`LOG_MAX_BACKUPS`。

> 问财（wencai-go）为网页端接口客户端：默认匿名可查，被要求登录或触发访问限制时需提供
> `WENCAI_COOKIE`（浏览器复制）或 `WENCAI_PROXY_URL`。Cookie 属于敏感凭证，只从配置/环境变量读取，不写日志、不入库。

## 日志

- stdout 与文件并存：stdout 交给容器采集（`docker logs`），文件由程序自行留存。
- 文件按大小轮转：默认单文件 2MB、保留 2 个归档，即「1 个活跃 + 2 个归档 = 最多 3 个文件」。
- 目录默认 `<data>/logs`（本地 `backend/data/logs`、容器 `/app/data/logs`）。
- 文件不可创建/不可写时自动降级为仅 stdout，不阻断启动。
- 装配完成后调用 `slog.SetDefault`，使各模块 `slog.Default()` 兜底日志同样入文件。

## 数据库

- 默认沿用原项目 SQLite 文件，保证新旧系统可共库并行；也支持
  PostgreSQL / MySQL（方言层见 `database-dialects.md`）。
- Repository 只依赖 `database/sql`，不直接依赖驱动。
- 迁移由 `platform/database` 执行器按文件顺序应用（`migrations/`）。
- 备份：SQLite 为物理快照，PG/MySQL 为逻辑导出（`data.sql` + 方言 schema + manifest）。

## 测试策略

- 单元测试：Service 业务规则、纯函数。
- HTTP 测试：`httptest` + `echo.ServeHTTP` 验证状态码、信封、参数绑定。
- Repository：使用临时 SQLite 文件/内存库；`internal/store/critical_paths_integration_test.go` 的 `TestCriticalStoresIntegration` 覆盖 auth（SQL 仓储）、wencai、watchlist、diary、portfolio、nationaltm 的读写路径与并发边界：SQLite 每次运行；设置 `PG_TEST_DSN` / `MYSQL_TEST_DSN` 后在 PostgreSQL 16 / MySQL 8 上运行。**测试会清空目标库业务表，只能指向专用测试库**；同库多包测试时必须 `-p 1` 串行（`db-matrix` 已配置）。
- 路由权限：`bootstrap/route_permissions_test.go` 的 `TestWriteRoutePermissionMatrix` 对全部写路由断言匿名 401、viewer 403、`user:manage` 路由普通 admin 403；权限中间件在 handler 前拦截，不产生副作用。
- 并发边界：任务池上限/队列满/关闭排空（`platform/tasks`）、国家队任务 single-flight、登录限流并发累计、store 并发幂等写入与公司行动单次入账。
- 数据源：Fake 实现或 `httptest` 服务器，不依赖外网。
- 集成测试：`PG_TEST_DSN` / `MYSQL_TEST_DSN` 开启，需 `-p 1` 串行。
- 并发：`go test -race ./...`（CI 必跑）。
- 覆盖率门禁：`backend/scripts/check_backend_coverage.sh`，当前最低阈值 `internal/store >= 40%`、写操作路由所属 handler 包合计 `>= 25%`；不追求全仓库数字，阈值通过脚本顶部默认值/环境变量维护。

## 应用装配（Composition Root）

`internal/bootstrap` 是唯一创建具体实现的地方：

```text
cmd/server/main.go
  └── bootstrap.New(ctx)                // ctx 为应用级 root Context
        ├── wire_database.go  openDatabase
        ├── auth.NewService + Init
        ├── wire_infra.go      cache / tasks / jobs.CronScheduler / tdx / 各行情源 / klinefill
        ├── wire_modules.go   全部模块 Service/Handler → []http.RouteMount
        ├── wire_jobs.go      8 个 Cron Job：nt-sync / hot-rank / cb-rescan / proxy / auction / daily / backfill / wencai-subscriptions
        └── wire_http.go      NewRouter + NewServer
```

- `transport/http.RouterDeps` 只有 `Config`、`Log`、`DB`（健康检查用）、`Auth` 与
  `Mounts []RouteMount`；不再构造行情源、Service、任务或 Cron。
- 各业务模块的 HTTP 适配在 `transport/http/handlers/<domain>`，由 `bootstrap`
  通过 `RouteMount` 挂载。
- 模块中的 Service/Handler 可在 `wire_modules.go` 中看到全部构造与依赖注入。

## 后台任务池（`platform/tasks`）

- 固定 Worker + 有界队列，默认 `4` Worker、队列 `64`、单任务超时 `2h`、结果 TTL `2h`、
  最多保留 `1000` 条终态任务。
- 配置项 `[tasks]`：`workers`、`queue_size`、`task_timeout_sec`、`shutdown_grace_sec`、
  `result_ttl_sec`、`max_retained_tasks`（环境变量 `TASKS_*` 覆盖）。
- `Submit(ctx, SubmitOptions{Kind, Timeout}, TaskFunc)` 返回 `(TaskID, error)`：
  队列满 `ErrQueueFull`（HTTP 429）、已关闭 `ErrClosed`（HTTP 503）。
- 任务的执行 Context 由 Manager 的 root Context 派生并带超时，不继承 HTTP 请求取消；
  panic 会被 recover 并把任务置为 `error`，Worker 继续工作。
- 对外 JSON 契约：`{status, result, error, started, finished}`，
  `status` 为 `queued`（已接纳、排队中）/ `running`（执行中）/ `done` / `error`，
  task ID 仍为 16 位十六进制；前端 `useTaskPoll`、`Picker.vue`、`DataManage.vue`
  已同步把 `queued` 视为进行中。
- 终态 `error` 不再返回原始错误：仅 `apperr.Error` 的稳定 `Message` 可直接展示，超时/取消返回固定提示，其余统一「任务执行失败，请稍后重试」；原始错误经 `sanitizeErrorText` 脱敏后写服务端日志（`task_id` / `kind`），不进入任务状态接口。
- `Shutdown(ctx)`：停止接纳 → 排空已接纳任务 → ctx 到期后取消 root Context →
  最多再等 `shutdown_grace_sec` → 返回错误（含未退出任务数）。

## 缓存 single-flight（`platform/cache`）

- 共享回源的 Context 由 `Cache` 生命周期派生，并带 `LoaderTimeout`（配置
  `cache.loader_timeout_sec`，默认 120 秒，环境变量 `CACHE_LOADER_TIMEOUT_SEC`）。
- waiter 的取消只影响它自己等待，不影响共享回源；即使所有 waiter 都取消，
  已启动的回源仍会在上限内完成并写缓存。
- `Cache.Close()` 会取消在途回源，并让之后的新请求返回 `ErrClosed`。
- Redis 熔断/不可用时仍按原契约直接回源。

## Review Repository 试点

- `modules/review/ports.go` 定义消费方小接口 `Repository`：
  `PoolDates`、`PoolRows`、`MarketAmounts`，以及 `PoolStock`（保留原列透传语义）
  和 `MarketAmount`。
- `modules/review/storeadapter` 用共享 `store.Store` 实现该接口；
  `review.Service` 不再依赖 `*store.Store`，单测可用 Fake Repository。
- 当前 22 个业务模块在各自的 `ports.go` 定义了消费方 `Store` 接口
  （由 `*store.Store` 天然满足，运行时零变化），模块内不再声明 `*store.Store` 字段或参数。
- `LadderLevel.Stocks` 已类型化为 `LadderStock`；可空字段保留 `any` 以保持 JSON 原样。

## 行情源治理

- 所有行情源实例在 `bootstrap/wire_infra.go` 创建；
  能力矩阵与 fallback 规则见
  [`marketdata-capabilities.md`](marketdata-capabilities.md)。
- 分时能力使用 `marketdata.IntradayCoordinator`：按优先级降级、记录
  provider/capability/duration/success/error_class/fallback_used/data_at，
  不记录密钥。

## 架构守卫

`internal/archtest/arch_test.go` 随 `go test ./...` 执行，检查：

1. `platform` 不导入 `modules` / `transport`；
2. `modules` 不导入 `transport`；
3. `modules` 不导入 Echo（HTTP 适配已全部迁到 `transport/http/handlers/<domain>`）；
4. `transport/http` 不导入具体行情源子包、`store`、`platform/database`；
5. `store` 不导入 `modules` / `transport` / Echo；
6. `jobs` 不导入 `transport`；
7. `cmd/server` 只依赖 `bootstrap`；
8. `modules` 不得声明 `*store.Store` 字段/参数（`modules/review/storeadapter` 适配器除外）。

白名单当前为空（0 项）。

## 认证安全

- **会话凭证**：浏览器登录后 token 只写入 `ffs_session` HttpOnly Cookie（`Path=/`、`SameSite=Lax`、`Max-Age=7d`；HTTPS 直连、`X-Forwarded-Proto: https` 或 `[auth].cookie_secure / AUTH_COOKIE_SECURE` 时带 `Secure`），JSON 响应不返回 token；前端不再读写 `localStorage` 令牌，启动时清理旧版本遗留键。API 客户端仍可用 `Authorization: Bearer <token>`，认证中间件优先使用显式请求头。
- **CSRF**：`CSRFGuard` 对携带会话 Cookie 的写方法校验 `Origin`（缺省用 `Referer`）必须与请求同源或命中显式 CORS 白名单，否则 403；显式 Bearer 头与安全方法不受影响。同源协议推断顺序为直连 TLS → `CF-Visitor` → `X-Forwarded-Proto` → http，Cookie 的 `Secure` 判定共用该逻辑；反向代理必须透传外层 HTTPS 协议头（`deploy/nginx.conf` 已保留外层 `X-Forwarded-Proto`），或显式把公网来源配置到 `cors.allow_origins`。
- **前端启动校验**：路由守卫首次导航与 `App.vue` 挂载均通过 `/api/auth/me` 以 Cookie 解析身份，共享同一次在途请求；不再依赖本地 `token` 判断登录态。暴露的 iframe 均添加 `sandbox="allow-scripts allow-same-origin"`（第三方图表/云图）。
- **默认管理员密码启动告警**：启动时（`authSvc.Init` 之后）扫描启用中的 `super_admin`，用实际密码哈希校验是否仍使用默认密码 `admin123`；若是则输出一条 `WARN` 日志提示立即修改默认管理员账号密码，不拒绝启动；已改密或使用强密码初始化时不告警，日志不输出密码明文。检测失败也仅告警，不影响启动。
- 登录失败限流（`modules/auth/loginguard.go`）：固定窗口，同一 `(IP, 账号)` 默认 5 次、
  同一 IP 默认 20 次、窗口 900 秒；超限返回 429。配置项 `[auth] login_max_fails /
  login_ip_max_fails / login_window_sec`（`LOGIN_*` 环境变量）。
- 旧版派生稳定令牌默认关闭：仅 `[auth].allow_legacy_token = true`
  （`AUTH_ALLOW_LEGACY_TOKEN=1`）且管理员密码不是默认 `admin123` 时才接受。
- **全网热度代理**：`/api/hot-rank/heat-list` 与 `/api/hot-rank/heat-proxy/*` 已停用并保留 410 墓碑响应，不再列为匿名白名单，也不再装配第三方 HTTP 客户端。

## API 文档与契约

- 签入契约：`docs/api/openapi.yaml`（权威来源，自动生成，不手工编辑）。
- 生成器：`backend/internal/transport/http/docs.go` + `apidocs_contract.go`。
  - 路由、路径参数、tags 从 Echo 实际注册路由提取；
  - `apidocs_contract.go` 提供逐路由权限分类（`x-required-permission`）、写路由请求体模型
    或无请求体声明；未分类路由/未建模写路由会被契约测试拦截；
  - `components` 含 `cookieAuth`（`ffs_session` HttpOnly Cookie）、`bearerAuth`、
    `Envelope`/`ErrorEnvelope` 与请求体 schema；响应按统一信封引用错误模型。
- `GET /api/docs`：Swagger UI（公开，资源经 CDN 加载）。
- `GET /api/openapi.json`：OpenAPI 3.0.3（公开），与签入 YAML 由同一生成器输出。
- 更新/校验：`cd backend && make openapi`；`TestOpenAPIContract`（bootstrap）做完整路由
  装配后的 YAML/JSON 语义比对；`TestWriteRoutePermissionMatrix` 同步校验写路由权限声明与
  实际中间件权限一致。详见 `docs/api/README.md`。

## 日更任务（`bootstrap/wire_daily.go`）

轻量组：`pool`、`pool_catchup`、`market_amount`、`market_amount_backfill`、
`snapshot`、`sector_flow`、`rank_boards`、`track_catchup`、`yesterday_zt`。

重活组：`related_klines`、`market_klines`、`adjust_factors`、`portfolio_refresh`（先结算组合公司行动再生效净值）、`track_refresh`、
`track_purge`、`pick_perf`、`reconcile_orphans`、`kline_year_stat`、`wal_checkpoint`、`health`。
