#!/bin/sh
set -e

DATA_DIR="${STOCK_DATA_DIR:-/app/data}"
APP_USER="app:app"

# ---------- 启动自检：数据目录可写性 ----------
# bind mount 到宿主的目录可能因 uid 不匹配导致后端无法写 SQLite，
# 用后端真实运行身份（app 用户）探测，失败只警告不阻断。
mkdir -p "$DATA_DIR/redis"
# 新建的目录属主是 root（entrypoint 以 root 启动）；交给后端用户，
# 使未挂载卷的首启场景也能写。bind mount 场景下 chown 失败属正常，忽略即可。
chown -R app:app "$DATA_DIR" 2>/dev/null || true

if su-exec "$APP_USER" sh -c 'test -w "$1" && touch "$1/.write_probe" && rm -f "$1/.write_probe"' _ "$DATA_DIR"; then
  echo "[entrypoint] data dir writable: $DATA_DIR"
else
  echo "[entrypoint] WARNING: data dir NOT writable by $APP_USER -> $DATA_DIR" >&2
  echo "[entrypoint] WARNING: SQLite writes will fail (readonly database)." >&2
  echo "[entrypoint] WARNING: fix on host: chmod -R a+rw <host dir>  OR add 'group_add:' with the host gid." >&2
fi

# ---------- 内置 Redis ----------
# 仅本容器使用，128MB + LRU 淘汰，不持久化。
# 端口/地址与后端 config.toml 默认值一致（127.0.0.1:6379）。
redis-server --daemonize yes --bind 127.0.0.1 --port 6379 \
  --dir "$DATA_DIR/redis" --dbfilename dump.rdb \
  --save "" --appendonly no \
  --maxmemory 128mb --maxmemory-policy allkeys-lru

# 等 Redis 就绪（失败也继续：后端有熔断降级）。
i=0
while [ "$i" -lt 20 ]; do
  if redis-cli ping >/dev/null 2>&1; then break; fi
  i=$((i + 1))
  sleep 0.2
done

# nginx 监听 8000，反向代理到 127.0.0.1:8080 的 Go 服务。
# nginx 需要 root（写 /var/run/nginx.pid），后端以 app 用户降权运行。
nginx -g "daemon off;" &
nginx_pid=$!

# Go 服务以非 root 用户运行，端口由 SERVER_ADDR 指定为 8080。
exec su-exec "$APP_USER" /usr/local/bin/oneday-go
