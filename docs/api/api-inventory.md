# API 清单（原系统）

> 端点数量来自 `app/routers/*.py` 的装饰器计数；详细参数与响应以 `api.md`
> 和代码为准。迁移后应在 `docs/api/openapi.yaml` 维护契约。

| 前缀 | 模块 | 端点 | 认证/权限 |
|---|---|---:|---|
| `/api/auth` | auth | 3 | 公开 / 登录态 |
| `/api/review` | review | 5 | `data:read` |
| `/api` | strategy（public_router） | 部分 | 公开只读（日 K 等） |
| `/api` | strategy（router） | 13 合计 | `pick:run` |
| `/api/data` | data | 12 | 读 `data:read` / 写 `data:write` / 备份与清理 `user:manage` |
| `/api/track` | track | 15 | 读 `data:read` / 写 `data:write` |
| `/api/admin/backfill` | backfill_admin | 7 | `data:write` |
| `/api/ff` | fundflow | 10 | 读 `data:read` / 写 `data:write` |
| `/api/indices` | indices | 2 | `data:read` |
| `/api/sentiment` | sentiment | 1 | `data:read` |
| `/api/game` | game | 6 | `game:play` |
| `/api/portfolio` | portfolio | 8 | `portfolio:write` |
| `/api/hot-rank` | hot_rank | 7 | 读 `data:read` / capture `data:write` |
| `/api/live` | live | 7 | `data:read` |
| `/api/nt` | nationaltm | 20 | 读 `data:read` / 写 `data:write` |
| `/api/watchlist` | watchlist | 13 | `watchlist:write` |
| `/api/zengzt` | zengzt | 1 | `watchlist:write` |
| `/api/cb-volume` | cb_volume | 2 | `watchlist:write` |
| `/api/us-market` | usmarket | 1 | `data:read` |
| `/api/crypto` | crypto | 1 | `data:read` |
| `/api/diary` | diary | 10 | `diary:write` |
| `/api/reports` | report | 4 | `reports:read` |
| `/api/auction` | auction | 5 | 读 `data:read` / 写 `data:write` |
| `/api/users` | users | 6 | `user:manage`（super_admin） |
| `/api/xuanxue` | xuanxue | 9 | `data:read` |
| `/api/health` | main | 1 | 公开 |
| `/api/trading-day`、`/api/trade-calendar` | main | 2 | 公开 |

## 权限点

`user:manage`、`data:read`、`data:write`、`pick:run`、`game:play`、
`portfolio:write`、`watchlist:write`、`diary:write`、`reports:read`。

角色：`super_admin`（全部，含 `user:manage` 用户管理）、`admin`（除 `user:manage` 外与 super_admin 相同）、
`viewer`（`data:read`、`reports:read`）。`/api/wencai/favorites*` 与 `/api/wencai/subscriptions*` 属全局共享数据（个人使用，不按 `user_id` 隔离），仅需 `pick:run`。

## 迁移状态

Go 端目前只实现 `/api/health` 与 `/api/ready`；其余端点按功能矩阵逐模块迁移。
