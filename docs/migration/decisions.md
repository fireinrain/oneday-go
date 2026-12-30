# 迁移决策记录

> 每条决策记录：背景、选择、替代方案、影响。新的重要决策追加在末尾。

## D-001 Go 后端放在 `backend/`

- **背景**：原项目为 `backend/`（Python）+ `web/vite-app/`（Vue）。
- **选择**：新仓库保持 `backend/`（Go 模块）与未来的 `web/`（Vue）分离。
- **替代方案**：Go 模块放仓库根目录。
- **影响**：与 `DESIGN.md` 的参考结构一致；`go` 命令需在 `backend/` 下执行，
  Makefile 已封装。

## D-002 HTTP 框架固定 Echo v5

- **背景**：项目规范要求 Echo v5。
- **选择**：`github.com/labstack/echo/v5` v5.5.0；Handler 签名为
  `func(c *echo.Context) error`（v5 的 Context 是结构体指针）。
- **替代方案**：net/http + chi（被规范否决）。
- **影响**：不得混用 Echo v4 的接口式 Context 写法。

## D-003 SQLite 驱动使用 `glebarez/go-sqlite`

- **背景**：首选数据源 `injoyai/tdx` 内部链接了 `glebarez/go-sqlite`，
  它向 `database/sql` 注册驱动名 `sqlite`。若同时链接 `modernc.org/sqlite`
  （同样注册 `sqlite`），进程启动即 panic：
  `sql: Register called twice for driver sqlite`。
- **选择**：复用 `glebarez/go-sqlite`（纯 Go，无 cgo），不引入第二个同名驱动。
- **替代方案**：
  - `mattn/go-sqlite3`（需 cgo）；
  - `ncruces/go-sqlite3`（驱动名 `sqlite3`，但引入 wasm 运行时）；
  - 隔离 tdx 到独立进程（运维复杂）。
- **影响**：`glebarez v1.22.0` 依赖较旧的 `modernc.org/sqlite` API，而模块图
  中可能解析到更新的 modernc 版本；已在 `known-issues.md` 记录，需持续回归。
  若未来 tdx 去掉该依赖，可重新评估。

## D-004 行情数据源首选 `injoyai/tdx`

- **背景**：用户明确要求优先使用通达信协议库；原项目使用 akshare、thsdk、
  腾讯、东财等多个源。
- **选择**：定义 `marketdata.Provider` 接口，`platform/marketdata/tdx`
  为首个实现；其他源只在 tdx 不覆盖或不可用时作为兜底适配器。
- **替代方案**：直接照搬 akshare（Go 无等价库）。
- **影响**：业务模块只依赖接口，便于降级、替换与测试；tdx 覆盖盘口、
  K 线、分时、竞价、财务、F10、板块、行业、除权因子、资金流等能力。

## D-005 保留统一响应信封

- **背景**：前端与外部调用方依赖 `{code, message, data}`。
- **选择**：`shared/httpx` 提供相同的信封与分页结构；错误码默认等于
  HTTP 状态码，成功为 0。
- **替代方案**：改用 RFC 9457 Problem Details（会破坏兼容性）。
- **影响**：所有 Handler 必须通过 `httpx` 输出，不允许自定义错误 JSON。

## D-006 配置：TOML + 环境变量覆盖

- **选择**：`configs/config.toml` + 环境变量；环境变量优先级最高，
  相对数据目录以配置文件目录为基准（与原项目一致）。
- **影响**：容器部署只需覆盖环境变量。

## D-007 认证迁移保持密码哈希兼容

- **背景**：`users` 表存 `pbkdf2_sha256$iter$salt$hash`。
- **选择**：Go 端使用 `crypto/pbkdf2`（或 `golang.org/x/crypto`）+ `hmac`
  校验同一格式，保证新旧系统共享数据库时用户无需重置密码。
- **影响**：认证模块迁移前不得修改 `users` / `auth_session` 表结构。

## D-008 策略使用接口 + 注册表

- **背景**：原项目 `strategy/registry.py` 用字符串分发 9 套策略。
- **选择**：Go 端定义 `Strategy` 接口（`Name`、`Modes`、`Run(ctx, req)`），
  通过显式注册表装配；新增策略只实现接口并注册，不修改分发逻辑。
- **影响**：便于单测与并行回测。

## D-009 后台任务由单一进程管理

- **背景**：原项目用多组线程调度（日更、热榜、代理、回补、同步、竞价、可转债）。
- **选择**：Go 端在 `internal/jobs` 中使用 `context` 管理的任务组，
  统一启动/优雅停止与可观测性；必要时用 `robfig/cron` 规划时间。
- **影响**：多实例部署时需要防重复执行（数据库锁或单实例约束），
  迁移时必须在文档中说明。

## D-010 前端使用 TypeScript

- **背景**：原前端为 Vue 3 + TypeScript；用户确认新前端保持 TypeScript。
- **选择**：Vue 3 + TypeScript（ES Modules、`<script setup lang="ts">`），类型集中在 API 契约与组件边界，避免滥用 `any`。
- **影响**：与现有前端语言一致，迁移页面时可直接复用类型定义与 API 客户端结构。

## D-011 数据库基线与迁移执行

- **背景**：原库由 SQLAlchemy `create_all` 管理，没有版本化迁移。
- **选择**：
  - `0001_baseline.sql` 是从生产同构库导出的完整 schema 快照（不含数据）；
  - `schema_migrations` 记录版本；
  - 对已存在 `meta` 表的旧库，基线只登记不执行，避免重复建表；
  - 之后的迁移在独立事务中执行，已发布文件不可修改。
- **替代方案**：goose / golang-migrate（功能更全，但当前需求简单，标准库实现更可控）。
- **影响**：新旧系统可共用同一 SQLite 文件；结构变更必须新增编号迁移并审查。

## D-012 迁移期共用 SQLite 与 Redis

- **背景**：需要灰度、行为对照与平滑切换。
- **选择**：Go 版与 Python 版共用同一 SQLite 文件与同一 Redis 实例。
- **影响**：
  - 必须识别旧 `meta` 标记（`fetch:{kind}:{date}`），避免重复跑日更；
  - 缓存 key 语义要兼容旧实例；修复「位置参数不入 key」会带来一次缓存全失效，
    需在切换窗口接受；
  - 所有写库逻辑必须兼容旧系统，不得擅自改字段语义；
  - WAL / busy_timeout / 不启用外键等参数必须一致（已对齐）。

## D-013 生产数据库继续使用 SQLite

- **背景**：现有生产库约 1.8GB，SQLite 单写者模型在单实例下足够。
- **选择**：不迁移到 MySQL/PostgreSQL；`database/sql` 抽象保留，但不实现其他方言。
- **影响**：`STOCK_DATABASE_URL` 的非 SQLite 值会返回明确错误；
  连接池、WAL、备份策略围绕 SQLite 设计。
- **替代方案**：MySQL / PostgreSQL（多副本或更高并发时再评估）。

## D-014 单实例部署

- **背景**：原系统同样是单实例。
- **选择**：Go 版按单实例设计；后台任务与调度使用进程内状态 + `meta` 标记幂等。
- **影响**：不引入分布式锁；若未来要水平扩展，需要重新设计任务池与调度
  （见 known-issues）。

## D-015 安全缺口在 Go 版直接修正

- **背景**：原系统 CORS 全开、`POST /api/hot-rank/capture` 无鉴权、
  公开日 K 的补抓判断只认旧固定 token。
- **选择**：Go 版直接修正：
  - CORS 使用显式允许来源（开发可用 `*`，生产必须配置）；
  - `capture` 等写操作要求相应权限点；
  - 日 K 补抓按真实主体权限判断，不再比较固定 token。
- **影响**：与原系统存在有意的行为差异，需在前端与部署文档中记录。

## D-017 修复电报分页重复请求（经用户批准）

- **背景**：原 `fetch_telegraph` 在 `pages>1` 时没有把上一页游标写回
  `last_time`，每页都请求同一批数据，返回重复条目（K-020）。
- **选择**：Go 端每页结束后用 `sort_score` 游标更新 `last_time`；
  不改动原 Python 项目。
- **影响**：`pages=1` 时与 Python 完全一致；`pages>1` 时 Go 返回真实分页结果，
  属经批准的有意差异。

## D-018 同花顺两端保留 503

- **背景**：`/api/live/ths/changes`、`/ths/popularity` 依赖 thsdk 原生库，
  Go 无法加载；tdx 也没有等价能力（见 `analysis/05-ths-alternatives.md`）。
- **选择**：保留两个路径，统一返回 `503` 与明确的中文提示。
- **替代方案**：东财人气榜替代（来源语义会变）、Python sidecar（需保留 Python 运行时）。
- **影响**：功能暂缺但不误导；前端已有 503 处理分支。

## D-019 修复日记导入时标签行被最后一节吞掉（经用户批准）

- **背景**：原 `_parse_raw_import` 的 section 正则只在下一个小节或 `---` 处终止，
  标签行（`标签：...`）会被并入最后一个已解析的小节（常见是 `plan` /
  `trade_note` / `reflect`）。
- **选择**：Go 端把标签行也作为终止符（md 与 txt 均处理全角/半角冒号）。
- **影响**：与原系统存在经批准的有意差异；重新导入自己导出的 md/txt 时
  各小节不再混入标签行。

## D-020 修正 track purge 的删除顺序

- **背景**：原实现先删 `track_daily`，再按同一组条件删 `track_pool`。
  「空头排列」条件依赖 `track_daily` 的最新一根，明细删除后条件不再成立，
  该行会在本次 purge 中残留。
- **选择**：先查出命中的 ID 集合，再在同一事务里按 ID 删除明细与主表。
- **影响**：purge 结果更符合其文档描述；`by_rule`/`total` 统计口径不变。
- **替代方案**：严格复刻原顺序（会保留已知缺陷）。

## D-021 外部抓取链路采用 Go 重建（方案 A）

- **背景**：`data/fetch`、`data/today`、`nt/sync*` 等依赖未迁移的抓取源（K-024）。
- **选择**：在 Go 端直接对接东财/腾讯等 HTTP 源重建抓取链路；
  同花顺独有数据（盘面事件、人气榜）维持 D-018 的 503。
- **替代方案**：保留受限 Python sidecar（数据完全一致，但需两套运行时）；
  混合方案（仅同花顺数据走 sidecar）。
- **影响**：单一 Go 运行时；非官方接口的字段解析需要持续维护。
- **进展**：东财涨停/炸板/跌停三池抓取已实现（字段映射已与生产库核对），
  池数据写库与存在性查询已就绪；`data/fetch`、`data/today` 端点仍在接入。

## D-016 ~~后台任务采用 asynq~~（已撤销）

- **原方案**：使用 `hibiken/asynq`（Redis）替代进程内任务池。
- **撤销原因**：用户决定不额外引入 asynq，继续使用进程内任务池。
- **现行方案**：`internal/platform/tasks` 的 `Manager`（`Submit`/`Get`/`Wait`，
  结果 TTL 2 小时），与迁移前的 `tasks.py` 契约一致。
- **影响**：任务结果不持久化、不跨进程；单实例部署（D-014）下满足需求。
  asynq 依赖已从 `go.mod` 移除。




## D-022 K-022：保留 Go 的正确 zt_count

- **选择**：保留 Go 的真实涨停计数，不复刻 Python「恒为 1」的字典推导缺陷。
- **影响**：`xuanxue/calendar/month` 与 Python 输出不同（Go 正确）。

## D-023 K-023：修正分析引擎 prev_row（2026-12-27 修订）

- **原选择**：保持与 Python 一致（prev_row 只在最新行更新），变动分析恒为「首次观察」。
- **修订背景**：用户确认修复该原 Python 缺陷。
- **新选择**：Go 端每处理完一行即更新 `prev_row`，下一行可与之对比。
- **影响**：非首期记录的 `change_analysis` 从恒为「首次观察」变为真实的
  未变 / 增持 / 减持文案（含 60 日 VWAP 对比）；Python 原项目不改动。

## D-024 K-026：接受 today 的现状

- **选择**：`/api/data/today` 暂不补全市场快照与财联社涨停原因。
- **影响**：`up_reason` 与快照相关字段缺失，已记录。

## D-025 K-027：接受基本面字段现状

- **选择**：`nt/sync` 只写入现价与市值，PE/PB/ROE 等后续再补。
- **影响**：基本面衍生字段为空。

## D-026 K-028：实时资金流直连失败时降级 socks5 代理池（2026-12-25 修订）

- **原选择（2026-12-22）**：不迁移 socks5 代理池，只用 emdatah5 镜像与 push2 直连。
- **修订背景**：为与 Python 版保持一致，并提升东财限流/风控环境下的可用性；
  用户明确要求 Go 版也实现 socks5 代理池。
- **新选择**：移植 Python `app/proxy_pool.py` 到 `internal/platform/marketdata/proxypool`：
  - 节点来源：GitHub `HankNovic/ProxyClean` 的 `SOCKS5.txt`，只保留 `#cn` 节点，
    持久化到 Redis `proxy_pool:socks5_cn`（TTL 24h）；
  - **只在请求特定数据失败时作为 fallback**：目前只注入
    `eastmoney.Source.RealtimeCapitalFlow`；先直连 emdatah5 镜像，再直连 push2，
    全部失败或 `data` 为空后才依次尝试 socks5 代理（域名由代理解析，等价 `socks5h`）；
  - 代理顺序：上次成功的 sticky 节点（1 小时内）→ 列表轮转，跳过冷却节点；
    失败节点冷却 120 秒，候选最多 6 个；全部节点冷却中时重置一次冷却；
  - 定时刷新：`jobs.ProxyPoolJob` 每 30 分钟检查，距上次刷新超过 6 小时重拉
    （Go 调度器共 7 个 Job，与 Python 7 个线程对应）。
- **影响**：Go 端新增 1 个 Cron Job（`proxy`）；其它行情源保持直连，不经过代理；
  代理全部失败时返回错误，仍由上层回退缓存。

## D-027 大盘云图遮罩暂不动态化

- **背景**：目标元素位于跨域 iframe，父页面无法读取其 DOM/像素。
- **可选方案**：A. 后端反向代理并注入脚本按文本隐藏；B. 用容器查询单位做自适应遮罩。
- **选择（2026-12-22）**：暂时保持现有校准遮罩（em 微调），不做动态化。
- **影响**：若对方站点改版导致位置变化，需要重新校准坐标。

## D-028 akshare 相关缺口用 Go 移植库替代

- **背景**：部分数据源在原项目里经 akshare 获取，Go 侧没有现成实现。
- **选择**：对「无法直接实现」的后续任务，使用 `github.com/BlakeLiAFK/akshare`
  （Go 移植库，MIT）作为替代，而不是留成 503 / 未迁移。
- **补充**：若端点本身只是普通 HTTP JSON（例如同花顺可转债列表），优先用标准库直接移植，
  不引入整套依赖；该库同时作为参考实现和更复杂场景的备选。
- **影响**：新增 akshare 相关功能时，先查该库是否已覆盖，再决定是否引入依赖。

## D-029 K-036：回测 avg_pnl 保留 Go 的正确值

- **背景**：Python `compute_metrics` 的循环变量 `pnls` 遮蔽了交易列表，
  `avg_pnl` 实际只统计最后一天的样本（-0.28）。
- **选择**：保留 Go 的正确计算（总收益 / 笔数，本样本 2.01）。
- **影响**：该指标与 Python 输出不同；其余指标与逐笔交易完全一致。

## D-030 数据库方言架构（修订 D-013）

- **背景**：你明确希望以后能无缝迁移到 MySQL 或 PostgreSQL；D-013 当时选择了「只支持 SQLite」。
- **选择**：生产库暂时仍是 SQLite，但代码引入方言层（Dialect），按阶段支持 MySQL/PG：
  - 集中处理占位符（PG `?`→`$n`）、Upsert、标识符引用、`LastInsertId`、schema 探测与备份；
  - schema 按方言维护迁移集，并提供数据迁移/校验工具。
- **影响**：D-013 的「不实现其他方言」被修订；在 P2 之前仍只有 SQLite 可运行。
- **设计文档**：`docs/architecture/database-dialects.md`（含障碍清单、接口、兼容性矩阵、P1~P5 计划）。

## D-031 通达信库升级到 injoyai/tdx v2

- **背景**：v1.0.0 是接入时的版本；v2 是新的模块路径 `github.com/injoyai/tdx/v2`（v2.3.0），
  API 重新设计（`StConn`/`queries`、统一 `GetKline*`、`Close`），结果单位也改为规范化单位。
- **选择**：迁移到 v2，适配器对外契约（`marketdata` 接口与单位）保持不变。
- **验证**：先用 v1 记录黄金样本（Codes/Quotes/DailyKline/Range/IndexAmount），
  再用 v2 重跑并逐值比对，结果完全一致；v1 依赖已移除。
- **影响**：唯一改动点是 `platform/marketdata/tdx`；业务层通过接口隔离，无需修改。

## D-032 复权：原始日线 + 除权事件因子，展示默认前复权

- **背景**：`daily_kline` 一直存通达信原始价，没有复权因子；603596 在 2026-11-10 每 10 股转增
  4.2 股后原始价从 27.11 跳到 19.23，自绘 K 线出现 -29% 假跳空，区间统计/涨停标注/订阅收益失真。
- **选择**：
  - `daily_kline` 保持不复权，交易语义不变；
  - 新建 `adjust_factor` 按除权日保存 GBBQ XRXD 事件与单次仿射系数（`qfq_mul/qfq_add`），
    现金分红用仿射而非单一比例；
  - K 线接口 `adjust=qfq|hfq|none`，默认前复权；同时返回 `raw_kline`（含 `pre_close`）给涨停判断；
  - 日更任务在全市场日线刷新后，一次下载 `gbbq.zip` 全量替换因子；补线/查询命中时按 24h TTL 单只兜底；
  - 问财订阅「至今表现」把入选价折算到最新基准计算复权收益。
- **替代方案**：直接存一列前复权价（会破坏原始交易语义）；每天逐股调用 `GetGbbq`（约 5000 次/日，
  实测单次 ~54ms，成本高）；只用单一乘数因子（无法精确处理现金分红）。
- **影响**：新库 55 张表；回测/指标展示使用复权序列，实盘价格、涨跌停基准仍来自原始价 + 除权参考价。

## D-033 复权口径全局统一：长期收益/回测/指标用复权，组合/模拟交易维持原样

- **背景**：D-032 只覆盖了 K 线展示与问财订阅“至今表现”，但项目内还有 `pickperf`、回测、竞价验证、策略内部涨跌幅、自选均线、玄学涨幅、涨停跟踪等会直接比较跨除权日价格的地方，会因除权缺口产生假亏损/假涨停/假止损。
- **选择**：
  - 公共助手 `klineadjust.InBasis(price, baseDate, date, events)` / `FromBasis`：把任意日期的原始价换算到指定基准日价格轴，并支持逆变换；`AdjustRows` 同步调整 `vwap`。
  - 收益/回测/指标统一使用复权序列：`pickperf` 买卖价按买入日基准、回测 T+2 卖出价按买入日基准、竞价 T+1 退出收益率按 T 日基准、策略前复权 `AdjustedStore` + 原始 `day_pct`、自选均线/区间涨幅按最新日前复权、玄学昨收/技术指标/结算/5 日涨幅按各自基准复权。
  - 交易/涨跌停判断仍使用不复权原始价 + 除权参考昨收（`ReferenceClose`），不拿前复权价硬比涨跌停。
  - 涨停跟踪采用局部基准：建池/观察期以 `zt_date` 为基准；确认入场时把 `entry_price/entry_stop` 换算为入场日原始价并写入 `meta.basis_date`，持仓期后续日线用 `InBasis` 回到 `basis_date` 比较止损/止盈/移动止盈，手动退出价同样换算回基准保存。
  - `portfolio` 与 `game` 最初不做复权改造（2026-12-28 用户确认维持原样）；随后用户要求“portfolio 这个也要做复权处理”，`portfolio` 已按 D-034 落地公司行动账本；`game` 仍维持原样，暂不考虑送转调整持股数、配股扣款、现金分红入账。
  - `nationaltm`（国家队持仓）按复权口径补齐核心计算：`nt_market_data` 保持原始价；30/60/90 日 VWAP 换算到报告期基准，历史成本从 `first_buy_date` 基准换算到报告期基准；`curr_price` 仍存原始最新价用于展示和市值，盈亏率/状态/变动分析文案使用同基准比较。历史成本计算以连续持有段首个买入日为基准，买卖股数按送转/配股倍率折算。复杂规则在第三阶段暂记录于 K-051；2026-12-28 用户进一步要求完整处理，已按 D-035 补齐（送转/配股被动变化剥离、配股参与推定、现金红利税简化、旧档案自动回填与旧分析全量重建）。
- **替代方案**：全库直接写前复权价（破坏原始交易语义）；给组合/模拟交易增加公司行动账本（已调研并形成设计稿，但用户确认暂不实施）。
- **影响**：新增跨除权单测覆盖 `pickperf`、`backtest`、`auction`、策略适配器、自选均线、玄学 `kline5d`、跟踪 `RefreshEntered` 与 `Confirm/Exit`、国家队 `CalcSingleHolderAdjusted`/`RunAnalysis`/`RepairAnalysis`/`RunHistoryTrace`。历史 `picked`/`track_daily` 不自动回溯；旧无 `basis_date` 的跟踪记录保持原逻辑（K-050）。组合 `portfolio` 已按 D-034 实施公司行动账本；模拟交易 `game` 维持原样，见 `docs/architecture/corporate-action-ledger.md`。

## D-034 组合 portfolio 落地公司行动账本（送转/配股/分红）

- **背景**：2026-12-28 用户在完成国家队复权补齐后，明确要求“portfolio 这个也要做复权处理”。组合是交易账本，不能只把价格换成前复权，否则会出现股数不变、成本不变、市值腰斩/翻倍的错误；需按公司行动调整持股数、成本和现金。
- **选择**：
  - 新增迁移 `0005_portfolio_corporate_actions.sql`：`portfolio_position.opened_at` + `portfolio_corporate_action`（唯一键 `portfolio_id+code+ex_date`），三方言同步生成；新库 56 张表。
  - `portfolio.applyCorporateActions` 懒结算 + 会话前结算：`ex_date <= 生效日` 且 `ex_date > opened_at` 的事件按日期升序入账；交易前先结算到成交日再按原始价撮合；详情/交易/刷新/盘后 `portfolio_refresh` 触发补记，`adjust_factors` 在日更中先于组合刷新。
  - 规则：送转按 `round(股数×songzhuangu/10)` 加股、总成本不变；现金分红按含税简化计入现金和已实现（`dividend_income`）；配股默认自动足额参与，现金不足整笔放弃并记 `skipped`/`partial` 与原因，不透支。成交/估值仍用不复权原始价。
  - 公司行动事务写回持仓/现金/已实现并写流水；清空受影响持仓最新价促使下一次估值拉取除权后行情；`DeletePortfolio` 清理流水。
  - 详情接口新增 `corporate_actions`，指标新增 `dividend_income`，`realized` 含分红；前端 `Portfolio.vue` 新增公司行动流水表与累计分红展示。
- **替代方案**：仅在计算收益时把持仓价换前复权（与实际股数/现金不符）；做交易流水全量重放（影响历史交易 PnL 和净值，范围过大，本次不采用）。
- **影响**：组合跨除权日股数/现金/成本/盈亏正确；`game` 仍维持原样。已知边界见 K-052：不做历史全量重放；旧库 `opened_at` 回填为最早买入日，旧交易 PnL / 历史净值不回算，补录早期交易需注意，红利税/配股参与选择等简化。

## D-035 国家队 K-051 深度补齐：实际披露股数与公司行动感知净成本

- **背景**：第三阶段国家队复权把历史成本折算到 `first_buy_date` 基准，仍把披露股数的全部变化当成主动买卖，`total_shares`/`total_invest` 不是实际披露股数与原始现金，且旧 `nt_history_cost` 需手工全量回溯；用户在 2026-12-28 要求逐项解决。
- **选择**：
  - `nationaltm/adjust.go` 新增 `CalcSingleHolderSeries`：按披露报告期重建持仓；送转按比例自动加股且不增加成本；配股按 `p=clamp((本期披露股数-仅送转股数)/(足额配股后股数-仅送转股数),0,1)` 推定参与比例，被动股数计入 `PassiveDelta/RightsShares`，超出足额配股部分才计主动增持、低于仅送转部分计主动减持；主动增持按报告期 90 日 VWAP×0.95 估算，减持按移动平均净成本结转；间隔 >180 天重置持有段；首期无行情时标记 `CostKnown=false`，不伪造部分历史成本。
  - 现金分红处理：社保/汇金/证金/财政/国资/国家/政府/养老金/梧桐树/国新投资等长期国家队默认红利税 0%，其他机构默认 10%；税后分红冲减净成本，`holderEventsFor` 同步按持有人税率缩放 `Fenhong`、按推定参与比例缩放 `Peigu`，使历史成本与最新价换算保持同一持有人价格轴。
  - 数据结构：迁移 `0006_nationaltm_history_cost_v2.sql`（三方言）给 `nt_history_cost` 增加 `basis_date`、`calc_version`；`calc_version=2` 时 `hist_cost` 为 `basis_date` 报告期净成本（元/股），`total_shares` 为实际披露股数（万股），`total_invest` 为当前持仓对应的名义净成本投入（万元）；旧行默认 `calc_version=1`（旧 first_buy_date 基准）。
  - 自动化：`RunAnalysis` 对缺失/旧版/落后于最新披露的 `nt_history_cost` 用本地披露序列自动回填（无需先跑全量考古），并优先用当期披露重建成本刷新 `nt_positions_analysis`；`RunHistoryTrace` 写入 v2 字段；`NTHistoryTraceTargets(incremental)` 把 `calc_version<2` 也纳入考古目标；`RepairAnalysis` 直接调用 `RunAnalysis` 全量重建旧分析结果。
  - 文案：`generateChangeAnalysis` 区分送转/配股被动变化与主动增减；纯被动变化显示“🎁 送转/配股被动变动”，被动增加被主动减持抵消时提示“披露净额未变”，无公司行动保持原格式。
- **替代方案**：继续只按 `first_buy_date` 基准折算（股数/投入非实际口径）；用真实交易流水还原（国家队没有股东逐笔交易数据）；精确税基/红利税与逐日买卖时点拆分（公开披露只有报告期期末持仓，数据不可得）。
- **影响**：国家队历史成本/股数/投入口径更贴近实际披露与原始现金；旧 `nt_history_cost` 在下一次 `RunAnalysis`/`RepairAnalysis`/增量考古时自动升级；旧 `nt_positions_analysis` 随 `RunAnalysis` 重建。剩余边界见 K-051（报告期期末持仓推断、配股参与比例推定、红利税简化、`curr_price` 仍为原始最新价）。


## D-036 全系统硬性排除北交所/北证/新三板股票与内容

- **背景**：2026-12-28 用户提出硬性要求：oneday-go 整个系统不处理任何涉及北交所股票的数据或北交所/北证/新三板内容，且优先级高于此前功能。
- **选择**：
  - 新增统一包 `internal/shared/stockcode`：`Normalize` / `IsBeijing` / `IsBeijingMarket` / `IsExcludedCode`（4、8、92 前缀与 BJ/BSE 前后缀） / `ContainsBeijingText` / `SQLNotExcluded`；Store 增加 `notExcludedSQL` 与行级过滤助手。
  - 全链路读过滤 + 写拒绝：数据源（东财/腾讯/同花顺/通达信/thsweb/klinefill）、Store（行情池、K 线、复权因子、热榜、热榜历史、异动、自选、组合、游戏、跟踪、国家队、竞价、资金流、可转债正股、年度统计等）、业务模块（策略/问财/收藏/订阅/表现、组合、自选、游戏、跟踪、国家队、竞价、回测、指数、玄学、资金流、热点/盘口）均接入。
  - 指数接口收紧为沪深主要指数白名单，北证指数（如 899050）与非白名单指数返回 400。
  - 问财问句含北交所/北证/新三板文本在前端直接提示并阻止查询/收藏/订阅；后端同样校验拒绝；历史收藏/订阅/运行结果中的此类内容读取时隐藏或跳过。
  - 原第三方“全网热度列表” iframe/同源代理入口停用：前端按钮与 iframe 移除，后端路由统一返回 410，避免不受控内容进入本站。
  - 存量历史数据不做物理删除（不可逆，需用户另行批准）；以统一过滤保证不再展示/计算/写入。
- **替代方案**：仅靠前端隐藏（后端仍可被直接调用绕过）；仅依赖策略层 `IsTradableBoard`（问财、国家队、热榜、自选、组合等不经过策略入口）；删除所有历史数据（破坏性且需先备份与评估）。
- **影响**：系统股票池和问句、指数范围收紧为沪深（不含北交所）；部分历史统计数值因剔除北交所而变小，相关既有测试预期已同步更新。详见 `docs/architecture/beijing-exchange-exclusion.md`。
- **补充（线上物理清理）**：2026-12-28 用户进一步要求将物理移除逻辑放到「数据管理 → 本地状态」的「清理北交所」按钮（数据备份右侧），便于线上直接执行。后端提供 `POST /api/data/purge-beijing`（超级管理员），调用 `store.PurgeBeijingData` 单事务按子表优先清理并重算年度统计、竞价日统计与选股快照计数；前端二次确认并展示清理条数与表分布；执行前建议先“数据备份”。
- **补充（2026-12-29：清理异步化与查询优化）**：原同步清理在千万行库上耗时超过 60 秒写超时；现 `POST /api/data/purge-beijing` 只启动后台任务返回 `task_id`，新增 `GET /api/data/purge-beijing/:task_id` 轮询进度；删除条件改为索引友好的原始前缀范围与小表脏数据兜底，K 线年度统计按需重算并合并为一次 `(year, code)` 聚合；任务完成后失效 `api:` 缓存，服务关闭时取消并等待任务退出。


## D-037 问财收藏/订阅去用户隔离；角色权限以用户管理为唯一差别

- **背景**：2026-12-28 全局审查指出多账号数据隔离不一致；用户明确系统定位为个人使用，要求移除 `wencai_favorite` / `wencai_subscription` 的 `user_id`，并确认 `super_admin` 与 `admin` 的唯一权限差别是用户管理（仅 `super_admin` 拥有 `user:manage`）。
- **选择**：
  - 迁移 `0007_wencai_global_scope.sql`（sqlite/postgres/mysql 三方言）：移除两张表的 `user_id` 列、用户级唯一约束与 `idx_wencai_favorite_user`；改为全局 `question_hash` 唯一；历史多账号同问句重复记录保留最小 `id`，被合并的重复订阅连同其 `wencai_subscription_run` / `wencai_subscription_pick` 一并删除（迁移注释与 README 已说明）。
  - Store / Service / HTTP：问财收藏与订阅的查询、创建、修改、删除、立即运行、详情、运行明细、回测全部去掉 `userID` 参数，不再做归属校验；`/api/wencai/*` 仅受 `pick:run` 权限保护，所有登录账号共享同一份收藏和订阅。
  - 角色：保持 `super_admin` 拥有全部权限、`admin` 仅缺 `user:manage`；新增权限矩阵与路由测试，确保管理员访问 `/api/users*` 返回 403，超级管理员返回 200；前端用户管理页只在 `isSuperAdmin` 展示。
- **替代方案**：所有业务表统一按 `user_id` 隔离（与个人使用定位不符，且用户明确否决）；只改问财接口代码而不迁移表结构（数据库残留 `user_id NOT NULL` 会导致新写入失败）。
- **影响**：线上启动自动执行 `0007` 迁移，无需手工处理；若旧库存在同一问句的多账号重复订阅，重复订阅及其历史运行/入选明细会被清理（保留最早一条），迁移前建议备份。权限语义不变但补了显式契约测试。


## D-038 页面与按钮级权限分层收口

- **背景**：2026-12-28 权限审计发现：多个只读分析页仅靠登录门禁、未显式绑定 `data:read`；`FundFlow`/`HotRank`/`AlertCenter` 误用 `isAdmin`（仅表示已登录）导致 viewer 看到写按钮并触发 403；`DataManage`/`NationalTm`/`Track` 写按钮未按 `data:write` 隐藏；`/watchlist` 页签与 `/track` 读写权限不一致；`useWatchlistToggle` 在无 `watchlist:write` 时自动拉取 `/api/watchlist` 造成持续 403。
- **选择**：
  - 只读分析页及对应读接口统一 `data:read`：`/review /hot-rank /ff /cloud /live /xuanxue /nt /quotes`，以及 `indices/sentiment/us-market/crypto` 读接口；`PAGE_PERMISSIONS` 与侧边栏 `perm` 同步补齐。
  - 页面内写操作按权限点隐藏并加只读提示：`DataManage` 抓取/日更/K线回补/资金导入仅 `data:write`（其 `onMounted` 仅在有权限时调用 `loadBfStatus`），用户管理/备份/清理北交所统一用 `user:manage`；`NationalTm` 同步/重算/考古/修复仅 `data:write`；`FundFlow` 抓取最新仅 `data:write`；`Track` 写操作、复选框批量操作仅 `data:write`；`HotRank`/`Live`/`Review`/`Track`/`Auction` 的加入自选按钮以 `useWatchlistToggle().canToggle`（`watchlist:write`）控制；`AlertCenter` 与 `localAlerts.scan` 以 `watchlist:write` 守卫。
  - `/watchlist` 页面权限改为 `data:read`：自选/曾涨停/可转债页签与「添加自选」仅 `watchlist:write` 可见，viewer 默认落到「集合竞价」页签并同步地址栏；`onMounted` 仅在 `watchlist:write` 时加载自选与分组。
  - `/track` 后端读写拆分：GET 查询 `data:read`，POST/DELETE 写操作 `data:write`；页面权限改为 `data:read`，viewer 可看池子/详情/K线但看不到刷新、补跑、入场/退出、停用、批量停用和复选框。
  - `useWatchlistToggle` 在无 `watchlist:write` 时 `ensureLoaded` 直接返回且 `toggle` 给出明确提示，避免任何只读页面后台 403。
- **替代方案**：继续所有页面要求登录、仅靠后端 403（界面出现可见但不可点的按钮，体验差且审计未通过）；把 `/watchlist` 整页继续限定 `watchlist:write`（viewer 无法使用竞价/美股/加密只读能力，与后端接口权限不一致）。
- **影响**：viewer 可显式访问全部只读分析页与 `/track` 查询、`/watchlist` 的竞价/美股/加密页签；所有写按钮不再展示。后端 `TestWiringEndToEnd` 补充只读 GET 200 与写操作 403 断言。权限模型仍为 9 个权限点，角色边界不变。


## D-039 静态资源缓存、缺失资源 404 与 Go 层 gzip

- **背景**：2026-12-28 全局审查 P1-4 指出 `serveSPA` 每次请求 `fs.ReadFile`、无缓存头/ETag、所有未命中路径（含 `/assets/xxx.js`）都回退 `index.html` 返回 200；`vite.config.ts` 把 `chunkSizeWarningLimit` 调至 2000 隐藏大包告警；Nginx 已有 gzip 但 Go 单二进制直连无压缩。
- **选择**：
  - 启动时 `fs.WalkDir` 预读全部内嵌文件到内存，预计算内容 SHA-256 ETag 与 gzip 压缩内容；请求阶段只查 map，零文件读取。
  - `assets/*` 返回 `Cache-Control: public, max-age=31536000, immutable`；`index.html` 及无扩展名 SPA 回退返回 `no-cache`；均带 ETag，支持 `If-None-Match`（含弱 ETag 匹配）返回 304 与 `HEAD`。
  - 路由规则：存在的静态文件直接返回；缺失的 `/assets/*`、`/assets` 或任何带扩展名的路径返回 404；仅无扩展名的前端路由与根路径回退 `index.html`；`/api*` 仍由 API 404 处理。
  - Go 层对 `text/*`、JS、JSON、XML、SVG 且 >=1KB 的文件按 `Accept-Encoding: gzip` 返回预压缩内容（q=0 不压缩），`Vary: Accept-Encoding`，gzip 与原始内容使用不同 ETag。
  - `web/vite.config.ts` 移除 `chunkSizeWarningLimit: 2000`，恢复 Vite 默认 500KB 告警。
- **明确不做（用户要求）**：不对 ECharts 做按需异步加载（`defineAsyncComponent` + 图表类型动态 import），也不拆独立 vendor chunk；主包体积告警保留可见，后续另行评估。
- **替代方案**：`http.FileServer` 直接托管（需要自定义 Cache-Control 与路由例外，且每次仍走文件接口）；引入第三方压缩中间件（标准库 `compress/gzip` 足够，避免额外依赖）。
- **影响**：二进制启动内存多一份静态资源与预压缩内容（MB 级）；请求阶段更快且无压缩 CPU 开销；缺失 chunk 明确 404；发版后旧壳风险由 `index.html no-cache` 消除。


## D-040 前端页面生命周期清理收口

- **背景**：2026-12-28 全局审查 P1-5 指出 `NationalTm.vue` 两个 `setInterval` 仅任务结束才清除、`Portfolio.vue` 抽屉 `keydown` 在打开状态下卸载不会移除，且页面生命周期清理无统一约定；排查后还发现 `Watchlist` 搜索防抖、`HotRank` 行点击防抖、`Picker` 复制提示、`TradeDatePicker` blur 定时器、`DataManage` 在途请求后创建轮询、`App` 全屏监听与预警引擎监听在卸载时缺少清理。
- **选择**：
  - `NationalTm` 同步/修复轮询改用 `pollTask` + `AbortController`（2s 间隔、不退避），`onBeforeUnmount` abort 两个轮询并设置 `disposed`，防止卸载后在途响应回写或调用 `loadAll()`；新任务开始前 abort 上一个轮询，避免并发。
  - `Portfolio` 抽屉 ESC 监听改由 `bindDrawerKey`/`unbindDrawerKey` 管理，`nextTick` 回调检查 `drawerOpen`/`disposed`；搜索防抖、blur 延迟、抽屉关闭延迟定时器统一记录并在 `onBeforeUnmount` 清理；异步搜索回调以 `disposed` 守卫。
  - `Watchlist` 自选搜索防抖、`HotRank` 行点击防抖、`Picker` 复制提示、`TradeDatePicker` blur 定时器均在 `onBeforeUnmount`/`onUnmounted` 清理并禁止卸载后回写。
  - `DataManage` 增加 `disposed` 守卫：卸载时停止 4 个轮询定时器，在途请求返回后不得再创建 interval、更新进度或触发备份下载。
  - `localAlerts.stopAlertEngine` 移除 `storage`/`visibilitychange` 监听；`App.vue` 卸载时调用并移除全屏监听，时钟/交易日轮询原有清理保留。
- **约束**：新页面禁止裸 `setInterval` 轮询任务；统一 `usePoll` / `pollTask` + `AbortController`，全局事件监听必须成对注册移除。
- **替代方案**：只在 `NationalTm`/`Portfolio` 打补丁（其余同类防抖定时器与全局监听仍会泄漏）；把轮询封装进全局 store（页面级轮询无需跨页面共享，增加耦合）。
- **影响**：离开国家队、组合、自选、热榜、选股等页面后不再有后台请求或延迟回调；前端构建通过。


## D-041 后端关键数据路径集成矩阵、写路由权限矩阵与覆盖率门禁

- **背景**：2026-12-28 全局审查 P1-6 指出 `internal/store` 覆盖率仅 12.5%，`db-matrix` 只覆盖 `platform/database` 而未覆盖 auth/wencai/watchlist/diary/portfolio/nationaltm 的方言读写路径；缺少写路由权限矩阵、并发边界测试以及 CI `go test -race` 与覆盖率下限。
- **选择**：
  - 新增 `backend/internal/store/critical_paths_integration_test.go`：`TestCriticalStoresIntegration` 在 SQLite 常跑，设置 `PG_TEST_DSN` / `MYSQL_TEST_DSN` 后在 PostgreSQL 16、MySQL 8 上覆盖 auth SQL 仓储会话/用户管理、问财收藏订阅与运行快照、自选/分组/导入/均线、日记筛选与导入导出、组合持仓/成交/净值/公司行动、国家队持仓/历史成本/修复统计等读写路径，以及并发写入幂等边界。每个子用例前清空业务表，保留迁移记录。
  - 新增 `backend/internal/bootstrap/route_permissions_test.go`：覆盖全部写路由的匿名 401、viewer 403、`user:manage` 路由 admin 403；请求在权限中间件被拒绝，不进入业务 handler。
  - 并发边界补测：`nationaltm` 任务管理器并发 `Start` 只启动一个任务并复用 job_id；登录限流并发失败累计；store 并发收藏、同日日记、公司行动入账、成交追加。
  - CI：`ci.yml` 增加 `go test -race ./...` 与 `backend/scripts/check_backend_coverage.sh`；`db-matrix.yml` 的 PG/MySQL 步骤同时运行 `platform/database` 与 `internal/store`（`-p 1` 串行，避免两个包同时重置同一测试库 schema）。
  - 覆盖率最低阈值：`internal/store >= 40%`（实测 47.2%）、写操作路由所属 handler 包合计 `>= 25%`（实测 29.8%）。只给关键风险面设地板，不追求全仓数字。
  - 集成测试发现并修复的真实方言缺陷：`0008` 补 PostgreSQL `portfolio_corporate_action.id` 自增序列；`UpsertNTStockBasic` 改用 `Dialect.UpsertSuffix`；auth 唯一冲突识别 MySQL 1062 / PG 23505；`SaveDiary` 改单条原子 UPSERT；`ApplyPortfolioCorporateAction` 改先抢占账本唯一键，解决并发 `SQLITE_BUSY` 与重复入账窗口。
- **替代方案**：给 `internal/store` 写大量 mock 单测（无法发现方言 SQL 与真实并发约束问题）；仅跑 SQLite（遗漏 PostgreSQL/MySQL 真实差异）；全仓覆盖率硬阈值（噪音大、维护成本高，不符合当前阶段）。
- **风险/约束**：集成测试会清空目标库业务表，只允许连接专用测试库；同一 PG/MySQL 测试库上运行多个包时须 `-p 1`；前端 ESLint/Vitest/Playwright 与依赖漏洞扫描不属于本决策范围（本次按用户要求不处理前端 P1-6）。
- **影响**：关键 store/auth 查询在三种方言上都有可执行回归；CI 新增 race 与覆盖率门禁后可阻止方言回归和权限漏挂。


## D-042 报告页 Markdown 渲染消毒与测试门禁

- **背景**：2026-12-28 全局审查 P1-8 指出 `Reports.vue` 以“只渲染本仓库报告”为假设直接 `marked.parse` + `v-html`，但报告内容也可能来自 GitHub API 仓库写入，仓库被写入原始 HTML/脚本后会进入页面。
- **选择**：
  - 新增 `web/src/utils/reportMarkdown.ts`：独立 `Marked` 实例覆盖 `renderer.html`，把原始 HTML 转义为文本显示；再经 DOMPurify（`USE_PROFILES: { html: true }`）白名单消毒。
  - DOMPurify 禁止 `style/form/input/button/textarea/select/option/iframe/object/embed/link/meta/base/svg/math` 标签，禁止 `style`/`srcset` 属性与 `data-*` 属性；保留常规报告所需的标题、表格、代码、列表、引用等标签。
  - `afterSanitizeAttributes` 钩子统一处理链接：非页内锚点强制 `target="_blank"` 与 `rel="noopener noreferrer"`；`#` 页内锚点保持当前页跳转。`Reports.vue` 的 `buildToc` 保留同样的外链兜底逻辑（跳过 `#` 锚点）。
  - 新增 `web/src/utils/reportMarkdown.test.ts`（Vitest + jsdom），断言脚本/iframe/style/事件处理器/危险协议被剥离、原始 HTML 被转义、外链全部带 `noopener noreferrer`、页内锚点不被强制新窗口、常规 Markdown 结构正常保留。
  - `web/package.json` 新增 `test: vitest run`（devDependencies 增 `vitest`、`jsdom`，依赖增 `dompurify`）；`ci.yml` 前端流程增加 `npm test`。
- **替代方案**：只配置 marked renderer 禁用 HTML（缺少对生成的链接/属性的兜底）；只加 DOMPurify 而不禁用原始 HTML（仍会保留无害但可能误导的原始标签）；依赖“仓库内容可信”（不符合审查要求）。
- **影响**：报告页首次加载增加 DOMPurify（约 20KB gzip 级别）；原始 HTML 在报告中显示为文本而非渲染；外链点击行为保持新窗口打开且无 opener 泄露。


## D-043 OpenAPI 契约自动生成、逐路由权限与文档漂移清理

- **背景**：2026-12-28 全局审查 P2-1 指出 `AGENTS.md` 约定的 `docs/api/openapi.yaml` 不存在；运行时 `/api/openapi.json` 虽由 Echo 路由动态生成，但请求体统一是泛化 `{type: object}`，权限与响应未逐接口描述；`docs/api/api-inventory.md` 仍写“Go 端只实现 `/api/health` 与 `/api/ready`”，README 的测试包数量、`config.go` 方言注释和 `status.md` 快照也已过时。
- **选择**：
  - 新增 `backend/internal/transport/http/apidocs_contract.go`：维护路由权限分类（`routeAccessFor`）、写路由请求体模型映射（`requestSchemaRefs`）与无请求体声明（`noRequestBody`）；未分类路由 / 未建模写路由在契约中暴露为 `unclassified` / `JsonObject`，由契约测试拦截。
  - 增强 `docs.go`：逐 operation 输出 `x-required-permission`（`public` / `authenticated` / 9 个权限点之一）、可选 `x-optional-permission`（日 K 补抓的 `data:write`）；受保护接口 security 改为 `cookieAuth`（`ffs_session` HttpOnly Cookie）或 `bearerAuth` 二选一；请求体引用具体 schema（登录、用户、数据抓取/回补、组合、游戏、策略、回测、问财、自选、日记、跟踪等）；响应增加 `ErrorEnvelope`（含 `request_id`）与 400/401/403/422/429/503 错误模型；`components` 新增 `cookieAuth`、`ErrorEnvelope` 与请求体 schema。
  - 新增 `backend/internal/bootstrap/openapi_contract_test.go`：完整装配路由后请求 `/api/openapi.json`，与签入 `docs/api/openapi.yaml` 做 YAML/JSON 语义比较；同时校验全路由覆盖、权限已分类、写路由已建模或声明无请求体。`backend/Makefile` 增加 `make openapi`（`UPDATE_OPENAPI=1`）用于重新生成。
  - `route_permissions_test.go` 读取运行时 OpenAPI，把每个写路由的具体路径匹配到路径模板，断言 `x-required-permission` 与测试中的实际权限矩阵一致。
  - 文档清理：重写 `docs/api/api-inventory.md` 为 Go 现状索引，新增 `docs/api/README.md` 说明生成/校验/新增路由流程；README 删除“56 个测试包”等硬编码与重复信封描述，补充三方言、契约入口与当前门禁；`config.go` 的 `SQLitePath` 注释/错误文案改为“仅解析 SQLite，MySQL/PostgreSQL 由方言层处理”；旧 `status.md` 改名为 `status-2026-12-24.md` 作为历史快照，新建 2026-12-28 当前状态页。
- **替代方案**：只补一个静态 YAML 不与路由联动（容易再漂移）；运行时只返回 OpenAPI 而不落盘（不满足 `docs/api/openapi.yaml` 契约来源要求）；为每个 handler 做反射生成 schema（改动面大、与现有 `map[string]any` 返回风格冲突）。
- **影响/边界**：新增 `gopkg.in/yaml.v3` 为直接依赖（此前已在依赖图中）；`go test ./...` 会自动校验契约，路由变更需同步 `make openapi`。当前查询参数与成功响应 `data` 内部字段尚未逐接口建模，已在 `docs/api/README.md` 明确登记；`/api/docs` 仍通过 CDN 加载 Swagger UI。


## D-044 前端弹窗键盘/焦点统一管理与 API 错误提示脱敏

- **背景**：2026-12-28 全局审查 P2-6 指出 24 个页面的自定义弹窗/抽屉缺少统一键盘与焦点管理（仅 Portfolio 手写 Esc）、多个 symbol-only 按钮缺少 `aria-label`、全局无 `:focus-visible` 焦点环；同时页面直接展示 `err.message`，可能绕过 P1-2 的后端脱敏把内部信息（SQL、路径、堆栈、上游地址、5xx 原文）透给最终用户。
- **选择**：
  - 新增 `web/src/composables/useDialog.ts`：以弹窗栈管理所有弹窗/抽屉，只有栈顶响应 Esc / Tab；Tab/Shift+Tab 在弹窗内可聚焦元素间循环；打开时记住触发元素并聚焦 `initialFocus`/首个可聚焦元素/弹窗自身，关闭或卸载归还焦点；嵌套关闭时回到下层弹窗；卸载自动解绑 `document` 捕获监听。支持 `[data-esc-local]` 让局部输入框（如组合抽屉内改名）自行处理 Esc，避免误关抽屉。
  - `[role="dialog"][aria-modal="true"]` + `tabindex="-1"` 接入全部自定义弹窗/抽屉：`App` 登录弹窗与移动菜单、`AlertCenter`、`KlineModal`、`EmChartModal`、`AuctionHistoryModal`、`AuctionValidationModal`、`UserManage` 两个弹窗、`HotRank` 趋势弹窗、`FundFlow` 两个历史弹窗、`Watchlist` 搜索与预警弹窗、`NationalTm` 持仓详情、`Track` 详情、`Portfolio` 详情/新建抽屉、`Review` 行业明细、`Diary` 盈利曲线与清空确认。
  - 可访问性细节：关闭/清空/重命名/删除/月份切换等 symbol-only 按钮补 `aria-label`；`TradeDatePicker` 图标改 `<button>`、输入/前后月补标签、日历格支持 Enter/Space 并标记 `aria-current`/`aria-disabled`、弹层支持 Esc；`ThemePicker` 增 `aria-expanded`/`role="menu"` 与 Esc 关闭；`App` 桌面与移动导航、移动顶栏与折叠按钮补键盘/标签；`styles.css` 增加统一 `:focus-visible` 焦点环。
  - 新增 `web/src/api/error.ts`：`describeApiError` / `safeServerMessage`。5xx 一律丢弃后端 message，按 502/503/504 与其它 5xx 给稳定文案，可附经校验的 `request_id`；4xx 只接受清洗后的短（≤160 字）业务提示，命中 URL、DSN、SQL、panic/goroutine/`.go` 栈、服务器或 Windows 路径、password/secret/token/密钥、Axios/底层异常、网络内部错误、HTML 错误页等模式即丢弃并按状态码兜底；网络取消/超时/无响应分别给固定文案。
  - `web/src/api/index.ts` 错误拦截器改用 `describeApiError`，不再把原始 `err.response` 挂到错误对象；`DataManage.vue` 两处直接读 `e.response.data.message` 改为只使用已脱敏的 `e.message`。
  - 按用户要求：不对 `HotRank.vue` 的 `wzslinker.top` 外链做 HTTPS/本站代理改造（P0 阶段已按北交所规则停用第三方入口，本次保持不变）；P2-2、P2-3/4/5 不处理，保持原样。
- **替代方案**：每个页面重复写 `document.addEventListener('keydown')`（容易遗漏和双监听）；引入 UI 组件库统一 Dialog（改动面大且与现有轻量自定义样式冲突）；只在 `api/index.ts` 拦截器藏掉 5xx（页面仍可能直接读 `error.response` 或拼接 `err.message`）。
- **影响/边界**：新增 `useDialog.test.ts`（6 项：初始聚焦/焦点归还、嵌套 Esc、Tab 循环、`data-esc-local`、卸载清理、`getFocusable` 过滤）与 `error.test.ts`（20 项：4xx 安全提示、5xx 固定文案与 request_id 校验、危险模式、取消/超时/网络错误）；`npm run build` 后产物文件名变化属预期。未引入 Playwright/E2E，交互测试基于 Vitest + jsdom。


## D-045 后端整体扫描后的交易与并发边界收敛

- **背景**：2026-12-28 第二轮后端扫描发现交易日历“已收录年份缺行返回 nil”、组合交易多事务与公司行动旧快照覆盖、小游戏双盲返回 session 原值且提前结算未持久化、问财手动/定时运行竞争、以及少量错误被静默吞掉。
- **选择**：
  - 交易日历以年度 `min_cal_date..max_cal_date` 作为“已覆盖区间”：精确行存在返回真实值，区间内缺行返回 `false`（只落库开市日，缺行即休市），区间外或整年无数据返回 `nil` 交由调用方降级；下一交易日直接查询区间内 `is_open=1`。
  - 组合交易在 store 单事务内完成校验与写入（`ExecutePortfolioTrade`），service 按组合加进程内锁；公司行动按组合串行并在 claim 冲突时重读重算，最多 3 次；零股仅允许一次性卖出全部持仓。
  - 小游戏 `Action` 按 session 串行；双盲同时脱敏 `session.code/name`；提前结束按当前已展示的最后一根 bar 结算并保存持仓/现金/成本；已完成 session 优先使用已保存 `metrics_json`。
  - 问财手动与定时运行按订阅串行，锁内复查当日运行状态；auth 用户更新/删除加锁保护最后一个超级管理员；查询遍历补 `rows.Err()`；后台日线任务显式记录读取股票列表失败。
- **影响/边界**：以上并发保护为单实例进程内锁（与 K-013 单实例部署一致）；多副本需改为数据库锁/分布式锁。交易日历区间外返回 `nil` 的降级行为依赖调用方按工作日近似，若日历数据只覆盖到年中，年末日期不会被误判为休市。


## D-046 集合竞价历史验证改为收盘后预计算 + 异步刷新任务

- **背景**：历史验证需要跨多日快照、全市场日 K 与 AQS v2 计算，线上实测单日约 24 秒、全量 24 个快照日超过 Cloudflare 100 秒超时阈值；原实现把完整回测放在 GET 请求线程，用户每次打开弹窗或强制重算都要等待甚至 524。
- **选择**：
  - 验证结果持久化到 `meta` 表：`auction:validation:v1:<max_dates>`，包含 `generated_at`、`max_dates`；按 `max_dates` 分开存储。
  - 交易日 17:35 后由 `auction-validation` Cron 任务预计算默认 120 日（成功写当日完成标记，失败 15 分钟冷却、最多 3 次）；非交易日跳过。
  - `GET /api/auction/validation` 只读取持久化结果，不触发计算；未生成返回 404 及可读提示。
  - 手动“重新计算”改为 `POST /api/auction/validation/refresh`（`data:write`）提交既有的进程内有界任务池，立即返回 `task_id`；`GET /api/auction/validation/task/:tid` 查询状态，前端每 2 秒轮询并在完成后重新读取结果。
  - 同一参数的手动任务复用正在运行的任务；service 内 `validationMu` 串行化定时/手动重算，并在等待锁后发现已有不早于本次请求开始时间的结果时直接复用。
  - 验证预取所有验证日及各自前 5 个快照日的快照行，`assembleItemsWithHistory` 复用预取结果，去掉循环内重复的全量查询；每个日期循环检查 `ctx.Err()` 以便任务取消/超时及时退出。
- **影响/边界**：定时任务默认在收盘后运行，此时昨日快照的 T+1 日 K 已生成；当天快照因缺 T+1 数据按原口径剔除，次日收盘后结果自动补齐。持久化位于业务数据库 meta 表，不依赖 Redis；多实例部署时任务池/串行锁仍是单实例语义（与 D-014 一致）。

## D-047 集合竞价快照精简返回字段并同步精简缓存

- **背景**：线上 `GET /api/auction/snapshot?limit=6000` 原始响应约 8.9MB（5443 只 × 78 字段），TTFB 约 4.8 秒；前端为保留本地搜索/板块/高开/AQS 筛选与表头排序，无法直接让 `limit=300` 成为后端请求上限（`limit=300` 只控制最终渲染行数）。慢的主要来源是 `auction:day:<date>` 完整快照缓存体积与 JSON 反序列化。
- **选择**：
  - 在 `backend/internal/modules/auction/snapshot_fields.go` 定义 `snapshotItemFields` 白名单（50 个字段）：截图展示的 17 列 + 本地筛选/表头排序字段 + 表头悬停说明与 AQS 候选标记依赖字段。DB 原始列（`pre_close/open/float_mv/free_float_mv/captured_at` 等）及 `aqs_score_raw` 等中间/展示无关字段不再下发。
  - `buildSnapshot` 在 `assembleItems` 之后调用 `slimSnapshotItems`，`auction:day` 与 `auction:snap` 缓存以及响应均只保存精简条目；历史验证走 `assembleItemsWithHistory`，完整字段计算口径不受影响。
  - `auction:day` / `auction:snap` key 升级为 `v2`，部署后直接旁路旧版未精简缓存（旧 key 按原 TTL 自然过期），避免首次请求继续反序列化大对象。
  - `Snapshot` 先查 60 秒排序响应缓存，再按需读取当日快照；显式传 `date` 时不再额外查询 `CallAuctionDates`。采集成功同时失效当日 `auction:day` 与 `auction:snap` 缓存，避免窗口内轮询读到旧排序结果。
  - `sortKeys` 收敛为白名单子集，单测约束“排序键必须存在于白名单”；同步收窄前端 `AuctionItem` 类型，不改 `Auction.vue` 本地筛选/排序逻辑。
- **替代方案**：把后端请求改成 `limit=300`（会破坏本地筛选/排序，用户明确否决）；直接改短字段名（收益有限、需全链路改键名，风险大）；保留旧缓存 key 仅在读取时裁剪（仍要反序列化 8.9MB 旧对象）。
- **影响/边界**：`AuctionItem` 字段白名单是前后端契约，新增展示/排序/筛选字段时需同时改 `snapshot_fields.go`、`web/src/api/index.ts`、`Auction.vue` 及单测。已完成本地单测与构建，线上体积/耗时需部署后复测。


## D-048 前端轮询按数据类型与交易日历统一门控

- **背景**：2026-12-29 用户提出合理设计原则并指出除热榜外多页面收盘后仍一直轮询。盘点确认：`usePoll` 无门控能力，页面各自手写定时器/工作日判断；`App.vue`、`localAlerts`、`Auction.vue` 及多个页面存在“只判断周一到周五”的近似；A 股实时、盘后落库、新闻热榜、美股/加密、任务进度与集合竞价被混用同一套轮询方式。
- **选择**：
  - 新增 `web/src/utils/marketSession.ts` 纯函数：东八区交易时段（09:15-11:30/13:00-15:00，左闭右开）、`cnMarketStatusAt` fail-closed 合并交易日状态、盘后 18:00-23:00 低频窗口、竞价 09:25-09:31 窗口、夜间 23:00-07:00、纽约交易日 09:30-16:00（自动 EST/EDT）。
  - 新增 `web/src/composables/useCnTradingSession.ts` 单例共享会话：`/api/trading-day` 按东八区自然日缓存、次日刷新、失败 5 分钟重试、退出登录清空；App、页面与 `localAlerts` 统一复用，状态未知时所有 A 股实时轮询 fail-closed。
  - 扩展 `usePoll`：新增 `when` 门控、响应式 `watch` 立即启停、15s 轻量唤醒兜底（只检查条件不发请求）、`wakeInterval`、继续保证隐藏暂停/恢复补拉、在途防重入、`immediate:false` 与卸载清理。
  - 策略：A 股实时行情仅在交易日交易时段轮询（午休/收盘/节假日停止）；盘后落库数据首屏加载+手动刷新，可转债/曾涨停池仅交易日 18:00-23:00 每 5 分钟检查，情绪日序列交易日白天 30 分钟；新闻/电报/热榜交易时段高频、其他白天降频、23:00-07:00 停止；美股按纽约交易时段 15s；加密保持 24h 15s；集合竞价仅交易日 9:25-9:31 每 10s；任务进度仍只在 queued/running 轮询、终态停止，不参与交易时段门控。
  - `localAlerts` 的本地 5s 扫描保留，但非强制模式只在共享会话 `open` 时调用行情接口；`App.vue` 删除重复的交易日请求/本地时区状态逻辑。
- **替代方案**：各页面分别手写 `setInterval` 与 visibility 判断（重复且易漏清理）；在前端维护节假日表（易过期且与后端 `trade_calendar` 不一致）；交易日状态未知时按工作日近似（节假日仍空转）；引入 Pinia 管理轮询状态（当前为单例 composable 已足够）。
- **影响/边界**：设计记录见 `docs/architecture/frontend-polling.md`；新增 `marketSession.test.ts`（10 项）、`usePoll.test.ts`（5 项）。当前未接入美股交易所节假日历（纽约工作日时段内遇美国节假日仍会轮询），后端未收录年份的交易日仍按既有工作日近似；真实浏览器跨时段挂机验收待上线后进行。


## D-049 K-027 修订：补齐国家队基本面 PE(TTM)/PB

- **背景**：D-025 以“腾讯快照不提供 PE/PB/ROE”为由接受 `nt/sync` 只写现价与市值。2026-12-30 复核腾讯 `qt.gtimg.cn` 原始字段后确认：字段 39 为 PE(TTM)、字段 46 为 PB，原判断对 PE/PB 不成立；ROE 等财务指标确实不在实时行情快照中。
- **选择**：
  - `marketdata/tencent.Snapshot` 增加 `PE`/`PB`，分别解析字段 39/46；缺失或非法值保持 nil。
  - `bootstrap/wire_modules.go` 的 `ntQuotes` 将 `snap.PE`/`snap.PB` 写入 `nationaltm.SpotQuote`。
  - `nationaltm.syncFundamentals` 写入 `pe_ttm`、`pb`；不再把 PE(TTM) 同时写入 `pe_dyn`（避免字段语义失真），`pe_dyn` 留给后续动态 PE 数据源。
  - 补测试：腾讯快照 PE/PB 解析及缺失为 nil；`SyncAll` 将 PE/PB 落库并可查询。
- **替代方案**：用 `hithink` 财务指标接口一次补齐 PE/PB/ROE（依赖可选 Key，不适合作为日更默认路径）；继续接受现状（PE/PB 明明可从现有快照低成本获取，不合理）。
- **影响/边界**：国家队持仓详情页的 PE(TTM)/PB 将从空值变为真实值；ROE、股息率、营收/净利增长、毛利率、净利率等仍需接入东财/同花顺财务指标源，K-027 保持“部分解决”；`pe_dyn` 暂为空。
