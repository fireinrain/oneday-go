# 02 · 行情采集与外部数据源分析

> 迁移分析对象：原 Python 项目 `backend/app` 的行情采集与外部数据源。
> 只读分析，未修改原项目。所有结论基于实际代码，引用 `文件:行号`。
> 标注「待确认」处表示无法从现有代码确定，需人工验证。

## 0. 范围与方法

本报告覆盖：

- `data/fetcher.py`（涨停池、成交额、股票池、快照、日线、分时、自由流通股本、竞价）
- `data/thsdsource.py`（同花顺 thsdk 适配）
- `data/rank_fetcher.py`（热榜 + 腾讯批量行情）
- `data/cb_fetcher.py`（可转债放量）
- `data/market_live.py`（财联社电报、东财盘口异动、昨涨停表现）
- `data/akshare_compat.py`（akshare 版本兼容）
- `fundflow.py`（板块资金流、成交额榜、创业板权重）
- `proxy_pool.py`（socks5 代理池）
- `usmarket.py`、`crypto.py` + `routers/crypto.py`
- `config.toml` 的 `[network]/[ths]/[hot_rank]` 段

## 1. 外部数据源清单

| # | 数据源 | 入口 URL / SDK | 提供数据 | 认证 | 限流/超时/重试 | 缓存 |
|---|--------|----------------|----------|------|----------------|------|
| 1 | 东方财富 push2ex 涨停池（经 akshare） | `ak.stock_zt_pool_em` / `_zbgc_em` / `_dtgc_em` | 涨停/炸板/跌停池 | 无 | 超时由 `_install_default_http_timeout` 兜底 20s；`_retry` 最多 3 次 | 落库后按日期缓存（`pool_exists`） |
| 2 | akshare | `import akshare as ak` | 封装东财/腾讯/新浪/交易所 | 无 | 见上 | 无 |
| 3 | 交易所官方 (sse/szse 经 akshare) | `stock_deal_daily_sse` / `stock_summary_szse` | 两市成交额 | 无 | `_retry(retries=2)` | `market_amount` 表 |
| 4 | 腾讯实时行情 | `https://qt.gtimg.cn/q=...` | 批量报价、成交额、换手、市值、竞价、指数成交额 | 无 | 15~20s 超时，`_retry` | 无（`market_snapshot`/`market_amount` 间接落库） |
| 5 | 腾讯日线 (akshare) | `stock_zh_a_hist_tx` | 个股日线（前复权） | 无 | 通过 `akshare_compat.tx_kline` 决定是否传 timeout | `daily_kline` 表 |
| 6 | 腾讯 fqkline | `https://web.ifzq.gtimg.cn/appstock/app/fqkline/get` | 日线兜底（A股/ETF/LOF/REITs） | 无 | 15s 超时，`_retry` | 无 |
| 7 | 腾讯分时 | `https://web.ifzq.gtimg.cn/appstock/app/minute/query` | 当日分时 | 无 | 15s，`_retry(retries=2)` | 无 |
| 8 | 腾讯可转债日K | `https://proxy.finance.qq.com/ifzqgtimg/appstock/app/newfqkline/get` | 可转债日 K（640 根） | 无 | `FETCH_TIMEOUT` | 无 |
| 9 | 上交所官方 | `https://query.sse.com.cn/sseQuery/commonQuery.do` | 沪市含 688 的股票列表 | 无 | 20s，`_retry(retries=2)` | `stock_list` 表（20h 判龄） |
| 10 | 财联社涨停原因 | `https://x-quote.cls.cn/quote/index/up_down_analysis` | 涨停原因（仅当天） | 固定 sign 参数 | 20s，无重试，异常降级空 | 无 |
| 11 | 财联社电报 | `https://api3.cls.cn/v1/roll/get_roll_list` | 当日电报 | 自算 sign（SHA1→MD5） | `FETCH_RETRY` 次 | 无 |
| 12 | 财联社板块资金 | `https://x-quote.cls.cn/web_quote/plate/plate_list` | 板块当日主力净流入（降级源） | 固定 sign | `_retry(retries=2)` | `sector_fund_flow_cls` 表 |
| 13 | 东方财富 clist | `push2delay/push2.eastmoney.com/api/qt/clist/get` | 板块资金、成交额榜、可转债映射 | 无 | 20s，`_retry`，源冷却 5min | 落库/`_SRC_DOWN` |
| 14 | 东方财富 push2his | `push2his.eastmoney.com/api/qt/stock/kline/get` | 指数成交额、可转债日K兜底 | 无 | 20s | 无 |
| 15 | 东方财富 push2delay trends2 | `.../stock/trends2/get` | 分时兜底 | 无 | 15s，`retries=1` | 无 |
| 16 | 东方财富 F10 权益 | `datacenter.eastmoney.com/securities/api/data/get` | 自由流通股本 | 无 | 20s，`retries=2`，最多 12 页 | 无（进程内） |
| 17 | 东方财富 push2ex 异动/昨涨停 | `getAllStockChanges` / `getYesterdayZTPool` | 盘口异动、昨涨停表现 | 无 | `_get` 重试 | 无 |
| 18 | 东方财富 fflow kline | `push2.eastmoney.com/.../fflow/kline/get` + `emdatah5` 镜像 | 大盘实时资金流分时 | 无 | 预算 `FF_FETCH_BUDGET`，经代理池 | 内存/熔断 |
| 19 | 同花顺热榜 | `dq.10jqka.com.cn/fuyao/hot_list_data/...` | 热股榜 | 无 | 20s，`FETCH_RETRY` | `hot_rank_snapshot` |
| 20 | 东方财富人气榜 | `emappdata.eastmoney.com/stockrank/getAllCurrentList` (POST) | 人气榜 | 无 | 同上 | 同上 |
| 21 | 淘股吧 | `www.tgb.cn/new/nrnt/getNoticeStock` | 人气榜 | 无（Referer） | 同上 | 同上 |
| 22 | 同花顺 thsdk（native） | `import thsdk`（镜像内 vendored） | 历史涨停事件、龙虎榜异动、人气榜、行业映射、日线第三源 | THS_USERNAME/PASSWORD 或临时账号 | 硬超时 20~40s，并发信号量 4，线程封装 | 池表 / `fetch_meta` |
| 23 | 中证指数网 | `www.cnindex.com.cn/sample-detail/detail` | 创业板指数成分权重 | 无 | 20s，`retries=2` | `ff_cyb_weight` 表 |
| 24 | 新浪排行 | `vip.stock.finance.sina.com.cn/.../Market_Center.getHQNodeData` | 全市场成交额排行（降级） | 无 | 20s | 无 |
| 25 | CoinLore | `api.coinlore.net/api/tickers`、`/global` | 加密市值榜/概览 | 无 | 20s，失败返回 None | Redis 15s + `crypto:last_good` 7d |
| 26 | Gate.io | `api.gateio.ws/api/v4/spot/tickers` | 加密实时价覆盖层 | 无 | 10s | 同上 |
| 27 | 代理源 | `raw.githubusercontent.com/HankNovic/ProxyClean/.../SOCKS5.txt` | socks5 cn 节点 | 无 | 8s；列表 6h 刷新 | Redis `proxy_pool:socks5_cn` |
| 28 | 交易日历 | akshare `calendar_trade_date_hist_sina` | 交易日 | 无 | `_HAS_AK` 判断 | `trade_calendar` 表 |

## 2. 数据源之间的降级/兜底链

### 2.1 个股日线（三源链）
`fetcher.py:817-888`
1. 腾讯 akshare `stock_zh_a_hist_tx`（`_tx_kline`，`fetcher.py:717-727`）
2. 腾讯 fqkline `web.ifzq.gtimg.cn`（`_tx_fqkline`，`fetcher.py:761-814`）——解析失败返回 `[]` 而不抛异常，否则走不到第 3 源。
3. 同花顺 thsdk `thsdsource.fetch_klines`（`fetcher.py:865-888`）

北交所代码（4/8/92 开头）直接返回空（`fetcher.py:827-829`）。

### 2.2 两市成交额（三源链）
`fetch_market_amount` `fetcher.py:337-404`：
1. 交易所官方（沪 `stock_deal_daily_sse`、深 `stock_summary_szse`）
2. 腾讯当日收盘行情 `_tx_market_amount`（`fetcher.py:303-334`，需时间戳日期=目标日且 >=15:00）
3. 东财 push2his 指数日线 f57（`_em_index_amount`，`fetcher.py:274-300`）

两市各自独立降级；三源都拿不到返回 None。

### 2.3 涨停池（按日期切换）
`ensure_pool_date` `fetcher.py:976-1019`：
- 未来日期 / 非交易日 / 盘中 15:00 前 → 拒绝。
- 已存在 → cached，并顺带补成交额。
- 超过约 60 自然日（`_is_old_date`，`fetcher.py:946-952`）→ 直接 thsdk 历史。
- 东财抓取三池全空且 35~60 天（`_maybe_stale`）→ thsdk 兜底（`fetcher.py:1007-1010`）。
- thsdk 路径 `_try_thsdk` → `thsdsource.ensure_history`（`thsdsource.py:332-354`）。

### 2.4 分时
腾讯分时优先，东财 push2delay 兜底（`fetch_intraday_trend`，`fetcher.py:1030-1044`）。

### 2.5 可转债列表（三源链）
`cb_fetcher.fetch_universe` `cb_fetcher.py:248-268`：
1. 东财 clist `b:MK0354`（`_universe_from_clist`）
2. akshare `bond_cb_list_em`（仍属东财 datacenter-web）
3. akshare `bond_cb_list_ths`（同花顺，东财整站被限时唯一可用）

可转债日 K：腾讯 `newfqkline` 优先，东财 push2his 兜底，并有 300s 冷却（`cb_fetcher.py:306-375`）。

### 2.6 板块资金
东财 push2delay clist 优先，失败切财联社（`ensure_sector_flow`，`fundflow.py:322-393`）。

### 2.7 成交额 TOP 榜
东财 clist → 新浪排行 → 本地最近快照（`fetch_market_amount_top`，`fundflow.py:1097-1130`）。

### 2.8 批量行情
`_quotes_full`（`fundflow.py:674-719`）：腾讯 → 东财 ulist（仅补缺失+行业）→ 本地快照兜底。

### 2.9 加密
CoinLore 提供榜单+元数据，Gate.io 覆盖实时价与 24h 涨跌；Gate 失败回退 CoinLore 原值（`crypto.py:121-157`）。两源都空则回退 Redis `last_good`（`crypto.py:240-250`）。

## 3. 抓取函数的输入/输出、写表、幂等性

| 函数 | 输入 | 输出 | 写入表 | 幂等 |
|------|------|------|--------|------|
| `fetch_limit_up` `fetcher.py:178-268` | date | (涨停,炸板,跌停) rows | 无（纯抓取） | n/a |
| `ensure_pool_date` `fetcher.py:976-1019` | date | status dict | `limit_up_pool`/`break_pool`/`limit_down_pool`、`fetch_meta` | 是（先 `pool_exists`，upsert） |
| `ensure_market_amount` `fetcher.py:407-419` | date | status dict | `market_amount` | 是（已存在非空则跳过） |
| `backfill_market_amount` `fetcher.py:422-452` | days | filled/failed | `market_amount` | 是（只补空） |
| `catch_up_recent_pools` `fetcher.py:455-497` | days | filled/failed | 池表 + 成交额 | 是（只补缺失） |
| `fetch_stock_universe` `fetcher.py:509-600` | 无 | rows | 无 | n/a（有下限校验） |
| `ensure_stock_list` `fetcher.py:603-630` | force | rows | `stock_list` | 是（20h 判龄） |
| `fetch_all_market_spot` `fetcher.py:633-696` | 无 | rows（pct>=4.5） | 无 | n/a |
| `ensure_snapshot` `fetcher.py:699-711` | date | status | `market_snapshot`、`fetch_meta` | 是（`snapshot_exists`） |
| `fetch_daily_kline` `fetcher.py:817-888` | code,start,end | rows | 无 | n/a |
| `ensure_kline` `fetcher.py:1022-1027` | code,start,end | count | `daily_kline` | 是（upsert） |
| `trading_calendar` `fetcher.py:891-902` | start,end | dates | `trade_calendar` | 是（按年） |
| `fetch_free_float_shares` `fetcher.py:1110-1176` | 无 | code→shares | 无 | n/a |
| `fetch_call_auction_spot` `fetcher.py:1179-1264` | 无 | (rows, dead, total) | 无 | n/a |
| `backfill_year` `thsdsource.py:267-329` | year,limit,force | status | 池表、`fetch_meta` | 是（meta + upsert） |
| `ensure_history` `thsdsource.py:332-354` | date | cached/no_data/unavailable | 池表 | 是 |
| `capture_snapshot` `rank_fetcher.py:403-430` | limit | counts | `hot_rank_snapshot` | 按 (snap_ts,source) |
| `detect_volume` `cb_fetcher.py:378-441` | days | events | 无 | n/a |
| `backfill` `cb_fetcher.py:460-496` | days,force,init | status | `cb_volume_pool`、`fetch_meta` | 是（(date,code) upsert） |
| `ensure_sector_flow` `fundflow.py:322-393` | date | status | `sector_fund_flow`/`_cls`、`fetch_meta` | 是（`sector_flow_exists`） |
| `snapshot_rank_boards` `fundflow.py:1198-1212` | 无 | counts | `ff_cyb_weight`、`ff_amount_top` | 覆盖写 |

## 4. 资金流抓取：分页、熔断、预算控制

### 4.1 分页
- 板块快照 `fetch_sector_snapshot`（`fundflow.py:224-281`）：`pz=100`，行业/概念两类各翻页，`len(batch) < pz` 或 `page > 12` 停止；每类之间 `sleep(1)`。
- 自由流通股本（`fetcher.py:1144-1171`）：`ps=20000`，`page <= pages and page <= 12` 上限防死循环。
- 可转债日 K：一次 640 根，不再翻页（`cb_fetcher.py:271-303`）。

### 4.2 熔断器
`fundflow.py:135-176`：
- 状态 `{fails, open_until}`。
- 连续失败达 `FF_BREAKER_FAILS`（默认 3，`config.toml:33`）→ 打开，冷却 `FF_BREAKER_COOLDOWN`（默认 300s，`config.toml:35`）。
- 冷却期满 `breaker_allow` 半开：重置为 `FAILS-1` 允许一次探测。
- 与「行情源冷却」`_SRC_DOWN`（`fundflow.py:109-132`，独立 300s 冷却）分开。

### 4.3 预算控制
`hard_timeout(fn, budget, label)`（`fundflow.py:179-207`）：
- 用 daemon 线程执行，`join(timeout=budget)`，超时抛 `TimeoutError`；被放弃线程记录在 `_inflight`（`inflight_count` 可观测）。
- 板块：`FF_FETCH_BUDGET * 0.6` 给东财，`* 0.25` 给财联社（默认 25s，`config.toml:31`）。
- 实时资金流：整段 `FF_FETCH_BUDGET`（`fundflow.py:418-423`）。

### 4.4 代理链（实时资金流）
`fetch_realtime_flow`（`fundflow.py:396-444`）经 `proxy_pool.fetch_capital_flow`，直连多镜像 → socks5 代理，见第 5 节。

## 5. 代理池的作用与生命周期

`proxy_pool.py`：
- 作用：仅服务「大盘实时资金流」的出口降级（`fundflow.py:413-421`）。
- 来源：GitHub `HankNovic/ProxyClean` 的 `SOCKS5.txt`，只保留 `#cn` 节点（`proxy_pool.py:28-34,65-74`）。
- 生命周期：
  - 列表刷新最小间隔 6h（`_REFRESH_INTERVAL_SEC`，`proxy_pool.py:40`）；`try_load` 先读 Redis，否则在线刷新（`proxy_pool.py:128-140`）。
  - 节点清单持久化到 Redis `proxy_pool:socks5_cn`，TTL 为刷新间隔×4（`proxy_pool.py:77-96`）。
  - 单节点失败冷却 120s（`_COOLDOWN_SEC`，`proxy_pool.py:38`）。
  - 成功节点成为 sticky，复用 1h（`_STICKY_TTL_SEC`，`proxy_pool.py:39,144-165`）。
  - 最多尝试 6 个候选（直连 + sticky + 列表），直连 4s、代理 5s 超时（`proxy_pool.py:35-37`）。
  - 全部冷却时清空一次冷却重试（`proxy_pool.py:160-164`）。
- DNS 由代理解析（`socks5h://`），避免本地污染（`proxy_pool.py:178`）。

## 6. 失败模式与容错行为

- **akshare 无超时**：`_install_default_http_timeout` 只给 `requests.Session.request` 补默认 timeout，不改 `socket.setdefaulttimeout`（避免影响数据库连接）（`fetcher.py:34-66`）。
- **重试上限**：`FETCH_RETRY_MAX=3` 硬上限，即便环境变量配更大也截断（`config.py:78-83`、`fetcher.py:84-94`）。
- **腾讯并发空响应**：fqkline 解析失败当作无数据 `[]`，保证切到 thsdk（`fetcher.py:766-814`）。
- **三源全空**：`fetch_daily_kline` 返回 `[]` 并打 warning，调用方需区分「无数据/停牌/非交易日」（`fetcher.py:873-887`）。
- **股票池残缺保护**：全市场 <4000 只或 688 为 0 时抛错，保留旧池（`fetcher.py:20-21,585-597,621-626`）。
- **成交额降级**：单源失败累加 `bad` 列表并 warning，不再静默 `pass`（`fetcher.py:367-404`）。
- **板块资金半失败**：任一分类失败整体返回 `[]`，避免 partial 入库（`fundflow.py:270-281`）。
- **可转债活跃度过滤**：腾讯整批空时不把该批判为退市（`cb_fetcher.py:200-245`）。
- **可转债空池保护**：三源全空抛错拒绝写空池（`cb_fetcher.py:381-386`）。
- **编码问题**：腾讯 `qt.gtimg.cn` 必须 `r.encoding="gbk"`，否则名称乱码（`fetcher.py:1211`、`usmarket.py:182`）。
- **异常吞掉/降级**：涨停原因、行业、自由流通股本、热榜单平台、美股/加密兜底均设计为「辅助数据失败不拖垮主流程」（`fetcher.py:154-175,1172-1176`；`rank_fetcher.py:378-393`；`usmarket.py:241-252`；`crypto.py:240-250`）。
- **thsdk 卡死**：`_native` 用 daemon 线程 + 硬超时 + 信号量 4，防止 native 调用无限阻塞（`thsdsource.py:95-134`）。
- **thsdk 日期错位**：`date_at` 是「真实交易日 − 1」，转东八区后取日期（`thsdsource.py:240-256`）。

## 7. 能否由 `github.com/injoyai/tdx` 替代

> tdx 是通达信协议的 Go 客户端，主要提供行情、K 线、分时、板块、F10/财报等。以下按本项目用途逐项判断；tdx 具体 API 覆盖面以引入时的实际版本为准（部分标注「待确认」）。

| 原数据源/用途 | 结论 | 原因 |
|---------------|------|------|
| 个股/指数日线（腾讯 akshare） | **部分替代** | tdx 可取日线，但默认不复权，前复权需自行计算；成交额/换手字段需核对（`fetcher.py:717-727`）。 |
| 腾讯 fqkline 兜底 | **部分替代** | tdx 可作为另一个日线源，但缺少同样的 qfq 口径与 ETF/LOF/REITs 覆盖（待确认）。 |
| 实时批量报价/全市场快照 | **部分替代** | tdx 有实时行情，但字段不等同腾讯 88 列（竞价 [49] 量比、[30] 时间戳等），竞价逻辑需重写（`fetcher.py:1179-1264`）。 |
| 分时（腾讯/东财） | **部分替代** | tdx 有分时，但字段与 avg/amount 口径需映射（`fetcher.py:1030-1107`）。 |
| 涨停/炸板/跌停池（东财 push2ex） | **部分替代** | tdx 无现成「池」接口，只能由行情+涨停价规则自行推导，封板资金/炸板次数/首末封时间等字段难得（`fetcher.py:178-268`）。 |
| 涨停原因（财联社） | **不可替代** | 属资讯文本，tdx 不提供（`fetcher.py:131-175`）。 |
| 同花顺历史涨停事件（thsdk） | **不可替代** | 事件型历史数据，tdx 无对应；最多用日线+规则重算（`thsdsource.py:211-237,267-354`）。 |
| 龙虎榜/盘口异动/人气榜（thsdk） | **不可替代** | 同花顺独有维度（`thsdsource.py:359-408`）。 |
| 板块/概念资金流 main_net（东财/财联社） | **不可替代** | 资金流是东财/财联社加工指标，tdx 无主力净流入口径（`fundflow.py:224-319`）。 |
| 大盘实时资金流分时 | **不可替代** | 同上（`fundflow.py:396-444`）。 |
| 创业板指数权重（中证网） | **不可替代** | 指数编制方数据，tdx 无（`fundflow.py:722-754`）。 |
| 可转债↔正股映射（东财/akshare/同花顺） | **部分替代（待确认）** | tdx 可能有转债行情，但正股映射与上市日字段需验证（`cb_fetcher.py:96-197`）。 |
| 可转债日 K | **部分替代** | tdx 若有债券 K 线可替换腾讯/东财，但成交额口径需核对（`cb_fetcher.py:271-326`）。 |
| 股票列表/交易所代码表 | **部分替代** | tdx 可取证券列表，但退市标记、688 专项体检逻辑需重建（`fetcher.py:509-600`）。 |
| 交易日历 | **部分替代** | 可由 tdx 交易日数据推导，但节假日权威性不如交易所（`fetcher.py:891-943`）。 |
| 自由流通股本（东财 F10） | **待确认** | 取决于 tdx F10 是否含 `FREELIQCI_SHARES`（`fetcher.py:1110-1176`）。 |
| 盘口异动/昨涨停表现（东财 push2ex） | **部分替代** | tdx 行情可重算昨涨停，但异动类型/次数等加工字段无（`market_live.py:142-306`）。 |
| 热榜（同花顺/东财/淘股吧） | **不可替代** | 属平台人气数据（`rank_fetcher.py:63-199`）。 |
| 美股行情（腾讯 us） | **不可替代** | tdx 面向 A 股（`usmarket.py`）。 |
| 加密行情（CoinLore/Gate.io） | **不可替代** | 完全不同市场（`crypto.py`）。 |
| socks5 代理池 | **不可替代** | 与数据内容无关，是网络出口策略（`proxy_pool.py`）。 |

小结：tdx 可以替换**部分 A 股行情/K 线/分时/证券列表**这条底层链路，但**不能**替代同花顺事件源、资金流、热榜、资讯、美股/加密，以及大部分「已加工」字段。迁移时应把 tdx 定位为 `Quote/Kline/Instrument` 能力的一个 Provider，而不是整体替换。

## 8. 迁移到 Go 的接口设计建议

按能力拆分 `marketdata` 包，避免一个万能 Provider：

```go
type QuoteProvider interface {           // 腾讯 / tdx / 东财
    Quotes(ctx context.Context, codes []string) (map[string]Quote, error)
}
type KlineProvider interface {           // 腾讯 / tdx / thsdk
    DailyKline(ctx context.Context, code string, start, end time.Time) ([]Bar, error)
}
type IntradayProvider interface {        // 腾讯 / 东财
    Intraday(ctx context.Context, code string) (Intraday, error)
}
type LimitPoolProvider interface {       // 东财 push2ex
    LimitPools(ctx context.Context, day string) (LimitUp, Break, LimitDown []Row, err error)
}
type InstrumentProvider interface {      // 交易所 / tdx
    Universe(ctx context.Context) ([]Instrument, error)
}
type FundFlowProvider interface {        // 东财 / 财联社
    SectorSnapshot(ctx context.Context, biz string) ([]SectorFlow, error)
    RealtimeFlow(ctx context.Context) ([]FlowPoint, error)
}
type EventProvider interface {           // thsdk：龙虎榜/异动/人气/历史事件
    MarketChanges(ctx context.Context, limit int) ([]Event, error)
    PopularityRank(ctx context.Context, limit int) ([]RankItem, error)
    LimitEvents(ctx context.Context, code string, year int) ([]PoolRow, error)
}
type HotRankProvider interface {         // 同花顺/东财/淘股吧
    HotRank(ctx context.Context, source string, limit int) ([]RankItem, error)
}
```

组合与降级用显式的链路（如 `ChainKlineProvider{txAK, txFq, thsdk}`），每层返回「无数据」而非吞异常，并统一日志。

### 关键设计点
1. **Context 传播**：所有网络调用接收 `context.Context`，用 `WithTimeout` 实现原 `hard_timeout`/默认 timeout（`fetcher.py:34-66`、`fundflow.py:179-207`）。
2. **重试器**：`retry` 中间件，硬上限 3、指数退避 + jitter（`fetcher.py:78-94`）。
3. **熔断/冷却**：用 `golang.org/x/sync/singleflight` + 自定义 breaker，或成熟库（引入前按 AGENTS.md 第 10 节评估）。
4. **units**：金额统一「元」或「最小货币单位」，时间统一东八区/UTC 明确约定（原多处 ×1e4/×1e8，`rank_fetcher.py:341-345`）。
5. **幂等落库**：Repository 层用 upsert 主键 `(date, code)`，与 `fetch_meta` 标记组合（`store.py:65-89,1833-1839`）。
6. **配置**：映射 `[network]` 到 Go 配置结构（`fetch_retry/fetch_timeout/ff_budget/ff_breaker_fails/ff_breaker_cooldown`）。
7. **代理**：`http.Transport.Proxy` 或 `golang.org/x/net/proxy` + socks5，实现原直连→sticky→轮转→冷却。

## 9. 风险清单

1. **数据语义漂移**：Python 动态类型与 `None`/NaN/空串混用，Go 需明确指针与 `sql.Null*`（`fetcher.py:121-128`、`rank_fetcher.py:283-294`）。
2. **字段下标强耦合**：腾讯 `~` 分隔字段下标散落多处，Go 迁移应集中解析并加单元测试（`rank_fetcher.py:246-280` 已是唯一解析点，需保持）。
3. **单位不统一**：万元/亿元/手/股在不同源混用，`_normalize_volume` 靠启发式判断量纲（`fetcher.py:730-758`），迁移易错。
4. **非交易日/停牌歧义**：三源全空无法区分原因，需保留原日志语义（`fetcher.py:879-887`）。
5. **东财整站被限**：海外部署常见，必须保留财联社/同花顺降级链（`cb_fetcher.py:165-197`、`fundflow.py:322-393`）。
5. **thsdk 是 native SDK**：Go 无等价物，可能需保留 Python 侧进程或改用 tdx+自算（`thsdsource.py:52-134`）。
6. **akshare 兼容层消失**：Go 不再有该依赖，但原「新旧接口名」差异对应上游字段变化，需为新客户端锁定字段契约（`akshare_compat.py:26-33`）。
7. **代理稳定性**：代理来自公开列表，节点质量不可控，需保留冷却/sticky 语义（`proxy_pool.py`）。
8. **交易日历权威性**：Go 侧若改由 tdx 推导，需与交易所数据校验（待确认）。
