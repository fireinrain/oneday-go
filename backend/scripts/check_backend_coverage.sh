#!/usr/bin/env bash
# 后端最低覆盖率门禁：只针对高风险核心，不追求全仓库覆盖率数字。
#   1) internal/store（含 auth SQL 仓储的跨方言测试）：40%
#   2) 写操作路由所属 handler 包（通过 bootstrap 全路由权限矩阵 + handler 单测）：25%
# 可通过环境变量 STORE_MIN_COVERAGE / WRITE_ROUTE_MIN_COVERAGE 覆盖阈值。
set -euo pipefail
cd "$(dirname "$0")/.."

STORE_MIN="${STORE_MIN_COVERAGE:-40.0}"
WRITE_MIN="${WRITE_ROUTE_MIN_COVERAGE:-25.0}"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "==> store 覆盖率（最低 ${STORE_MIN}%）"
go test ./internal/store -coverprofile="$tmp/store.cov" -count=1 >/dev/null
store_cov="$(go tool cover -func="$tmp/store.cov" | awk '/^total:/ {gsub(/%/, "", $NF); print $NF}')"
awk -v got="$store_cov" -v min="$STORE_MIN" 'BEGIN {
  if (got + 0 < min + 0) {
    printf "FAIL: internal/store 覆盖率 %.1f%% < 最低 %.1f%%\n", got, min
    exit 1
  }
  printf "PASS: internal/store 覆盖率 %.1f%% >= %.1f%%\n", got, min
}'

echo "==> 写操作路由 handler 覆盖率（最低 ${WRITE_MIN}%）"
write_pkgs=(
  ./internal/transport/http/handlers/auth
  ./internal/transport/http/handlers/backfill
  ./internal/transport/http/handlers/backtest
  ./internal/transport/http/handlers/dataadmin
  ./internal/transport/http/handlers/diary
  ./internal/transport/http/handlers/fundflow
  ./internal/transport/http/handlers/game
  ./internal/transport/http/handlers/hotrank
  ./internal/transport/http/handlers/auction
  ./internal/transport/http/handlers/nationaltm
  ./internal/transport/http/handlers/portfolio
  ./internal/transport/http/handlers/strategy
  ./internal/transport/http/handlers/track
  ./internal/transport/http/handlers/watchlist
  ./internal/transport/http/handlers/wencai
  ./internal/transport/http/handlers/cbvolume
)
coverpkg="$(IFS=,; echo "${write_pkgs[*]}")"
if ! go test ./internal/bootstrap ./internal/transport/http/handlers/... \
  -coverpkg="$coverpkg" -coverprofile="$tmp/write_routes.cov" -count=1 \
  >"$tmp/write_routes.log" 2>&1; then
  cat "$tmp/write_routes.log"
  exit 1
fi
write_cov="$(go tool cover -func="$tmp/write_routes.cov" | awk '/^total:/ {gsub(/%/, "", $NF); print $NF}')"
awk -v got="$write_cov" -v min="$WRITE_MIN" 'BEGIN {
  if (got + 0 < min + 0) {
    printf "FAIL: 写操作路由 handlers 覆盖率 %.1f%% < 最低 %.1f%%\n", got, min
    exit 1
  }
  printf "PASS: 写操作路由 handlers 覆盖率 %.1f%% >= %.1f%%\n", got, min
}'
