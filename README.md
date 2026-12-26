# 日盈一个点 · oneday-go

A 股复盘与选股回测系统。本项目是把既有 Python 系统逐步重构为 **Go + Echo v5** 后端、
并保留原 **Vue 3 + TypeScript** 前端的一次迁移。

- 事实来源：原 Python 项目（业务规则、数据库语义、接口契约）
- 目标：前后端分离、单二进制可部署、可测试、可长期维护
- 迁移状态：见 [`docs/migration/feature-matrix.md`](docs/migration/feature-matrix.md) 与
  [`docs/migration/progress.md`](docs/migration/progress.md)

## 功能

| 领域 | 内容 |
|---|---|
| 每日复盘 | 涨停/炸板/跌停、封板率、连板梯队、晋级率、情绪周期、板块生态 |
| 指数行情 | 上证/深成/创业板/科创 50 分时与日 K |
| 资金趋势 | 板块资金流、实时资金流、创业板权重榜、成交额榜、历史排行 |
| 全网热榜 | 同花顺 / 东方财富 / 淘股吧，快照回溯与名次演化 |
| 自选观察 | 实时行情、区间涨幅与均线、分组；曾涨停、可转债、集合竞价、美股、加密 |
| 盘面动态 | 财联社电报、东财盘口异动、昨日涨停表现 |
| 策略选股 | 9 套战法（涨停情绪、收盘 5%、龙空龙、缩量回调、趋势共振、玄学五行、资金接力、MA20 突破、炸板低吸） |
| 选股统计 / 回测 | T+1 四种买卖组合收益、事件驱动回测、净值与回撤 |
| 涨停跟踪 | 缩量回调状态机、支撑位、凯利仓位、入场/退出、废票清理 |
| 模拟游戏 | 盲 K 训练：纯判断 / 模拟交易，日线 / 分时，随机或指定标的 |
| 组合模拟 | 持仓、买卖、费用、净值曲线、最大回撤 |
| 复盘日记 / 每日报告 | 日记 CRUD 与导入导出；Markdown 报告归档、检索、缺报提示 |
| 玄学预测 | 干支、建除、纳音、旬空、五行盘局、历史回测、候选与结算 |
| 国家投资 | 十大股东、成本估算、置信等级、持仓透视、分析与同步任务 |
| 数据管理 | 状态、池数据、体检、三池抓取、日线补全、数据库备份下载 |
| 用户与权限 | 三种内置角色、9 个权限点、会话式登录 |

## 技术栈

| 层 | 选择 |
|---|---|
| 后端语言 | Go 1.27 |
| Web 框架 | Echo v5（`github.com/labstack/echo/v5`） |
| 数据库 | SQLite（默认，纯 Go 驱动）；`database/sql` |
| 缓存/任务 | Redis（可选）、进程内任务池 |
| 行情数据 | 通达信 tdx、东方财富、腾讯、新浪、财联社、中证指数、同花顺官方 hithink、CoinLore、Gate.io |
| 前端 | Vue 3 + TypeScript + Vite + Vue Router |
| 部署 | 单二进制（内嵌前端）/ Docker（Alpine + 内置 Redis） |

## 目录结构

```
oneday-go/
├── backend/                 # Go 后端（Go module）
│   ├── cmd/server/          # 入口
│   ├── internal/
│   │   ├── bootstrap/       # 依赖组装与生命周期
│   │   ├── config/          # TOML + 环境变量
│   │   ├── modules/         # 业务模块（每域一包）
│   │   ├── platform/        # 数据库、缓存、任务、行情数据源、日志
│   │   ├── shared/          # 跨模块工具（错误、信封、时间、数值…）
│   │   ├── store/           # 共享数据访问
│   │   ├── strategy/        # 策略公共因子、成交假设、负面清单
│   │   ├── transport/http/  # Echo 服务、路由、中间件、SPA 托管
│   │   └── webdist/         # 内嵌前端产物
│   ├── configs/config.toml
│   ├── migrations/          # 按版本执行的 SQL 迁移
│   ├── Makefile
│   └── go.mod
├── web/                     # 前端（Vue 3 + TS + Vite）
├── deploy/entrypoint.sh     # 容器入口（启动内置 Redis 后启动服务）
├── docs/                    # 架构、API、迁移文档
├── Dockerfile               # 全栈镜像
├── AGENTS.md                # 项目级 Agent 工作规范
└── DESIGN.md                # 重构提示词手册
```

## 快速开始

前置：Go 1.27+；前端需要 Node 22+；容器需要 Docker。

### 后端（开发）

```bash
cd backend
cp .env.example .env          # 可选
go run ./cmd/server          # 默认 :8080
```

- 首次启动会自动建库、执行迁移，并用 `[admin]` 配置创建内置超级管理员
  （默认 `admin@admin.com` / `admin123`，生产务必用环境变量覆盖）。
- 数据默认在 `backend/data/`。
- 健康检查：`GET /api/health`、`GET /api/ready`。

### 前端（开发）

```bash
cd web
npm ci
npm run dev                  # http://localhost:5173
```

Vite 把 `/api` 代理到 `http://127.0.0.1:8000`，因此联调时后端请监听 8000：

```bash
cd backend && SERVER_ADDR=:8000 go run ./cmd/server
```

### 单二进制（前端内嵌）

```bash
cd backend
make web                     # 构建 web/ 并复制到 internal/webdist/dist
make build                   # bin/server
./bin/server                 # http://127.0.0.1:8080
```

未构建前端时仓库里的占位 `index.html` 仍可编译。

### Docker（Alpine + 内置 Redis）

```bash
docker build -t oneday-go .
docker run --rm -p 8080:8080 -v oneday-go-data:/app/data oneday-go
```

镜像内由 `deploy/entrypoint.sh` 启动 Redis（127.0.0.1:6379、128MB、allkeys-lru、不持久化），
再启动 Go 服务。详见 [`docs/architecture/deployment.md`](docs/architecture/deployment.md)。

## 配置

来源优先级：**环境变量 > `configs/config.toml` > 代码默认值**。

| 配置项 | 环境变量 | 默认 |
|---|---|---|
| `server.addr` | `SERVER_ADDR` | `:8080` |
| `data.dir` | `STOCK_DATA_DIR` | `data` |
| `database.url` | `STOCK_DATABASE_URL` | 空（`<data>/stock.db`） |
| `admin.email` / `admin.password` | `ADMIN_EMAIL` / `ADMIN_PASSWORD` | `admin@admin.com` / `admin123` |
| `network.fetch_retry` / `fetch_timeout` | `STOCK_FETCH_RETRY` | `2` / `20s` |
| `cors.allow_origins` | `CORS_ALLOW_ORIGINS` | 空（不启用跨域；前端同源托管时无需配置） |
| `cache.enabled` / `addr` / `db` / `password` | `CACHE_ENABLED` / `REDIS_ADDR` / `REDIS_DB` / `REDIS_PASSWORD` | `true` / `127.0.0.1:6379` / `0` |
| `cache.loader_timeout_sec` | `CACHE_LOADER_TIMEOUT_SEC` | `120` |
| `tasks.workers` / `queue_size` / `task_timeout_sec` / `result_ttl_sec` / `max_retained_tasks` | `TASKS_WORKERS` / `TASKS_QUEUE_SIZE` / `TASKS_TIMEOUT_SEC` / `TASKS_RESULT_TTL_SEC` / `TASKS_MAX_RETAINED` | `4` / `64` / `7200` / `7200` / `1000` |
| `scheduler.enabled` / `job_timeout_sec` | `SCHEDULER_ENABLED` | `true` / `3600` |
| `reports.dir` | `STOCK_REPORT_DIR` | 自动探测 |
| `reports.github_*` | `GITHUB_REPO` / `GITHUB_BRANCH` / `GITHUB_TOKEN` | `fireinrain/fight-for-stock` / `master` |
| 通达信服务器 | `TDX_ADDR` | 自动选择 |
| 日志级别/格式 | `LOG_LEVEL` / `LOG_FORMAT` | `info` / `json` |
| 日志文件 | `LOG_FILE_ENABLED` / `LOG_DIR` / `LOG_MAX_SIZE_MB` / `LOG_MAX_BACKUPS` | `true` / `<data>/logs` / `2` / `2` |
| 配置文件路径 | `FFS_CONFIG` | `configs/config.toml` |

## 认证与权限

- 全站默认要求登录：`/api/*` 除 `/api/health`、`/api/ready`、`/api/auth/*` 外都需鉴权；
  前端未登录时进入 `/login`。
- 角色：`super_admin`、`admin`、`viewer`；权限点：`user:manage`、`data:read`、`data:write`、
  `pick:run`、`game:play`、`portfolio:write`、`watchlist:write`、`diary:write`、`reports:read`。
- 密码 PBKDF2-SHA256（20 万轮，兼容原系统哈希）；会话 token 只存 SHA-256，7 天过期。

## API

- 统一信封：`{"code": 0, "message": "ok", "data": ...}`；分页为
  `{"items": [...], "pagination": {page, page_size, total, pages}}`。
- 统一响应信封：`{"code": 0, "message": "ok", "data": ...}`
- 规范：[`docs/api/response-standard.md`](docs/api/response-standard.md)
- 端点清单：[`docs/api/api-inventory.md`](docs/api/api-inventory.md)
- 架构与装配：[`docs/architecture/backend.md`](docs/architecture/backend.md)

## 数据来源

每一项数据来自哪个外部接口或表，统一记录在
[`docs/migration/data-lineage.md`](docs/migration/data-lineage.md)。

## 测试与质量门禁

```bash
cd backend
gofmt -l .
go vet ./...
go test ./...
go test -race ./...          # 涉及并发时

cd ../web
npm run build                # vue-tsc --noEmit + vite build
```

当前：`go test ./...` 56 个测试包全部通过。

## CI/CD

| 工作流 | 触发 | 作用 |
|---|---|---|
| `ci.yml` | push main / PR | 后端 vet/test + 前端构建 |
| `release.yml` | tag `v*` / 手动 | 前端产物 + 5 个平台二进制 + GitHub Release |
| `docker.yml` | push main / tag / 手动 | 推送 `ghcr.io/fireinrain/oneday-go` |

## 文档索引

见 [`docs/README.md`](docs/README.md)。

## 开发约定

提交前请阅读 [`AGENTS.md`](AGENTS.md)：一次迁移一个可验证的业务闭环、
不擅自改数据语义、不删除原功能、测试与文档同步维护。
