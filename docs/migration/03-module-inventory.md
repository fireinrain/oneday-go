# 模块清单（原 Python 后端）

> **历史分析快照（2026-12-21，仅描述原 Python 系统）**：用于迁移对照，不代表 Go 端当前状态；
> 迁移后现状见 [`status.md`](status.md) 与 [`feature-matrix.md`](feature-matrix.md)。


> 路由前缀与端点数量来自 `app/routers/*.py` 的装饰器盘点；括号内为端点数量。
> 状态：结构性盘点完成，业务细节待逐模块分析。

## HTTP 路由模块

| 模块 | 文件 | 端点 | 权限点 | 主要职责 |
|---|---|---:|---|---|
| auth | `routers/auth.py` | 3 | 公开 / 登录态 | 登录、当前用户、权限解析 |
| review | `routers/review.py` | 5 | 公开 | 每日复盘概览、涨停情绪、板块生态 |
| strategy | `routers/strategy.py` | 13 | 公开只读 + `pick:run` | 策略选股、回测、历史、日 K |
| data | `routers/data.py` | 12 | `data:read` | 数据状态、抓取、回补、体检、备份 |
| track | `routers/track.py` | 15 | `data:write` | 涨停缩量回调跟踪池 |
| backfill_admin | `routers/backfill_admin.py` | 7 | `data:write` | 按年回补、任务状态 |
| fundflow | `routers/fundflow.py` | 10 | 公开 | 板块/概念/个股资金流 |
| indices | `routers/indices.py` | 2 | 公开 | 指数行情 |
| sentiment | `routers/sentiment.py` | 1 | 公开 | 市场情绪指数 |
| game | `routers/game.py` | 6 | `game:play` | 盲 K 训练与模拟交易 |
| portfolio | `routers/portfolio.py` | 8 | `portfolio:write` | 组合、持仓、净值 |
| hot_rank | `routers/hot_rank.py` | 7 | 公开 | 三平台热榜与趋势 |
| live | `routers/live.py` | 7 | 公开 | 实时异动、电报、人气榜 |
| nationaltm | `routers/nationaltm.py` | 20 | 公开（视配置） | 国家投资：股票、股东、行情、持仓分析 |
| watchlist | `routers/watchlist.py` | 13 | `watchlist:write` | 自选、分组、行情、预警数据 |
| zengzt | `routers/zengzt.py` | 1 | `watchlist:write` | 曾涨停观察池 |
| cb_volume | `routers/cb_volume.py` | 2 | `watchlist:write` | 可转债放量池 |
| usmarket | `routers/usmarket.py` | 1 | `watchlist:write` | 美股观察 |
| crypto | `routers/crypto.py` | 1 | `watchlist:write` | 加密观察 |
| diary | `routers/diary.py` | 10 | `diary:write` | 复盘日记与盈亏曲线 |
| report | `routers/report.py` | 4 | `reports:read` | 每日报告检索与归档 |
| auction | `routers/auction.py` | 5 | `data:read` / `data:write` | 集合竞价快照 |
| users | `routers/users.py` | 6 | `user:manage` | 用户与角色管理 |
| xuanxue | `routers/xuanxue.py` | 9 | 公开 | 玄学预测、日历、五行 |

## 非 HTTP 子系统

| 子系统 | 位置 | 说明 |
|---|---|---|
| 数据访问 | `app/data/db.py`, `store.py`, `tables.py` | SQLAlchemy Core，47+ 表，SQLite/MySQL/PG |
| 行情抓取 | `app/data/fetcher.py`, `thsdsource.py`, `rank_fetcher.py`, `cb_fetcher.py`, `market_live.py` | akshare / 同花顺 / 腾讯 / 东财 |
| 集合竞价 | `app/auction.py`, `auction_logic.py` | 9:26 全市场快照与评分 |
| 资金流 | `app/fundflow.py` | 多板块分页抓取、熔断、缓存降级 |
| 策略 | `app/strategy/*.py` | 9 套策略 + 注册表 |
| 回测 | `app/backtest/engine.py` | T 日信号、T+1 买入、T+2 卖出 |
| 跟踪 | `app/track/engine.py`, `migrate.py`, `support.py` | 涨停缩量回调、凯利仓位 |
| 玄学 | `app/xuanxue/*.py` | 日历、五行、行业映射、预测 |
| 复盘 | `app/review/engine.py` | 情绪周期、连板梯队 |
| 国家投资 | `app/nationaltm/*.py` | 抓取、存储、监控、历史追溯 |
| 调度 | `app/scheduler.py` | 7 组后台调度 |
| 鉴权 | `app/security.py` | PBKDF2、会话表、角色权限 |
| 缓存 | `app/cache.py` | Redis + 熔断 + single-flight |
| 配置 | `app/config.py` | TOML + 环境变量 |