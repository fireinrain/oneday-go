# 后端架构

## 目录结构

```
backend/
├── cmd/server/main.go                  # 入口：加载应用、监听信号、运行服务
├── internal/
│   ├── bootstrap/bootstrap.go          # 依赖组装与生命周期
│   ├── config/config.go                # TOML + 环境变量
│   ├── platform/
│   │   ├── database/database.go        # SQLite 连接与 PRAGMA
│   │   ├── cache/cache.go              # Redis 缓存 + 熔断 + single-flight
│   │   ├── tasks/tasks.go              # 进程内任务池（Submit/Get/Wait）
│   │   ├── logger/logger.go            # slog
│   │   └── marketdata/
│   │       ├── marketdata.go          # 小接口：Quote/Kline/Instrument/Closer
│   │       └── tdx/tdx.go              # 通达信实现（首选数据源）
│   ├── store/                         # 共享数据访问（交易日、meta 等）
│   ├── shared/
│   │   ├── apperr/apperr.go            # 应用错误
│   │   ├── dbval/                     # 动态行值转换
│   │   ├── httpx/httpx.go              # 响应信封、错误处理、分页
│   │   ├── marketclock/               # 市场状态
│   │   ├── marketcycle/               # 情绪周期
│   │   ├── numutil/                   # Python 兼容舍入
│   │   └── timeutil/                  # 东八区与日期格式
│   ├── strategy/                      # 策略公共因子、成交假设、负面清单
│   ├── transport/http/
│   │   ├── server.go                  # http.Server 生命周期与优雅关闭
│   │   ├── router.go                  # Echo 组装、中间件顺序、路由注册
│   │   ├── middleware/accesslog.go     # 访问日志
│   │   └── handler/health.go          # /api/health、/api/ready
│   ├── modules/                       # 业务模块
│   │   ├── auth/                      # 登录、会话、权限、用户管理
│   │   ├── backfill/                  # K 线按年回补管理
│   │   ├── backtest/                  # 事件驱动回测引擎
│   │   ├── calendar/                  # 交易日 / 交易日历
│   │   ├── cbvolume/                  # 可转债放量观察池
│   │   ├── dataadmin/                 # 数据管理（状态、池查询）
│   │   ├── diary/                     # 复盘日记（CRUD、导入导出）
│   │   ├── fundflow/                  # 资金趋势（只读端点）
│   │   ├── game/                      # 模拟游戏（盲 K、判断、交易）
│   │   ├── hotrank/                   # 全网热榜（数据库类端点）
│   │   ├── indices/                   # 指数分时 / 日 K
│   │   ├── live/                      # 盘面动态（异动、昨涨停统计）
│   │   ├── portfolio/                 # 组合模拟（交易、净值）
│   │   ├── report/                    # 每日报告归档与检索
│   │   ├── review/                    # 每日复盘（情绪、梯队、板块生态）
│   │   ├── sentiment/                 # 市场情绪指数
│   │   ├── strategy/                  # 策略注册表与日 K 接口
│   │   ├── track/                     # 涨停跟踪（支撑、凯利、只读池）
│   │   ├── watchlist/                 # 自选观察与分组
│   │   ├── xuanxue/                   # 玄学日历
│   │   └── zengzt/                    # 曾涨停观察池
│   └── jobs/                          # 后台任务（待迁移）
├── configs/config.toml
├── migrations/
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

迁移时一个模块必须完成：原行为分析 → DTO/模型 → Repository →
Service → Handler → 路由 → 测试 → 行为对照。

## 中间件顺序

当前（外层 → 内层）：

1. `RequestID`：最先执行，日志与错误响应都带请求 ID。
2. `Recover`：兜住 panic。
3. `AccessLog`：方法、路径、状态、耗时、请求 ID。
4. `CORS`：预检尽早返回。
5. `BodyLimit`：请求体大小限制。

认证/授权在业务路由组上按需添加（`auth.RequirePermission`），
不全局启用；限流、超时按接口风险单独评估。

## 错误模型

- `apperr.Error`：`Status`（HTTP）、`Code`（业务码）、`Message`（对外）、`Err`（内部）。
- Echo 的 `HTTPStatusCoder`（404/405/413 等）统一转成信封。
- 未知错误：记录结构化日志（含请求 ID），对外固定「服务器内部错误」。

## 配置

环境变量 > `configs/config.toml` > 默认值。关键变量：
`FFS_CONFIG`、`SERVER_ADDR`、`STOCK_DATA_DIR`、`STOCK_DATABASE_URL`、
`ADMIN_EMAIL`、`ADMIN_PASSWORD`、`CORS_ALLOW_ORIGINS`、`TDX_ADDR`、
`LOG_LEVEL`、`LOG_FORMAT`。

## 数据库

- 默认沿用原项目 SQLite 文件，保证新旧系统可共库并行。
- Repository 只依赖 `database/sql`，不直接依赖驱动。
- 后续加入迁移执行器与基线 schema（见 known-issues K-007）。
- MySQL / PostgreSQL 方言待评估（K-003）。

## 测试策略

- 单元测试：Service 业务规则、纯函数。
- HTTP 测试：`httptest` + `echo.ServeHTTP` 验证状态码、信封、参数绑定。
- Repository：使用临时 SQLite 文件/内存库。
- 数据源：`marketdata.Provider` 的 Fake 实现，不依赖外网。
- 并发：`go test -race ./...`。
