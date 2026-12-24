# 后端架构

> 本文描述**当前**的 Go 后端结构。历史设计过程见 `docs/migration/`。

## 目录结构

```
backend/
├── cmd/
│   ├── server/main.go                  # 入口：加载应用、监听信号、运行服务
│   └── migrate-db/main.go              # SQLite → PostgreSQL/MySQL 数据迁移工具
├── internal/
│   ├── bootstrap/bootstrap.go          # 依赖组装与生命周期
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
│   └── modules/                        # 业务模块（按领域一包）
│       ├── auction/  auth/  backfill/  backtest/  calendar/  cbvolume/
│       ├── crypto/  dataadmin/  diary/  fundflow/  game/  hotrank/
│       ├── indices/  live/  marketamount/  nationaltm/  portfolio/
│       ├── report/  review/  sentiment/  strategy/  track/  usmarket/
│       └── watchlist/  xuanxue/  zengzt/
├── configs/config.toml
├── migrations/                         # 基线 + 方言迁移脚本
├── Dockerfile
├── Makefile
└── go.mod
```

## 业务模块模板

每个领域一个目录，避免「万能 Service」：

```
modules/<domain>/
├── model.go        # 领域实体（与数据库行解耦）
├── dto.go          # 请求/响应结构（API 契约）
├── repository.go   # 持久化接口 + SQL 实现
├── service.go      # 业务规则、事务编排
├── handler.go      # Echo Handler：绑定 → 校验 → 调 Service → 响应
├── routes.go       # Register(g *echo.Group, deps)
└── service_test.go
```

并非每个模块都需要全部文件：只在存在替换、隔离或测试需求时才定义接口。
迁移时一个模块必须完成：原行为分析 → DTO/模型 → Repository →
Service → Handler → 路由 → 测试 → 行为对照。

## 中间件顺序

当前（外层 → 内层，见 `transport/http/router.go`）：

1. `RequestID`：最先执行，日志与错误响应都带请求 ID。
2. `Recover`：兜住 panic。
3. `AccessLog`：方法、路径、状态、耗时、请求 ID。
4. `CORS`：仅在配置了 `cors.allow_origins` 时启用（不带凭证），预检尽早返回。
5. `BodyLimit`：请求体大小限制。
6. `RequireUser`：全站登录门禁，白名单为健康检查、就绪检查与 `/api/auth/*`。

认证/授权在业务路由组上按需添加（`auth.RequirePermission`）；
限流、超时按接口风险单独评估。

## 错误模型

- `apperr.Error`：`Status`（HTTP）、`Code`（业务码）、`Message`（对外）、`Err`（内部）。
- Echo 的 `HTTPStatusCoder`（404/405/413 等）统一转成信封。
- 未知错误：记录结构化日志（含请求 ID），对外固定「服务器内部错误」。

## 配置

环境变量 > `configs/config.toml` > 默认值。关键变量：
`FFS_CONFIG`、`SERVER_ADDR`、`STOCK_DATA_DIR`、`STOCK_DATABASE_URL`、
`ADMIN_EMAIL`、`ADMIN_PASSWORD`、`CORS_ALLOW_ORIGINS`、`TDX_ADDR`、
`HITHINK_API_KEY`、`LOG_LEVEL`、`LOG_FORMAT`。

## 数据库

- 默认沿用原项目 SQLite 文件，保证新旧系统可共库并行；也支持
  PostgreSQL / MySQL（方言层见 `database-dialects.md`）。
- Repository 只依赖 `database/sql`，不直接依赖驱动。
- 迁移由 `platform/database` 执行器按文件顺序应用（`migrations/`）。
- 备份：SQLite 为物理快照，PG/MySQL 为逻辑导出（`data.sql` + 方言 schema + manifest）。

## 测试策略

- 单元测试：Service 业务规则、纯函数。
- HTTP 测试：`httptest` + `echo.ServeHTTP` 验证状态码、信封、参数绑定。
- Repository：使用临时 SQLite 文件/内存库。
- 数据源：Fake 实现或 `httptest` 服务器，不依赖外网。
- 集成测试：`PG_TEST_DSN` / `MYSQL_TEST_DSN` 开启，需 `-p 1` 串行。
- 并发：`go test -race ./...`。
