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
| 3 | 东方财富 clist | 板块资金流、成交额榜、可转债映射 | `fundflow.py`、`cb_fetcher.py` | ✅ 板块资金快照 `eastmoney/sectorflow.go`；成交额榜 `eastmoney.AmountTop`；可转债列表 `eastmoney.CBUniverse`（datacenter 兜底） |
| 4 | 东方财富 datacenter | 十大股东、自由流通股本、可转债列表兜底 | `nationaltm/fetch.py`、`data/fetcher.py`、`cb_fetcher.py` | ✅ 股东历史 `nationaltm/historytrace.go`；自由流通股本 `eastmoney/freefloat.go`；可转债列表 `eastmoney.CBUniverseFromDatacenter` |
| 5 | 东方财富 push2ex 异动/昨涨停 | 盘口异动、昨日涨停表现 | `data/market_live.py` | ✅ `modules/live`（changes / yesterday-zt） |
| 6 | 腾讯 `qt.gtimg.cn` | 实时行情、批量报价、成交额、竞价快照 | `data/rank_fetcher.py::_tx_raw` | ✅ `marketdata/tencent`（`Snapshots` / `MarketAmount`） |
| 7 | 腾讯 `web.ifzq.gtimg.cn` | 指数分时/日K、个股分时兜底 | `routers/indices.py`、`data/fetcher.py` | ✅ `modules/indices`、`marketdata/tencent::Intraday` |
| 8 | 腾讯 `proxy.finance.qq.com` | 可转债日K | `cb_fetcher.py` | ✅ `marketdata/tencent.CBKline`，由 `modules/cbvolume` 调用并落 `cb_kline` |
| 9 | 腾讯 `smartbox.gtimg.cn` | 标的搜索补全 | `routers/portfolio.py` | ✅ `modules/portfolio/smartbox.go` |
| 10 | 新浪 | 交易日历、成交额榜降级 | `fetcher.py`、`fundflow.py` | ✅ 成交额榜 `marketdata/sina`；交易日历 `sina/calendar.go`（原生移植 klc_td_sh 解码） |
| 11 | 同花顺（原生 thsdk / 网页接口 / 官方 hithink） | 历史涨停事件、龙虎榜异动、人气榜、行业映射、日线第三源、可转债列表 | `data/thsdsource.py`、`cb_fetcher.py` | ◐ 原生 SDK 不可用（D-018）；盘面 changes/人气榜改走官方 hithink（未配置 Key 时 503）；可转债列表网页端点 `marketdata/thsweb`；历史涨停事件、龙虎榜异动等独有端点仍不可得 |
| 12 | 财联社 | 电报、板块资金降级、涨停原因 | `market_live.py`、`fundflow.py`、`fetcher.py` | ✅ 电报 `modules/live/telegraph.go`；板块资金降级 `marketdata/cls.SectorFlow`（写 `sector_fund_flow_cls`）；当日涨停原因 `cls.UpReasons`（`dataadmin.EnrichLimitUpReasons`） |
| 13 | 中证指数网 | 创业板指数成分权重 | `fundflow.py` | ✅ `marketdata/cnindex`（`sample-detail`） |
| 14 | 淘股吧 | 热榜 | `rank_fetcher.py` | ✅ `modules/hotrank/sources.go` |
| 15 | 同花顺 / 东财热榜 | 热榜 | `rank_fetcher.py` | ✅ `modules/hotrank` |
| 16 | CoinLore + Gate.io | 加密观察 | `crypto.py` | ✅ `modules/crypto`（CoinLore 行情/全球数据 + Gate.io 兜底，Redis 缓存） |
| 17 | GitHub 代理列表 | socks5 代理池 | `proxy_pool.py` | ✅ `platform/marketdata/proxypool`（Redis 缓存 + `proxy` 定时刷新；仅东财实时资金流直连失败时降级） |
| 18 | AShareHub 公开页 | 市场情绪指数 | `routers/sentiment.py` | ✅ `modules/sentiment` |
| 19 | 通达信协议（本项目新增） | 日线/分时/盘口/指数/板块/行业/除权/F10/资金统计 | 无（Python 未用） | ✅ `platform/marketdata/tdx` |
| 20 | 6tail 农历（lunar-go / lunar-python） | 玄学日历 | `xuanxue/calendar.py` | ✅ `modules/xuanxue`（`lunar-go v1.4.8`） |
| 21 | GitHub API | 每日报告回退 | `routers/report.py` | ✅ `modules/report/github.go` |
| 22 | 上交所 query.sse.com.cn / 深交所 ShowReport xlsx | 两市成交额官方口径 | `data/fetcher.py`（经 akshare） | ✅ `marketdata/exchange`（SSE JSON + SZSE xlsx 解析，作成交额最后降级） |
| 23 | 东方财富 fflow 分时（emdatah5 镜像 / push2） | 大盘实时资金流 | `fundflow.py` | ✅ `eastmoney.RealtimeCapitalFlow` + `modules/fundflow`；直连失败时按 `proxypool` 降级（D-026 修订） |

## 2. 数据库表 → 写入来源

### 2.1 行情核心

| 表 | 写入来源 | 说明 |
|---|---|---|
| `daily_kline` | 腾讯/akshare/同花顺（Python）；Go：tdx + 回补任务 | 个股日线（不复权原始价）；`data/kline/backfill` 写 |
| `adjust_factor` / `adjust_factor_sync` | 通达信 GBBQ（日更 `adjust_factors` 全量；补线/查询单只兜底） | 除权除息事件与同步状态；供 K 线复权、涨停/除权参考昨收、订阅收益、策略/自选/玄学指标、回测竞价收益、国家队 VWAP/历史成本复权与组合公司行动账本使用 |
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
| `portfolio_*` | 用户交易输入 + 腾讯行情 + `daily_kline` + `adjust_factor`；`portfolio_corporate_action` 为公司行动幂等账本（送转/配股/分红调整股数、成本、现金） |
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
| `nt_stock_fundamentals` | 行情快照（价格/市值/PE(TTM)/PB；Go 已补齐 PE/PB，ROE 等仍未迁移，K-027） |
| `nt_history_cost` | 持仓考古/自动回填（东财历史股东或本地披露 + `nt_market_data` 90 日 VWAP + `adjust_factor` 公司行动；v2 口径 `calc_version=2`：`total_shares` 为最新实际披露股数（万股）、`total_invest` 为名义净成本投入（万元）、`basis_date` 为成本对应报告期；`calc_version=1` 为旧 `first_buy_date` 基准口径） |
| `nt_positions_analysis` | 分析引擎（VWAP 成本、置信度、盈亏率；按披露序列重建每期实际股数/名义净成本，剥离送转/配股被动增减，现金分红按机构类型简化税后冲减，`curr_price` 保留原始最新价；`RunAnalysis` 会自动升级旧 `nt_history_cost`/重建旧分析结果） |
| `nt_corporate_actions` | 基线遗留表，当前 Go 代码无写入路径（国家队复权改由 `adjust_factor` 与披露仓合作计算） |

## 3. HTTP API → 数据来源（按模块）

| 模块 | 读取/写入 | 数据来源 |
|---|---|---|
| `health`、`trading-day`、`trade-calendar` | 读 | `limit_up_pool`、`trade_calendar` |
| `review` | 读 | `limit_up_pool` / `break_pool` / `limit_down_pool` / `market_amount` |
| `indices` | 读（外部） | 腾讯指数分时/日K |
| `sentiment` | 读（外部） | AShareHub 公开页 |
| `hot-rank` | 读/写 | 同花顺 / 东财 / 淘股吧；快照落 `hot_rank_snapshot` |
| `fundflow` | 读/写 | `sector_fund_flow(_cls)`、`ff_*`；外部：东财 / 财联社 / 中证 / 腾讯 |
| `live` | 读 | 东财异动 / 昨日涨停、财联社电报、同花顺官方 hithink（未配置 Key 时 503） |
| `watchlist` | 读写 | `watchlist*` + 腾讯行情 + `daily_kline` |
| `zengzt` / `cb-volume` | 读 | `break_pool` / `cb_volume_pool`、`cb_kline`；可转债列表东财/同花顺网页兜底、日K 腾讯 |
| `auction` | 读写 | `call_auction_daily` 等竞价表；东财/腾讯竞价快照与自由流通股本 |
| `wencai` | 读写 | 上游问财查询（`wencai-go`）；收藏/订阅/运行结果/入选表现落本地表（全局共享，无 user_id） |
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
| 两市成交额 | 交易所官方 → 腾讯 → 东财 | 腾讯 → 东财 → tdx → 交易所官方 | 官方源已迁为最后降级；与 Python 约 0.1% 差异已确认（K-018） |
| 涨停池 | 东财（akshare） | 东财 push2ex | 字段已核对 |
| 股东历史 | 东财 datacenter | 东财 datacenter | 一致（并修复大写字段缺陷 K-025） |
| 农历 | lunar-python | lunar-go（同版本） | 锚点一致 |

## 5. 当前边界与仍不可得的数据

- `market_snapshot` 由 `bootstrap/wire_modules.go` 的 `snapshotSource` 写入：用腾讯 `RawBatch` 批量抓全市场现价/市值等，经 `dataadmin.SpotRowsFromRaw` 标准化并过滤北交所后落 `market_snapshot`；`today` 补齐当日快照与财联社涨停原因（K-026）。
- `nt_corporate_actions` 是基线遗留表，当前 Go 代码不写入；国家队复权与公司行动处理使用 `adjust_factor`。
- 同花顺历史涨停事件、龙虎榜异动等独有原生能力仍不可得（D-018 / K-024）；盘面 changes/人气榜已改走官方 hithink。
- 腾讯快照提供 PE(TTM)（字段 39）与 PB（字段 46），Go 已写入 `nt_stock_fundamentals`；ROE、股息率、营收/净利增长、毛利率、净利率等财务衍生字段仍不提供（K-027 部分解决）。


## 6. 北交所 / 北证 / 新三板排除（硬性数据边界，2026-12-28）

- **输入/输出边界**：系统只接受沪深股票代码与问句；`4/8/92` 开头、带 `BJ/BSE` 标识、北证指数及含“北交所/北证/新三板”等文本的输入直接拒绝，历史库中的此类记录读取时过滤隐藏。前端在提交前直接提示，后端保留最终拦截。
- **数据写入**：日线、复权因子、行情池、热榜、异动/电报、自选、组合、游戏、跟踪、国家队、竞价、可转债正股、资金流排行、问财订阅选出/表现等写路径均过滤或拒绝北交所代码，过滤后为空不落库。
- **数据来源**：东财、腾讯、同花顺、通达信、理杏仁/同花顺热股接口、财联社等适配器在源头过滤；通达信不再支持 bj 交易所；指数接口仅保留沪深主要指数白名单。
- **第三方页面**：全网热度列表 iframe 及其同源代理因内容不可控已停用（HTTP 410），不再转发任何第三方资源或数据。
- **存量库**：所有统一读写路径已过滤；已提供「数据管理 → 本地状态 → 清理北交所」线上物理清理入口（`POST /api/data/purge-beijing` 启动后台任务、`GET /api/data/purge-beijing/:task_id` 轮询进度，超级管理员、二次确认，建议先备份），清理后按需重算 `kline_year_stat`/`kline_year_code_cnt`，并重算竞价日统计和选股快照计数。是否已在生产库执行由线上操作者确认。详见 `docs/architecture/beijing-exchange-exclusion.md`。
