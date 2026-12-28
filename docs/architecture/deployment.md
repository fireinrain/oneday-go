# 部署与发布

## 形态

单个 Go 二进制 + 内嵌前端，可选容器镜像（内置 Redis）。

应用内 Cron、任务池、登录限流均为进程内状态，SQLite 为单写者；当前按**单实例**部署设计，不支持直接多副本水平扩展（见 K-013）。

## 本地构建

```bash
# 只编译后端（前端为占位页）
cd backend && go build ./cmd/server

# 构建前端并嵌入二进制
cd backend && make web && make build
```

`web/dist` 会被复制到 `backend/internal/webdist/dist` 后再编译；
静态资源由 Go 二进制内嵌并**启动时预读**：`assets/*` 返回 `Cache-Control: public, max-age=31536000, immutable` + 内容 ETag，`index.html` 返回 `Cache-Control: no-cache` + ETag，支持 `If-None-Match` 304；缺失的 `/assets/*` 或带扩展名资源直接 404（不回退 SPA），仅无扩展名的前端路由回退 `index.html`。Go 直连时对 >=1KB 的文本类资源按 `Accept-Encoding: gzip` 预压缩返回（`Vary: Accept-Encoding`，区分编码 ETag）；Nginx 亦已开启 gzip。
仓库里只提交占位的 `index.html`，构建产物不入库。

## 运行

```bash
STOCK_DATA_DIR=./data ./bin/server
# 浏览器打开 http://127.0.0.1:8080
```

- 前端由二进制托管：非 `/api` 路径回退 `index.html`。
- 未登录访问业务接口返回 401；仅 `/api/health`、`/api/ready`、`/api/docs`、`/api/openapi.json`、`/api/auth/{login,logout,me}` 与登录页等静态资源公开。
- Redis 可选：不可用时缓存与任务相关能力自动降级。
- 登录态使用 HttpOnly Cookie（`ffs_session`）+ Origin/Referer CSRF 校验；HTTPS 部署时自动带 `Secure`（可配 `cookie_secure`）。
- 反向代理部署（如 Cloudflare / 宿主机 Nginx 终止 TLS 后再转到容器 8000 端口）必须向后端传递浏览器侧协议：`deploy/nginx.conf` 会优先透传外层 `X-Forwarded-Proto`，应用也识别 Cloudflare 的 `CF-Visitor`；若外层代理无法透传，可将公网来源显式配置到 `CORS_ALLOW_ORIGINS`（如 `https://oneday2.furina.in`）作为 CSRF 白名单兜底。否则 HTTPS 页面上的 Cookie 写请求会被同源校验误判为 403。

## 容器镜像

仓库根目录 `Dockerfile`：

- `node:22-alpine` 构建前端 → `golang:1.27-alpine` 编译（前端内嵌）→ `alpine:3.20` 运行；
- 运行镜像安装 **Redis**，由 `deploy/entrypoint.sh` 在容器内启动
  （`127.0.0.1:6379`、128MB、allkeys-lru、不持久化）；
- 非 root 用户 `app`（uid 10001），数据目录 `/app/data`；
- 健康检查 `GET /api/health`。

```bash
docker build -t oneday-go .
docker run -p 8080:8080 -v "$PWD/data:/app/data" oneday-go
```

## 数据卷与共享数据库（K-019）

- **单实例正常部署**：一个服务进程独占 `/app/data`（建议用 Docker named volume）。
  SQLite 使用 WAL 模式，同进程内的并发读写没有问题。
- **新旧系统并行（共享同一库）时**：
  - 两个进程必须在**同一挂载命名空间**里，例如都运行在容器内、共享同一个 volume；
  - **不要**让一端跑在宿主机、另一端跑在容器里，却通过 Docker Desktop 的 bind mount
    访问同一个 `stock.db`。Docker Desktop 的 bind mount 不共享 POSIX 文件锁，
    SQLite 会报 `file is not a database (26)`，且容器内进程可能继续持有已删除的 WAL 文件，
    表现为「宿主机看是新的、API 返回旧的」。
- 做不到同命名空间时，**各用独立副本**，不要双写同一库。
- 备份 SQLite 时连同 `-wal` / `-shm` 一起处理，或直接使用 `/api/data/backup` 生成的快照。
- 使用 PostgreSQL / MySQL 时，`/api/data/backup` 会改为逻辑导出：
  zip 内包含 `data.sql`（逐表 INSERT）、`schema_*.sql`（该方言迁移脚本）与 `manifest.json`，
  恢复到空库的顺序为：建库 → 执行 schema → 执行 data.sql。也可用 `pg_dump` / `mysqldump` 做物理备份。

## GitHub Actions

| 工作流 | 触发 | 作用 |
|---|---|---|
| `ci.yml` | push main / PR | 后端 `go vet`、`go test`、`go test -race`、覆盖率门禁（store ≥40%、写路由 handler ≥25%）；前端 Vitest 与构建 |
| `db-matrix.yml` | push main / PR / 手动 | SQLite 全量测试 + PostgreSQL 16 / MySQL 8 数据库层与关键 store/auth 集成测试（`-p 1`） |
| `release.yml` | tag `v*` / 手动 | 前端产物 + linux/darwin/windows（amd64/arm64）二进制并发布 Release |
| `docker.yml` | tag `v*` / 手动 | 构建并推送 `ghcr.io/fireinrain/oneday-go` 等镜像 |

- 发布 tag 示例：`git tag v1.0.0 && git push origin v1.0.0`。
- 镜像标签：分支名、语义化版本、`latest`（默认分支）。
- 镜像仓库为 GHCR，使用内置 `GITHUB_TOKEN`，无需额外 secret。
