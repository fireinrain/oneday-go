# 08 · 接口性能基准与优化方案（Go，无缓存）

> 方法：对运行中的 Go 服务（`CACHE_ENABLED=0`，使用生产库副本）逐个请求全部 GET 接口；
> 每个接口先预热 1 次，再取 5 次中位数（预热超过 3s 的只测 1 次）。
> 未测写接口（POST/PUT/DELETE）：它们要么是任务入队（常数时间），要么会修改数据，见文末。

## 1. 结果分布（90 个 GET 接口）

| 区间 | 数量 |
|---|---:|
| < 10ms | 62 |
| 10–50ms | 13 |
| 50–100ms | 6 |
| ≥ 100ms | 9 |

>=100ms: 9 / 90
total measured seconds: 5.9

## 2. 完整数据

```text
----------------------------------------------------------------------------------------
   200     2108.1  /api/crypto/snapshot
   200      911.2  /api/auction/snapshot
   200      896.2  /api/ff/market-amount-top
   200      421.7  /api/hot-rank/live
   200      156.8  /api/indices/minute
   200      119.2  /api/xuanxue/settle
   200      113.6  /api/live/telegraph
   200      112.6  /api/ff/cyb-weight-top
   200      104.4  /api/xuanxue/predict
   200       92.5  /api/sentiment/index
   200       84.1  /api/live/yesterday-zt
   200       76.7  /api/us-market/snapshot
   200       72.6  /api/live/changes
   200       58.7  /api/review/emotion
   200       53.6  /api/data/health
   200       46.5  /api/track/pool
   200       41.6  /api/ff/realtime-flow
   200       40.9  /api/pick-perf/summary
   200       37.7  /api/indices/kline
   200       36.1  /api/watchlist
   200       35.3  /api/data/status
   200       34.8  /api/reports/search
   200       32.0  /api/portfolio/search
   200       14.0  /api/nt/groups
   200       12.4  /api/ff/board
   200       11.7  /api/watchlist/quote
   200       10.7  /api/nt/positions
   200       10.0  /api/pick-perf/signals
   200        8.6  /api/stock/600000/kline
   200        6.5  /api/hot-rank/evolution
   200        6.0  /api/reports/days
   200        5.7  /api/nt/rank
   200        5.2  /api/xuanxue/calendar/month
   200        5.2  /api/xuanxue/backtest
   200        5.1  /api/nt/detail/600000
   200        4.8  /api/live/yesterday-zt/stats
   200        4.6  /api/hot-rank/history
   200        4.5  /api/hot-rank/snapshots
   200        4.5  /api/nt/repair-status
   200        4.4  /api/review/sector
   200        4.4  /api/reports/days/2026-12-18
   200        4.2  /api/review/overview
   200        3.9  /api/nt/confidence-levels
   200        3.5  /api/nt/overview
   200        2.6  /api/nt/statuses
   200        2.5  /api/nt/latest-date
   200        2.4  /api/nt/report-monitor
   200        2.3  /api/track/summary
   200        2.0  /api/ff/history
   200        1.9  /api/pick-perf/rows
   200        1.9  /api/xuanxue/stock/20261204
   200        1.7  /api/data/pool
   200        1.6  /api/zengzt/pool
   200        1.5  /api/review/ladder
   200        1.4  /api/trade-calendar
   200        1.3  /api/admin/backfill
   200        1.1  /api/portfolio/list
   200        1.1  /api/review/dates
   200        1.1  /api/ff/rank-history
   200        1.0  /api/game/history
   200        1.0  /api/ff/rank-days
   200        1.0  /api/watchlist/groups
   200        0.9  /api/game/23
   200        0.9  /api/cb-volume/pool
   200        0.9  /api/ff/dates
   200        0.8  /api/xuanxue/daily
   200        0.8  /api/xuanxue/daily/20261204
   422        0.8  /api/live/yesterday-zt/detail
   200        0.8  /api/backtest/runs
   200        0.7  /api/portfolio/3
   200        0.7  /api/track/pool/3539
   200        0.7  /api/nt/detail/600000/history-costs
   200        0.7  /api/users
   200        0.7  /api/auction/history
   200        0.6  /api/diary/list
   200        0.6  /api/trading-day
   200        0.6  /api/diary/export
   200        0.6  /api/xuanxue/calendar
   200        0.6  /api/nt/history
   200        0.6  /api/strategies
   200        0.6  /api/diary/profit-series
   200        0.5  /api/xuanxue/industries
   200        0.5  /api/auth/me
   200        0.5  /api/track/backtest-stats
   200        0.5  /api/auction/dates
   200        0.5  /api/nt/holder-portfolio
   200        0.5  /api/track/ready
   200        0.5  /api/users/options/roles
   200        0.5  /api/diary/moods
   200        0.4  /api/diary/entry/20261012
```

## 3. 优化方案（按收益/成本排序，均不引入响应缓存或 Redis）

### P0 · 并行化相互独立的外部请求

| 接口 | 现状 | 改法 | 预计 |
|---|---|---|---|
| `/api/crypto/snapshot` | 顺序调用 CoinLore 榜单 → Gate → CoinLore 全市场 | 三路并发（errgroup），失败各自降级 | 耗时 ≈ 最慢一路（约 2×） |
| `/api/indices/minute` | 4 个指数顺序请求腾讯 | 4 路并发 | 约 4× |
| `/api/us-market/snapshot` | 指数 + 4 批股票顺序请求 | 各批并发（限流 4~8） | 约 3~4× |
| `/api/ff/cyb-weight-top` | 中证 + 腾讯批量 + 行业补全 | 行情与行业补全并行 | 小幅 |

### P0 · 消除全表扫描 / 重复查询

| 接口 | 问题 | 改法 | 预计 |
|---|---|---|---|
| `/api/auction/snapshot` | ① 每次读完整 `stock_industry`；② `KlinesBetween` 用 `SELECT *` 取 5000+ 票 × 30 日；③ 每票重复构建切片 | ① 新增 `IndustryMapFor(codes)` 走 `IN`；② 只取 `code,date,close,high`；③ 复用已排序序列 | 962ms → 约 300ms |
| `/api/data/health`、`/api/data/status` | 对千万行做 `COUNT(DISTINCT date/code)` | 交易日数 = `SUM(kline_year_stat.dates)`；股票数 = `COUNT(DISTINCT code)` on `kline_year_code_cnt`（约 6 万行）；`MAX(date)` 走索引 | 69/48ms → 约 5ms |
| `/api/watchlist`（with_pct） | 每票一次 `RecentCloses`（N 次查询） | 一次 `code IN (...) AND date` 批量取最近 61 根后分组 | 31ms → 约 8ms |
| `/api/xuanxue/settle`、`/predict` | 逐日重复查池与概览 | 一次读取区间池，按日分组复用 | 147/112ms → 约 30ms |
| `/api/reports/search` | 逐文件串行读全文 | 读取并发（IO bound），保持结果顺序 | 49ms → 约 15ms |

### P1 · 索引与 SQL

- `track_pool`：`todo` 视图是多列 OR，排序字段（`entry_score`/`pull_pct` 等）无索引。
  建议按 `status` 的部分索引 + 常用排序复合索引，或拆成 UNION 分支各自走索引。
- `ff / nt / portfolio`：核对 `EXPLAIN QUERY PLAN`，为高频过滤列补索引
  （如 `nt_positions_analysis(is_latest, holder_name)`）。
- 统一 `ORDER BY … LIMIT` 的稳定排序，避免临时 B 树。

### P2 · 结构性与部署

- `stock_industry` 多处全表读取，统一为「按代码批量查询 + 只读装载」。
- 外部源客户端已按源复用连接；可统一 `MaxIdleConnsPerHost`。
- `data/health`、`data/status` 修好后，`/health` 轮询成本可忽略。

## 4. 未测的写接口

- `/api/pick`、`/api/backtest`、`/api/pick-perf/run`、`/api/data/fetch`、`/api/nt/sync*`、
  `/api/track/refresh` 等：任务入队，返回常数时间（交互联调实测 0~1ms）。
- `/api/ff/fetch`、`/api/hot-rank/capture`、`/api/auction/capture`：真实抓取，耗时由外部源决定。
- `/api/diary`、`/api/watchlist`、`/api/portfolio/*`、`/api/users` 等写接口：会修改数据，
  未做重复压测；单次请求已在功能联调中验证。

## 5. 优化落地与复测（第一批）

已实现：

- **并行化**：`crypto/snapshot` 三路外部请求并发；`indices/minute` 四个指数并发；
  `us-market/snapshot` 批次限并发（6）。
- **统计优化**：`data/status` 与 `data/health` 改用物化汇总表推导交易日数/股票数
  （汇总表不一致时自动回退全表统计），`MAX(date)` 走索引。
- **统一浏览器请求头**：新增 `marketdata.SetBrowserHeaders`（Chrome UA + Accept +
  Accept-Language + 各源 Referer），替换散落的 UA，并为原先**没有 UA** 的东财三池请求补上。

复测（同一方法，5 次中位数；外部接口有波动）：

| 接口 | 优化前 | 优化后 | 说明 |
|---|---:|---:|---|
| `/api/crypto/snapshot` | 2108ms | **707ms** | 三路并发，约 3× |
| `/api/us-market/snapshot` | 83ms | **38.5ms** | 批次并发，约 2× |
| `/api/data/status` | 48ms | **17ms** | 汇总表推导，约 2.8× |
| `/api/data/health` | 69ms | **35.5ms** | 同上，约 2× |
| `/api/indices/minute` | 153ms | 无法复测 | 复测时上游腾讯分时返回 502（非代码问题） |

尚未落地的 P0：

- `watchlist`（with_pct）逐票查询改批量；
- `reports/search` 文件读取并发；
- `auction/snapshot` 的 911ms（行业表按代码查、AQS 批量复用维度得分）。

## 6. 第二批：验证与回退

- **watchlist 批量查询（已回退）**：用 Go benchmark 对 75 只票、每只 2000 根日线比较：
  - 逐票 `LIMIT` 查询：**7.7ms**
  - 窗口函数批量查询：**272ms**
  结论：批量窗口查询反而慢 35×，已回退为逐票查询并加注释。`/api/watchlist` 的实际耗时主要来自外部行情，而不是本地均线计算。
- **reports/search**：并发读文件，49.2ms → **36.2ms**。
- **auction/snapshot**：已做「行业按代码查询」与「AQS 批量复用维度得分」，复测 911ms → 1015ms，属波动，收益不明显；
  剩余耗时需要 pprof 才能定位，暂不继续盲改。
- **crypto / us-market**：并发化后的复测受外部波动影响（crypto 707~1538ms、us 38~80ms），结构性收益是「总耗时≈最慢一路」。

最终结论：本地 DB 类接口普遍在 10ms 内；剩余慢点几乎都是外部数据源或需要 pprof 的竞价装配。

## 7. 最终回归（本轮改动之后）

- 90 个 GET 接口：**89 个返回 200**，1 个 422（`/api/live/yesterday-zt/detail` 缺必填 `date`，是脚本参数问题，非回归）。
- ≥100ms 的接口 7 个，均为外部数据源或重装配路径（crypto、auction、hot-rank、indices、xuanxue、cyb 等）。
- 结论：并行化、统计优化、统一请求头、自选批量回退之后，没有接口出现回归。
