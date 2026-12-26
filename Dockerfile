# 全栈镜像：前端构建 → 内嵌进 Go 二进制 → Alpine 运行（内置 nginx + Redis）。
# 构建上下文必须是仓库根目录：docker build -t oneday-go .
# 对外端口 8000（nginx），nginx 反向代理到容器内 8080 的 Go 服务。

# ---------- 前端 ----------
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ---------- 后端（内嵌前端） ----------
FROM golang:1.27-alpine AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=web /src/web/dist ./internal/webdist/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/oneday-go ./cmd/server

# ---------- 运行 ----------
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata redis nginx su-exec \
    && cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime \
    && echo "Asia/Shanghai" > /etc/timezone \
    && adduser -D -H -u 10001 app \
    && mkdir -p /app/data/redis /app/configs /var/log/nginx \
    && chown -R app:app /app
WORKDIR /app
COPY --from=build /out/oneday-go /usr/local/bin/oneday-go
COPY backend/configs ./configs
COPY deploy/nginx.conf /etc/nginx/nginx.conf
COPY deploy/entrypoint.sh /usr/local/bin/entrypoint
RUN chmod +x /usr/local/bin/entrypoint \
    && nginx -t

ENV TZ=Asia/Shanghai \
    STOCK_DATA_DIR=/app/data
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -q -O- http://127.0.0.1:8000/api/health || exit 1
ENTRYPOINT ["/usr/local/bin/entrypoint"]
