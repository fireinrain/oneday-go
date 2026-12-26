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
