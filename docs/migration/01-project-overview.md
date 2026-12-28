# 项目总览（原 Python 系统）

> **历史分析快照（2026-12-21，仅描述原 Python 系统）**：用于迁移对照，不代表 Go 端当前状态；
> 迁移后现状见 [`status.md`](status.md) 与 [`feature-matrix.md`](feature-matrix.md)。


> 来源：`/Users/sunrise/CodeGround/WebstormProjects/fight-for-stock`
> 分析日期：2026-12-21
> 状态：结构性盘点完成，业务规则逐模块分析中。

## 1. 项目定位

「日盈一个点 · 复盘与选股回测系统」是一个 A 股量化复盘与选股工具，核心能力：

- 每日复盘：赚钱效应、连板梯队、情绪周期、板块生态、涨跌停池明细
- 资金趋势：板块/概念/个股主力净流入
- 全网热榜：同花顺 / 东方财富 / 淘股吧
- 自选观察：实时行情、13 类预警、曾涨停、可转债、集合竞价、美股、加密
- 盘面动态：东财异动、财联社电报、同花顺异动与人气榜
- 策略选股与选股回测（9 套策略）
- 涨停跟踪、模拟游戏、组合模拟、复盘日记、每日报告
- 玄学预测（干支/建除/五行）

## 2. 技术栈

| 层 | 原实现 |
|---|---|
| Web 框架 | FastAPI + Uvicorn |
| ORM / 数据访问 | SQLAlchemy 2.x Core（`text()` + Table 定义） |
| 数据库 | 默认 SQLite；通过 `STOCK_DATABASE_URL` 支持 MySQL / PostgreSQL |
| 缓存 | Redis（可选，带熔断降级） |
| 定时任务 | Python 线程 + 自研调度（`app/scheduler.py`，7 组调度器） |
| 行情数据 | akshare、同花顺 thsdk、腾讯行情、东方财富、淘股吧 |
| 前端 | Vue 3 + TypeScript + Vite（`web/vite-app`） |
| 部署 | Docker + nginx + uvicorn + Redis |
| 测试 | pytest（`backend/tests`） |

## 3. 规模

| 指标 | 数值 |
|---|---|
| Python 后端代码 | 约 28,700 行（`backend/app`） |
| API 路由文件 | 24 个（不含 `__init__.py`） |
| API 端点（装饰器计数） | 约 150 个 |
| 数据表 | 47+ 张（`app/data/tables.py`，503 个列定义） |
| 策略实现 | 9 套（`app/strategy/registry.py`） |
| 调度器 | 7 组（日更、热榜、代理、回补、国家投资同步、竞价、可转债重扫） |

## 4. 运行时结构

```
浏览器 → nginx:8000 ─┬─ /api/*    → uvicorn:8080（FastAPI + Redis 缓存）
                     ├─ /assets/* → 静态资源
                     └─ /*        → index.html（SPA 兜底）
```

## 5. 关键约定

- 统一响应信封：`{"code": 0, "message": "ok", "data": ...}`；分页数据为
  `{"items": [...], "pagination": {page, page_size, total, pages}}`。
- 认证：`Authorization: Bearer <token>`；游客可访问公开路由，管理员按权限点
  （`data:read`、`pick:run` 等）门禁；内置角色 `super_admin` / `admin` / `viewer`。
- 时区：业务时间统一东八区（`Asia/Shanghai`），启动时校验容器时区。
- 配置优先级：环境变量 > `backend/config.toml` > 默认值。

## 6. 迁移结论（初步）

- 业务面广、模块多，必须逐模块迁移并维护功能矩阵，不能一次性重写。
- 数据层以 SQLite 为默认，Go 端可继续使用同一数据库文件，便于新旧系统并行。
- 大量外部数据源是迁移的主要不确定项，Go 端优先使用 `injoyai/tdx`，
  其他源按需兜底。
- 前端当前为 TypeScript，新项目按 `AGENTS.md` 要求使用 JavaScript。