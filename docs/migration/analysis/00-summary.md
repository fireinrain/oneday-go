# 00 · 原项目总体理解（四份深度分析汇总）

> 分析对象：`fight-for-stock`（Python / FastAPI）→ 目标：Go / Echo v5。
> 明细见同目录 `01-infra-data.md`、`02-market-data.md`、
> `03-strategy-auction-review.md`、`04-routers-features.md`。
> 本文件只做跨子系统的汇总与迁移结论，不重复细节。

## 1. 系统全貌

一个 A 股量化复盘与选股工具：每日抓取涨停/炸板/跌停池与行情，计算情绪周期、
板块生态、资金流、竞价评分，运行 9 套选股策略并回测 T+1/T+2 收益，
再提供跟踪池、模拟游戏、组合、日记、报告、玄学、国家队持仓等页面。

- 后端约 2.87 万行 Python（`backend/app`），24 个路由文件、约 150 个端点。
- 生产库为 SQLite，实测约 1.8GB，`daily_kline` **1024 万行**。
- 前端约 1.94 万行 Vue 3 + TypeScript（19 个视图，API 客户端 2017 行）。
- 运行时：nginx → uvicorn（FastAPI）+ Redis；后台 7 组 daemon 线程。

## 2. 数据层是迁移的核心

- **48 张表**（迁移基线同），主键几乎全是字符串；金额/价格为 `REAL` 浮点。
- 大表：`daily_kline`（1024 万行）、`hot_rank_snapshot`（8.3 万）、
  `call_auction_snapshot`（3.7 万）、`strategy_pick_perf`（6.8k）、
  `limit_up_pool`（2.2 万）、`sector_fund_flow`（1.1 万）。
- **物化汇总表**：`kline_year_stat` / `kline_year_code_cnt` 是为了避免在读路径上
  对 `daily_kline` 做 `GROUP BY substr(date,1,4)` 全表扫描。该聚合曾把全站打挂。
- **`meta` 表是调度幂等的核心**：键 `fetch:{kind}:{date}`。Go 端若与旧实例共用库，
  必须识别已有标记。
- 原项目**没有版本化迁移**：启动时 `create_all` + 幂等加列/删索引/删表。
  我们已建立基线 + 版本化迁移（D-011），但必须以实际生产库核对
  （报告中指出库里有 `tables.py` 未登记的 `cls_industry_board_snapshot`）。
- **SQLite 运行参数必须一致**：WAL、`synchronous=NORMAL`、`busy_timeout=30000`、
  按可用内存收敛 page cache / mmap / 连接池。我们已对齐前三项。
- **两套「交易日」语义**：`trading_dates()`（有涨停池数据的日期）与
  `trade_calendar`（真实开市日）不可混用。
- 写库只用 `conn_scope`（commit/rollback/close）；循环写入用批量 upsert。
  任何手写 `try/finally close` 都会在异常时持写锁。

## 3. 运行时与后台任务

- 7 组调度器：日更（15:25，可跑 20 分钟以上）、热榜（9:55–22:30 每 25 分钟）、
  代理（30 分钟）、回补（5s 轮询）、国家队同步（02:00）、集合竞价（9:26–9:29 每 20s）、
  可转债重扫（01:00 后）。
- 日更失败有**当天重试**（900s × 最多 3 次，仅秒级步骤）；`daily` 标记最后才写。
- 所有任务都是 daemon 线程，**没有关闭钩子**；Go 端必须显式用 `context` 取消并等待。
- 多实例部署会重复执行任务（SQLite 只串行化写入，不阻止重复抓取）。

## 4. 外部数据源：tdx 能替代什么

原项目有 28 个外部源（akshare、同花顺 thsdk、腾讯、东财、财联社、淘股吧、微博、
CoinLore/Gate、代理列表等），并有多级降级链与熔断/预算控制。

`injoyai/tdx` 源码核对后的能力：盘口、日/周/月/分钟 K 线、分时、分时成交、
集合竞价、代码表、指数、除权除息因子（`GetGbbq`）、财务信息、F10、板块成分、
行业归属、个股资金统计（`GetTdxStat`）、新股申购、扩展行情。

| 类别 | tdx 结论 |
|---|---|
| A 股行情 / K 线 / 分时 / 指数 / 代码表 / 行业 / 除权因子 | **可替代或部分替代**（字段口径需映射） |
| 涨停/炸板池、涨停原因、龙虎榜异动、热榜人气 | **不可替代**（加工数据或平台独有） |
| 板块资金流、大盘实时资金流、创业板权重 | **不可替代**（东财/财联社/中证口径） |
| 美股、加密、代理池 | **不可替代**（不同市场/网络出口） |
| 同花顺历史涨停事件 | **不可替代**（可尝试用日线 + 规则重算，需验证） |

结论：tdx 是 `Quote/Kline/Instrument/AdjustFactor` 等能力的首选 Provider，
而不是整体替换。业务模块必须依赖能力接口，并保留其他源的适配器。

## 5. 业务计算口径（必须冻结）

- **成本**：佣金万 2.5 双边、印花税 0.05% 卖出、过户费 0.001% 双边、
  滑点 0.1% 双边 → 买入 0.126%、卖出 0.176%、往返 **0.302%**。
  `execution.py` 是唯一口径来源，选股统计与回测必须共用。
- **涨跌停幅度**：仅 300/301/688/689 为 20%，其余 10%；ST **不降档**。
- **情绪周期 `classify_cycle`**：退潮优先（跌停≥12 / 封板率<55 / 涨停<25 /
  成交额环比≤-2000），主升（涨停≥45 且封板率≥65 且跌停≤6 且最高板≥4），
  发酵（≥35 / ≥60 / 跌停≤12），否则震荡。
- **策略窗口相关性**：所有策略的截断是 `top_n * len(dates)`，
  且必须用 `(上一交易日, d]` 窗口并按 `date==d` 过滤。改成「每日独立 top_n」
  会改变选股集合。
- **回测**：T 收盘信号 → T+1 买入（竞价开盘或尾盘）→ T+2 卖出；
  封死涨停判定以**信号日收盘**为基准；净值曲线为**逐日等权**。
- **跟踪池**：`watching → pulling_back → ready → entered → exited/expired`；
  常量 `MAX_TRACK_DAYS=7`、缩量 0.65、最大回调 -15%、止损 -5%、盈亏比 2、
  移动止损 8%/3%；凯利为半凯利、上限 30%。
- **AQS v2**：竞价信号 60 + 历史趋势 40 − 风险 ≤40，固定分母 0~100；
  缺失维度用中位数先验或 0.5；区间左闭右开，NaN/inf 返回 None。
- **竞价入库窗口**：行情时间必须 09:25:00–09:29:59；9:30 后成交量变全天累计，
  绝不能入库。
- **pick_perf**：四种组合 `r_oo/r_oc/r_co/r_cc`；T+1 一字封死则净收益置空且
  `untradable=1`；汇总必须用 `COALESCE(untradable,0)=0`。

## 6. 认证与 API 契约

- 9 个权限点、3 个角色；PBKDF2-SHA256 20 万轮；会话只存 token 的 sha256，7 天；
  旧版稳定 token 仍识别为虚拟 super_admin。**我们已按此实现**。
- 响应信封 `{code,message,data}`；分页 `{items,pagination{page,page_size,total,pages}}`；
  HTTP 状态码即业务码，message 为中文。
- 日期格式不统一：`YYYYMMDD`（多数）、`YYYY-MM-DD`（report/xuanxue 日历）、
  `YYYYMM`（月历）；迁移必须逐接口写进契约。
- 后台任务统一「提交 → `task_id` → 轮询」，任务池在进程内存、TTL 2 小时、单 worker 假设。

## 7. 已发现的安全缺口（迁移时应修复，但需记录兼容性）

1. CORS 全开（`allow_origins=["*"]`）。
2. `POST /api/hot-rank/capture` 无鉴权却是写操作。
3. 公开日 K 的管理员判断只认旧固定 token，新会话 token 可能不触发补抓（待确认）。
4. 生产配置里管理员默认密码为占位值，必须在部署时覆盖。
5. 前端预警判定与数据都在 localStorage（设计如此，非漏洞，但多标签页依赖租约）。

## 8. 对我们已建 Go 工程的影响

已符合项：响应信封、分页结构、错误处理分层、PBKDF2/会话/权限点、
SQLite WAL + busy_timeout=30000 + 不启用外键、基线迁移与旧库登记。

需要补的横切能力（按依赖顺序）：

1. **Redis 缓存层**：TTL 表、按前缀失效、30s 熔断、single-flight。
   原实现的位置参数不进 key 是缺陷，Go 端应修复并接受一次缓存全失效。
2. **后台任务框架**：`context` 管理、任务 ID 与轮询契约、进程内 TTL 池；
   多副本时换 Redis/DB。
3. **调度器框架**：日更、热榜、代理、回补、同步、竞价、可转债重扫；
   必须处理「多实例重复执行」。
4. **Repository 基础设施**：upsert（按冲突键与列名分组）、批量写、
   事务 scope、白名单表名。
5. **交易日服务**：两套语义分开命名（PoolDates vs TradeCalendar）。
6. **数据源能力接口**：把 `marketdata.Provider` 拆成
   Quote/Kline/Intraday/Instrument/AdjustFactor 等小接口 + 降级链。

## 9. 建议的迁移优先级

- **P0 基线**：缓存、任务、Repository/upsert、交易日服务、数据源接口拆分。
- **P1 只读低耦合**：xuanxue（纯本地确定性）、report、review、
  indices/sentiment/usmarket/crypto/live/hot-rank 的 GET、fundflow 只读端点。
- **P2 强依赖数据层**：watchlist/zengzt/cb-volume、diary、portfolio/game、
  track/backfill/data、strategy/backtest、nationaltm（单列迁移线）。
- **P3 前端**：Vue 3 + TypeScript 重建，逐页对照。

## 10. 已确认的迁移边界

- 迁移期 Go 与 Python **共用 SQLite 与 Redis**（D-012）。
- 生产数据库**默认 SQLite**（D-013；D-030 修订为同时支持 PostgreSQL / MySQL）。
- 部署形态为**单实例**（D-014）。
- 安全缺口**在 Go 版直接修正**（D-015）。
