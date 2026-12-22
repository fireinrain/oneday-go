# 部署与发布

## 形态

单个 Go 二进制 + 内嵌前端，可选容器镜像（内置 Redis）。

## 本地构建

```bash
# 只编译后端（前端为占位页）
cd backend && go build ./cmd/server

# 构建前端并嵌入二进制
cd backend && make web && make build
```

`web/dist` 会被复制到 `backend/internal/webdist/dist` 后再编译；
仓库里只提交占位的 `index.html`，构建产物不入库。

## 运行

```bash
STOCK_DATA_DIR=./data ./bin/server
# 浏览器打开 http://127.0.0.1:8080
```

- 前端由二进制托管：非 `/api` 路径回退 `index.html`。
- 未登录访问任何业务接口返回 401；登录页与 `/api/health`、`/api/auth/me` 例外。
- Redis 可选：不可用时缓存与任务相关能力自动降级。

## 容器镜像

仓库根目录 `Dockerfile`：

- `node:22-alpine` 构建前端 → `golang:1.27-alpine` 编译（前端内嵌）→ `alpine:3.20` 运行；
- 运行镜像安装 **Redis**，由 `deploy/entrypoint.sh` 在容器内启动
  （`127.0.0.1:6379`、128MB、allkeys-lru、不持久化）；
- 非 root 用户 `app`（uid 10001），数据目录 `/app/data`；
- 健康检查 `GET /api/health`。

```bash
docker build -t onedaygo .
docker run -p 8080:8080 -v "$PWD/data:/app/data" onedaygo
```

## GitHub Actions

| 工作流 | 触发 | 作用 |
|---|---|---|
| `ci.yml` | push main / PR | `go vet`、`go test`、前端构建 |
| `release.yml` | tag `v*` / 手动 | 构建 linux/darwin/windows（amd64/arm64）二进制并发布 Release |
| `docker.yml` | push main / tag `v*` / 手动 | 构建并推送 `ghcr.io/fireinrain/onedaygo` |

- 发布 tag 示例：`git tag v1.0.0 && git push origin v1.0.0`。
- 镜像标签：分支名、语义化版本、`latest`（默认分支）。
- 镜像仓库为 GHCR，使用内置 `GITHUB_TOKEN`，无需额外 secret。
