# 北交所 / 北证 / 新三板排除规则（硬性数据边界）

> 生效日期：2026-12-28
> 用户硬性要求：oneday-go 全系统**不处理任何北交所股票，也不处理任何北交所/北证/新三板内容**。
> 本文档是数据边界与实现约束的权威说明；如与其他文档或历史实现冲突，以本文档为准。

## 1. 范围与判定口径

### 1.1 股票代码

统一识别包：`backend/internal/shared/stockcode`。

以下代码视为排除对象（`IsExcludedCode` / `IsBeijing` 返回 true）：

| 形态 | 说明 |
|---|---|
| `4xxxxx`、`8xxxxx`、`92xxxx`（6 位） | 北交所 / 原新三板 / 新北交所代码前缀 |
| `BJxxxxxx`、`BSE....`、`xxxxxx.BJ`、`xxxxxx.BSE` | 显式带北交所市场标识的前后缀 |
| `market` 字段为 `bj` / `bse` / `beijing` / `北交所` / `北证` | `IsBeijingMarket` |

`Normalize` 会去掉空白、`SH/SZ/BJ/BSE` 前后缀及 URL 编码，只接受 6 位数字；无法规范化时 `IsExcludedCode` 仍按显式 `BJ/BSE` 标识判断。

### 1.2 指数

指数接口仅允许 `modules/indices.Indexes` 白名单中的沪深主要指数；`899050`（北证 50）等北证/北交所指数以及所有非白名单指数均被拒绝（HTTP 400），不再按 `sh`/`sz` 猜测前缀。

### 1.3 文本内容

`ContainsBeijingText` 识别：`北交所`、`北证`、`新三板`、`北京证券交易所`、`BSE`、`Beijing Stock Exchange`（大小写不敏感）。为减少误伤，未把单独“北交”列为关键词。

前端口径与后端一致：`web/src/utils/stockScope.ts` 与 `web/src/utils/wencaiQuestion.ts`。

## 2. 全链路处理要求

系统在任何链路中都不得采集、入库、查询、展示、处理、参与策略/问财/订阅/组合/游戏/跟踪/国家队/热榜/竞价/自选/资金流等北交所内容：

1. **输入前端直接提示**：问财问句、股票代码输入、手动自选、组合交易、模拟游戏代码等，前端提交前识别并明确提示 `系统已按规则排除北交所/北证/新三板股票及内容，请使用沪深股票或移除相关条件。`，不静默改写。
2. **后端最终拦截**：即使绕过前端，服务层与 Store 仍拒绝或过滤；写路径过滤后空集不写入，读路径统一剔除，避免历史数据泄漏。
3. **数据源过滤**：行情、日线、涨停池/炸板池/跌停池、热榜、异动、新闻电报、可转债对应正股、通达信/腾讯/同花顺/东财等适配器均在源头过滤或拒绝北交所代码。
4. **计算与统计**：复权因子、K 线批量、收益/回测、竞价、玄学、策略选股、问财订阅选出/表现、国家队持仓与历史成本、组合公司行动与行情、资金流排行榜等不得出现北交所行；SQL 统一使用 `stockcode.SQLNotExcluded(column)` / `store.notExcludedSQL(column)`。
5. **问句与订阅**：问句包含北交所/北证/新三板/北证指数等文本时直接拒绝；历史收藏/订阅/运行结果中的北交所内容读取时隐藏或跳过；已存在的北交所问句订阅不再执行。
6. **第三方内容**：原“全网热度列表”同源 iframe 代理加载的是不受控第三方聚合页，无法保证不含北交所内容，**已停用**：前端入口移除，`/api/hot-rank/heat-list` 与 `/api/hot-rank/heat-proxy/*` 统一返回 410，不再向第三方发起任何请求；同时移出匿名白名单（需登录，且不再装配第三方客户端）。

## 3. 存量数据库边界

- 代码层面以**读过滤 + 写拒绝/过滤**为主，覆盖所有新增和存量入口；不依赖本地空库做结论。
- 历史生产库中可能仍存在北交所旧记录（如 `daily_kline`、`stock_list`、`hot_rank_snapshot`、`nt_*`、`watchlist`、`portfolio_*`、`auction` 等）。系统当前不会把这些行返回给用户，也不会基于它们生成新策略结果或新写入。
- **线上物理清理入口**：用户已明确要求提供线上清理能力，入口位于「数据管理 → 本地状态 → 数据备份右侧的『清理北交所』按钮」，仅超级管理员（`adminMW` / `user:manage`）可见可用；`POST /api/data/purge-beijing` 只负责启动后台任务并立即返回 `task_id`，`GET /api/data/purge-beijing/:task_id` 轮询进度（`running/done/failed/cancelled`、`progress`、`stage`、清理明细与告警）。同一时间只允许一个清理任务，重复点击返回同一个 `task_id`；任务绑定应用 root Context，服务关闭时会取消并等待退出。
- **清理实现**：`store.PurgeBeijingDataWithProgress(ctx, progress)` 动态读取当前 schema，在单个事务内按“子表先删”顺序删除北交所/北证/新三板相关行：
  - 股票/行情/统计：`daily_kline`、`adj_factor`、`stock_list`、`limit_up_pool`、`break_pool`、`limit_down_pool`、`market_snapshot`、`hot_rank_snapshot`、`stock_industry`、国家队 `nt_*`（`ts_code`）、`bank_rsi_daily`、竞价、回测/选股/策略表现等带股票代码或名称文本的表；
  - 游戏、跟踪、自选：先删子表 `game_step`/`game_trade`/`game_bar`、`track_daily`、`watchlist_group_item`，再删 `game_session`/`track_pool`/`watchlist`；
  - 问财：先删订阅入选与运行记录，再删问句/名称含北交所文本的订阅及收藏；
  - 板块/可转债：`sector_fund_flow`、`sector_fund_flow_cls`、`cls_industry_board_snapshot` 不按板块自身 `code` 删除，只按领涨股代码与名称文本清理；`cb_volume_pool` 只按正股 `stock_code`/`stock_name`/`name` 清理；
  - 明确不删除：`users`、`auth_session`、`diary`、`portfolio`、`watchlist_group`、`trade_calendar`、`market_amount`、`portfolio_nav`、`backtest_runs`、`meta`、`schema_migrations`（用户私有内容与聚合账本不改写）；
  - **查询优化**：代码列优先使用原始列的索引友好前缀范围条件（`4/8/92`、`BJ/BSE` 前缀，无 `TRIM/UPPER`、无前导模糊匹配）并拆分为独立 DELETE；名称/问句文本单独清理；小于 20 万行的小表再补一次 `TRIM/UPPER`/后缀脏数据兜底，避免对千万行 `daily_kline` 做二次全表扫描；
  - **汇总重算**：仅当本次删除了 `daily_kline` 行或 `kline_year_code_cnt` 仍有北交所残留时才重算 K 线年度统计；`RefreshKlineYearStat` 改为一次 `(year, code)` 聚合 + 日期索引枚举交易日，减少一次全表聚合；随后重建 `call_auction_daily_stat` 并更新 `pick_perf_snapshot` 计数；清理任务结束后失效 `api:` 前缀缓存；删除已提交但汇总重算失败时返回 `warnings` 告警而非误报清理失败。
- **执行建议**：物理清理不可恢复，线上执行前请先使用同面板「数据备份」。本地验证使用 `go test ./internal/store -run TestPurgeBeijingData -v`、`go test ./internal/modules/dataadmin -run TestPurgeManagerAsync -v`（SQLite 内存库）；生产库实际执行仍需操作者在页面确认。

## 4. 关键实现位置

- 统一识别与 SQL 谓词：`backend/internal/shared/stockcode/stockcode.go`（单测 `stockcode_test.go`）
- Store 公共过滤：`backend/internal/store/stock_scope.go`；各 store 文件（`pool`、`track`、`dataadmin`、`health`、`hot`、`portfolio`、`predictor`、`klinebatch`、`adjust_factor`、`pickperf`、`game`、`watchlist`、`nationaltm`、`auction`、`fundflow`、`cbvolume`、`backfill`、`yesterday` 等）
- 数据源：`platform/marketdata/{eastmoney,tencent,hithink,tdx,thsweb,klinefill}`
- 业务模块：`modules/{hotrank,live,strategy,wencai,portfolio,watchlist,game,track,nationaltm,auction,backtest,indices,xuanxue,cbvolume,zengzt,fundflow}`
- 前端：`web/src/utils/stockScope.ts`、`web/src/utils/wencaiQuestion.ts`、`WencaiPick.vue`、`WencaiFavorites.vue`、`WencaiSubscriptions.vue`、`Game.vue`、`Watchlist.vue`、`Portfolio.vue`、`HotRank.vue`
- 停用代理：`backend/internal/transport/http/handlers/hotrank/heatlist_proxy.go`

## 5. 新增功能检查清单

新增任何行情源、接口、表、策略、页面或第三方嵌入时，必须确认：

- [ ] 没有直接绕过 `stockcode` / `store.notExcludedSQL` 的股票代码查询或写入；
- [ ] 前端输入在提交前提示并拦截北交所内容或代码；
- [ ] SQL 过滤覆盖读取、分页 total、计数、统计汇总；
- [ ] 第三方页面/接口无法保证不含北交所内容时，不接入系统；
- [ ] 对应单测覆盖至少一个北交所代码/问句样本，原有测试样本不依赖北交所数据。
