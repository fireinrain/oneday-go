# 数据来源与血缘清单（Data Lineage）

> 维护要求：新增任何数据抓取、表或接口时，必须同时更新本文档。
> 标注「待确认」的条目表示尚未从代码/运行中证实。
>
> 原项目：`fight-for-stock/backend/app`（Python）。新实现：`oneday-go/backend`（Go）。

## 1. 外部数据源总表

| # | 来源 | 用途 | Python 位置 | Go 实现 |
|---|---|---|---|---|
| 1 | 东方财富 push2ex 涨停/炸板/跌停池 | 三类行情池 | `data/fetcher.py`（经 akshare） | ✅ `platform/marketdata/eastmoney/pool.go`（`getTopicZTPool` / `getTopicZBPool` / `getTopicDTPool`） |
| 2 | 东方财富 push2his 指数日线 | 两市成交额降级、指数成交额 | `data/fetcher.py::_em_index_amount` | ✅ `eastmoney/eastmoney.go::IndexAmount` |
| 3 | 东方财富 clist | 板块资金流、成交额榜、可转债映射 | `fundflow.py`、`cb_fetcher.py` | ✅ 板块资金快照 `eastmoney/sectorflow.go`；成交额榜/可转债未迁移 |
| 4 | 东方财富 datacenter | 十大股东、自由流通股本、可转债列表兜底 | `nationaltm/fetch.py`、`data/fetcher.py`、`cb_fetcher.py` | ✅ 股东历史 `nationaltm/historytrace.go`；自由流通股本 `eastmoney/freefloat.go`；可转债列表 `eastmoney.CBUniverseFromDatacenter` |
| 5 | 东方财富 push2ex 异动/昨涨停 | 盘口异动、昨日涨停表现 | `data/market_live.py` | ✅ `modules/live`（changes / yesterday-zt） |
| 6 | 腾讯 `qt.gtimg.cn` | 实时行情、批量报价、成交额、竞价快照 | `data/rank_fetcher.py::_tx_raw` | ✅ `marketdata/tencent`（`Snapshots` / `MarketAmount`） |
| 7 | 腾讯 `web.ifzq.gtimg.cn` | 指数分时/日K、个股分时兜底 | `routers/indices.py`、`data/fetcher.py` | ✅ `modules/indices`、`marketdata/tencent::Intraday` |
| 8 | 腾讯 `proxy.finance.qq.com` | 可转债日K | `cb_fetcher.py` | ❌ 未迁移 |
| 9 | 腾讯 `smartbox.gtimg.cn` | 标的搜索补全 | `routers/portfolio.py` | ✅ `modules/portfolio/smartbox.go` |
| 10 | 新浪 | 交易日历、成交额榜降级 | `fetcher.py`、`fundflow.py` | ✅ 成交额榜 `marketdata/sina`；交易日历 `sina/calendar.go`（原生移植 klc_td_sh 解码） |
| 11 | 同花顺（原生 thsdk / 网页接口） | 历史涨停事件、龙虎榜异动、人气榜、行业映射、日线第三源、可转债列表 | `data/thsdsource.py`、`cb_fetcher.py` | ◐ 原生 SDK 不可用；可转债列表网页端点已用 Go 实现（`marketdata/thsweb`）；其余独有端点维持 503（D-018） |
| 12 | 财联社 | 电报、板块资金降级、涨停原因 | `market_live.py`、`fundflow.py`、`fetcher.py` | ✅ 电报 `modules/live/telegraph.go`；板块资金/涨停原因未迁移 |
| 13 | 中证指数网 | 创业板指数成分权重 | `fundflow.py` | ✅ `marketdata/cnindex`（`sample-detail`） |
| 14 | 淘股吧 | 热榜 | `rank_fetcher.py` | ✅ `modules/hotrank/sources.go` |
| 15 | 同花顺 / 东财热榜 | 热榜 | `rank_fetcher.py` | ✅ `modules/hotrank` |
| 16 | CoinLore + Gate.io | 加密观察 | `crypto.py` | ❌ 未迁移 |
| 17 | GitHub 代理列表 | socks5 代理池 | `proxy_pool.py` | ❌ 未迁移 |
| 18 | AShareHub 公开页 | 市场情绪指数 | `routers/sentiment.py` | ✅ `modules/sentiment` |
| 19 | 通达信协议（本项目新增） | 日线/分时/盘口/指数/板块/行业/除权/F10/资金统计 | 无（Python 未用） | ✅ `platform/marketdata/tdx` |
| 20 | 6tail 农历（lunar-go / lunar-python） | 玄学日历 | `xuanxue/calendar.py` | ✅ `modules/xuanxue`（`lunar-go v1.4.8`） |
| 21 | GitHub API | 每日报告回退 | `routers/report.py` | ✅ `modules/report/github.go` |
| 22 | 上交所 query.sse.com.cn / 深交所 ShowReport xlsx | 两市成交额官方口径 | `data/fetcher.py`（经 akshare） | ✅ `marketdata/exchange`（SSE JSON + SZSE xlsx 解析，作成交额最后降级） |
| 23 | 东方财富 fflow 分时（emdatah5 镜像 / push2） | 大盘实时资金流 | `fundflow.py` | ✅ `eastmoney.RealtimeCapitalFlow` + `modules/fundflow`（代理池未迁移，K-028） |

## 2. 数据库表 → 写入来源

### 2.1 行情核心

| 表 | 写入来源 | 说明 |
|---|---|---|
| `daily_kline` | 腾讯/akshare/同花顺（Python）；Go：tdx + 回补任务 | 个股日线；`data/kline/backfill` 写 |
| `kline_year_stat` / `kline_year_code_cnt` | 由 `daily_kline` 物化 | 日更收尾 / 回补 / 整年删除后重算 |
| `market_amount` | 交易所官方 → 腾讯 → 东财（Python）；Go：腾讯 → 东财 → tdx → 交易所官方 | 两市成交额（亿元） |
| `market_snapshot` | 腾讯全市场快照（仅保留涨幅 ≥4.5% 的强势样本）；Go：`txSource.RawBatch` + `dataadmin.SpotRowsFromRaw` | 全市场行情快照 |
| `stock_list` | 上交所官方 + akshare 深市（`fetch_stock_universe`） | 股票池 |
| `trade_calendar` | akshare 新浪交易日历（Go：`sina.TradeCalendar`，缺年份按需抓取） | 交易日权威 |

### 2.2 涨停/情绪池

| 表 | 写入来源 |
|---|---|
| `limit_up_pool` / `break_pool` / `limit_down_pool` | 东财 push2ex（tdx 历史兜底）；Go 已实现 push2ex |
| `yesterday_zt_perf` | 东财 `getYesterdayZTPool` + 腾讯高开比 |
| `cb_volume_pool` | 东财 clist + akshare 映射 + 腾讯/东财日K |

### 2.3 资金流与榜单

| 表 | 写入来源 |
|---|---|
| `sector_fund_flow` | 东财 clist（`push2delay`） |
| `sector_fund_flow_cls` | 财联社板块资金（降级源） |
| `ff_cyb_weight` | 中证指数网成分 + 腾讯行情 |
| `ff_amount_top` | 东财 clist → 新浪 → 本地快照 |
| `stock_industry` | 东财 `f100` / 同花顺 / 持久缓存 |

### 2.3 派生数据

| 表 | 来源 |
|---|---|
| `track_pool` / `track_daily` | 由 `limit_up_pool` + `daily_kline` 推导 |
| `strategy_pick_perf` / `pick_perf_snapshot` | 9 套策略 + `daily_kline` 回填 |
| `backtest_runs` | 回测引擎结果 |
| `game_*` | `daily_kline` / 分时（盲K训练） |
| `portfolio_*` | 用户交易输入 + 腾讯行情 + `daily_kline` |
| `diary` | 用户输入 + 复盘概览 / `market_amount` |
| `call_auction_snapshot` / `call_auction_daily_stat` | 腾讯 9:26 快照；按日汇总由明细聚合 |
| `hot_rank_snapshot` | 同花顺 / 东财 / 淘股吧热榜 |

### 2.4 用户与元数据

| 表 | 来源 |
|---|---|
| `users` / `auth_session` | 本地（PBKDF2、会话 token 哈希） |
| `meta` | 本地幂等标记（`fetch:{kind}:{date}`） |
| `watchlist` / `watchlist_group*` | 用户输入；行情来自腾讯 |

### 2.5 国家队（nationaltm）

| 表 | 来源 |
|---|---|
| `nt_shareholders` | 东财 datacenter 十大股东 |
| `nt_market_data` | 东财 / 腾讯 / akshare 日线 |
| `nt_stock_basic` | 股票池名称 |
| `nt_stock_fundamentals` | 行情快照（价格/市值/PE/PB 等；Go 仅价格与市值，K-027） |
| `nt_history_cost` | 持仓考古（东财历史股东 + `nt_market_data` VWAP） |
| `nt_positions_analysis` | 分析引擎（VWAP 成本、置信度、盈亏率） |
| `nt_corporate_actions` | 分红送转数据（待确认来源） |

## 3. HTTP API → 数据来源（按模块）

| 模块 | 读取/写入 | 数据来源 |
|---|---|---|
| `health`、`trading-day`、`trade-calendar` | 读 | `limit_up_pool`、`trade_calendar` |
| `review` | 读 | `limit_up_pool` / `break_pool` / `limit_down_pool` / `market_amount` |
| `indices` | 读（外部） | 腾讯指数分时/日K |
| `sentiment` | 读（外部） | AShareHub 公开页 |
| `hot-rank` | 读/写 | 同花顺 / 东财 / 淘股吧；快照落 `hot_rank_snapshot` |
| `fundflow` | 读/写 | `sector_fund_flow(_cls)`、`ff_*`；外部：东财 / 财联社 / 中证 / 腾讯 |
| `live` | 读 | 东财异动 / 昨日涨停、财联社电报、同花顺（503） |
| `watchlist` | 读写 | `watchlist*` + 腾讯行情 + `daily_kline` |
| `zengzt` / `cb-volume` | 读 | `break_pool` / `cb_volume_pool` |
| `track` | 读写 | `track_pool` / `track_daily` + `daily_kline` |
| `pick` / `backtest` / `pick-perf` | 读写 | 策略 + `daily_kline` → `strategy_pick_perf` / `backtest_runs` |
| `portfolio` / `game` / `diary` / `report` | 读写 | 用户输入、行情、日线、本地报告文件 |
| `xuanxue` | 读 | `limit_up_pool` + 行业五行 + 农历 |
| `nt` | 读写 | `nt_*` 表（来源见 2.5） |
| `data` | 读写 | 全库状态/池、备份文件、抓取任务 |
| `backfill` | 读写 | `daily_kline`、`kline_year_*`、`market_amount` |

## 4. Python → Go 数据源映射（迁移决策）

| 数据 | Python 首选 | Go 首选 | 差异 |
|---|---|---|---|
| 日线 | 腾讯 akshare → 腾讯 fqkline → 同花顺 | **tdx** | 已记录（D-004） |
| 两市成交额 | 交易所官方 → 腾讯 → 东财 | 腾讯 → 东财 → tdx | 官方源未迁移，约 0.1% 差异（K-018） |
| 涨停池 | 东财（akshare） | 东财 push2ex | 字段已核对 |
| 股东历史 | 东财 datacenter | 东财 datacenter | 一致（并修复大写字段缺陷 K-025） |
| 农历 | lunar-python | lunar-go（同版本） | 锚点一致 |

## 5. 待确认 / 阻塞

- `market_snapshot` 的具体抓取函数与字段来源（待确认）。
- `nt_corporate_actions` 的上游来源（待确认）。
- 同花顺独有数据（盘面事件、人气榜、历史涨停事件）在 Go 端不可得（D-018 / K-024）。
- 财联社板块资金与涨停原因尚未迁移（K-026）。
- 腾讯快照不提供 PE/PB/ROE 等基本面衍生字段（K-027）。
