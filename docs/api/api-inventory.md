# API 清单（Go 服务现状）

> 最后核对：2026-12-28。逐接口契约以 [`openapi.yaml`](openapi.yaml) 为准；运行时同源输出在
> `GET /api/openapi.json`，Swagger UI 在 `GET /api/docs`。本文件只做模块级索引，不再保留
> Python 原系统的端点计数表（原系统清单见 `docs/migration/analysis/04-routers-features.md`）。

## 模块与权限

| 前缀 | 模块 / 能力 | 认证与权限（`x-required-permission`） |
|---|---|---|
| `/api/health`、`/api/ready` | 存活 / 就绪检查 | 公开 |
| `/api/auth/*` | 登录、登出、当前身份 | 公开（登录态由 Cookie 承载，`/me` 游客返回 guest） |
| `/api/users*` | 用户管理（列表、角色选项、增改删、重置密码） | `user:manage`（仅 `super_admin`） |
| `/api/data/*` | 数据状态、池数据、体检、抓取、日线回补、任务查询/取消 | 读 `data:read`；写 `data:write`；备份与清理北交所 `user:manage` |
| `/api/admin/backfill/*` | 年度回补控制、覆盖率重建、日更补跑、成交额导入 | `data:write` |
| `/api/review/*`、`/api/indices/*`、`/api/live/*`、`/api/us-market/*`、`/api/crypto/*`、`/api/xuanxue/*`、`/api/sentiment/*` | 复盘、指数、盘面动态、美股/加密、玄学、情绪指数 | `data:read` |
| `/api/track/*` | 涨停跟踪池查询与维护 | 读 `data:read`；写 `data:write` |
| `/api/ff/*` | 资金趋势查询、历史导入与抓取 | 读 `data:read`；写 `data:write` |
| `/api/auction/*` | 集合竞价快照、历史、验证与采集 | 读 `data:read`；写 `data:write` |
| `/api/hot-rank/*` | 全网热榜查询与采集 | 读 `data:read`；写 `data:write`；已停用的 `heat-list` / `heat-proxy/*` 保留 410 墓碑且不在公开白名单 |
| `/api/nt/*` | 国家投资（国家队）查询、同步、重算、修复、考古 | 读 `data:read`；写 `data:write` |
| `/api/diary/*` | 复盘日记 CRUD、自动填充、导入导出 | `diary:write` |
| `/api/watchlist/*`、`/api/zengzt/*`、`/api/cb-volume/*` | 自选、分组、曾涨停、可转债放量 | `watchlist:write` |
| `/api/portfolio/*` | 组合模拟（持仓、交易、刷新、公司行动） | `portfolio:write` |
| `/api/game/*` | 盲 K 模拟游戏 | `game:play` |
| `/api/strategies`、`/api/pick*`、`/api/pick-perf/*` | 策略列表、选股、选股表现统计/核对 | `pick:run` |
| `/api/backtest*` | 事件驱动回测 | `pick:run` |
| `/api/wencai/*` | 问财查询、收藏、策略订阅与运行明细 | `pick:run`；收藏/订阅为全局共享数据（个人使用，不按用户隔离） |
| `/api/reports/*` | 每日报告列表、正文、检索 | `reports:read` |
| `/api/stock/:code/kline` | 日 K（支持 `adjust=qfq|hfq|none`） | 需要登录；拥有 `data:write` 时可触发补抓写库 |
| `/api/trading-day`、`/api/trade-calendar` | 交易日判断与日历 | 需要登录，无额外权限点 |
| `/api/docs`、`/api/openapi.json` | Swagger UI 与 OpenAPI JSON | 公开 |

## 权限模型

- 权限点共 9 个：`user:manage`、`data:read`、`data:write`、`pick:run`、`game:play`、
  `portfolio:write`、`watchlist:write`、`diary:write`、`reports:read`。
- `super_admin`：全部权限，包含 `user:manage`（用户管理）。
- `admin`：除 `user:manage` 外与 `super_admin` 相同。
- `viewer`：仅 `data:read`、`reports:read`。
- 前端页面/按钮按权限点隐藏，但最终权限由后端中间件校验；`user:manage` 是超级管理员与
  管理员的唯一权限差别。

## 契约维护

- 契约源文件：`docs/api/openapi.yaml`（自动生成，勿手工编辑）。
- 生成：`cd backend && make openapi`。
- 校验：`cd backend && go test ./internal/bootstrap -run '^TestOpenAPIContract$'`（CI 的
  `go test ./...` 也会执行）。生成器会校验所有 `/api` 路由均在契约中、所有写路由都有显式
  请求体模型或“无请求体”声明、所有路由都有权限声明。
- 新增/修改路由后：在 `backend/internal/transport/http/apidocs_contract.go` 补充权限规则
  与请求体模型/无请求体声明，再更新本文并运行 `make openapi`。
- 当前边界：OpenAPI 已逐接口建模认证方式、权限点、请求体和统一成功/失败信封；查询参数与
  成功响应 `data` 的内部字段尚未逐接口建模，具体字段以实现和前端类型为准。
