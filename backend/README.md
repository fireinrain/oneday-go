# oneday-go backend（Go + Echo v5）

「日盈一个点 · 复盘与选股回测系统」的 Go 重构后端。架构与迁移计划见仓库根目录
`AGENTS.md`、`DESIGN.md` 与 `docs/`。

## 技术栈

- Go 1.27，Echo v5（`github.com/labstack/echo/v5`）
- 标准库 `database/sql` + SQLite（纯 Go 驱动，无 cgo）
- 行情数据源：首选 `github.com/injoyai/tdx`（通达信协议）；另有东方财富、腾讯、新浪、
  财联社、中证指数、同花顺官方 hithink、CoinLore、Gate.io 等适配器
- 配置：TOML + 环境变量覆盖
- 日志：标准库 `log/slog`，文件轮转由 `lumberjack` 负责

## 日志

服务默认将结构化日志同时写入 stdout 和 `logs/oneday-go.log`。stdout 适合容器日志采集，
文件用于本机排查和保留最近日志。文件写入与 stdout 写入相互独立：一个输出端报错时仍会尝试另一个输出端。

| 环境变量 | 默认值 | 说明 |
|---|---:|---|
| `LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `LOG_FORMAT` | `json` | `json` 或 `text`，两个输出端使用相同格式 |
| `LOG_FILE` | `logs/oneday-go.log` | 日志文件路径，相对进程工作目录 |
| `LOG_MAX_SIZE_MB` | `1` | 单个日志文件达到该 MiB 大小时触发轮转 |
| `LOG_MAX_FILES` | `3` | 文件总数上限，包含当前文件；允许范围为 2–100 |

例如默认配置保留当前文件和最多两个历史备份。备份文件采用带时间戳的名称；备份数量在发生轮转时由 lumberjack 清理。单条日志记录本身若大于配置阈值，单个文件仍可能超过该阈值。

日志必须放在专用目录中。程序会创建不存在的日志目录并设置为 `0700`，已有目录若对 group/other 开放则会拒绝启动，不会擅自修改用户目录权限。可执行 `chmod 700 logs` 修复默认日志目录权限。日志文件在初始化时设置为 `0600`。

示例：

```bash
LOG_LEVEL=debug
LOG_FORMAT=json
LOG_FILE=logs/oneday-go.log
LOG_MAX_SIZE_MB=1
LOG_MAX_FILES=3
```

日志文件由 Bootstrap 管理生命周期：启动时预检目录和文件写权限；优雅关闭时先停止 HTTP、调度和后台任务，再写入最终退出日志并关闭文件句柄。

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
│   ├── jobs/                # 后台调度任务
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
go test ./...
go test -race ./...
go build ./...

# 真实数据库集成测试（默认跳过，需串行）
PG_TEST_DSN='postgres://...' MYSQL_TEST_DSN='mysql://...' go test -p 1 ./...
```
