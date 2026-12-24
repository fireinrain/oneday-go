#!/bin/sh
set -e

# 内置 Redis：仅本容器使用，128MB + LRU 淘汰，不持久化（与原部署一致）。
# 端口/地址与后端 config.toml 默认值一致（127.0.0.1:6379）。
redis-server --daemonize yes --bind 127.0.0.1 --port 6379 \
  --dir /app/data/redis --dbfilename dump.rdb \
  --save "" --appendonly no \
  --maxmemory 128mb --maxmemory-policy allkeys-lru

# 等 Redis 就绪（失败也继续：后端有熔断降级）。
i=0
while [ "$i" -lt 20 ]; do
  if redis-cli ping >/dev/null 2>&1; then break; fi
  i=$((i + 1))
  sleep 0.2
done

exec /usr/local/bin/oneday-go
