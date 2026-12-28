# oneday-go backend（Go + Echo v5）

「日盈一个点 · 复盘与选股回测系统」的 Go 重构后端。架构与迁移计划见仓库根目录
`AGENTS.md`、`DESIGN.md` 与 `docs/`。

## 技术栈

- Go 1.27，Echo v5（`github.com/labstack/echo/v5`）
- 标准库 `database/sql` + 方言层：SQLite（默认，纯 Go 驱动，无 cgo）/ PostgreSQL / MySQL
- 三套迁移脚本（`migrations/`、`migrations/postgres/`、`migrations/mysql/`）与 `cmd/migrate-db` 数据迁移工具
- 行情数据源：首选 `github.com/injoyai/tdx`（通达信协议）；另有东方财富、腾讯、新浪、
  财联社、中证指数、同花顺官方 hithink、CoinLore、Gate.io 等适配器
- 配置：TOML + 环境变量覆盖
- 日志：`log/slog` 结构化日志

## 单二进制（前端内嵌）

前端构建产物通过 `//go:embed` 打进二进制（`internal/webdist`）：

```bash
make web     # 构建 web/ 并复制到 internal/webdist/dist
make build   # 产出 bin/server
./bin/server # 访问 http://127.0.0.1:8080
```

仓库里的 `internal/webdist/dist/index.html` 只是占位页，保证未构建前端时也能编译。
全栈容器镜像（内置 Redis）见根目录 `Dockerfile` 与 `docs/architecture/deployment.md`。

## 快速开始

```bash
cp .env.example .env          # 按需修改；不要提交真实密钥
make run                     # 或 go run ./cmd/server
```

默认监听 `:8080`：

```bash
curl http://127.0.0.1:8080/api/health
curl http://127.0.0.1:8080/api/ready
```

## 目录结构

```
backend/
├── cmd/
│   ├── server/              # 入口
│   └── migrate-db/          # SQLite → PostgreSQL/MySQL 数据迁移
├── internal/
│   ├── bootstrap/           # 依赖组装与生命周期
│   ├── config/              # 配置加载
│   ├── platform/            # 基础设施适配（database / cache / tasks / logger / marketdata）
│   ├── shared/              # 跨模块共享类型（apperr / httpx / timeutil ...）
│   ├── strategy/            # 策略公共因子与成交假设
│   ├── jobs/                # 后台调度任务（当前 8 个 Cron Job）
│   ├── transport/http/      # Echo 服务、路由、中间件、通用 handler
│   └── modules/             # 业务模块（按领域一个目录）
├── configs/config.toml
└── migrations/              # 数据库迁移脚本
```

业务模块统一遵循以下结构（详见 `docs/architecture/backend.md`）：

```
modules/<domain>/
├── model.go        # 领域模型
├── dto.go          # 请求/响应结构
├── repository.go   # 持久化接口与实现
├── service.go      # 业务规则
├── handler.go      # Echo HTTP 处理器
├── routes.go       # 路由注册
└── service_test.go
```

## 质量门禁

```bash
gofmt -w .
go vet ./...
go test ./...                # 含 OpenAPI 契约与写路由权限矩阵测试
go test -race ./...
go build ./...
bash scripts/check_backend_coverage.sh   # store >= 40%，写路由 handler >= 25%

# 重新生成/校验 API 契约
make openapi                # 同步 docs/api/openapi.yaml

# 真实数据库集成测试（默认跳过；同库多包必须串行）
PG_TEST_DSN='postgres://...' MYSQL_TEST_DSN='mysql://...' \
  go test -p 1 ./internal/platform/database ./internal/store
```
