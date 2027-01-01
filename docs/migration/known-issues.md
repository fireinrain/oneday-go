# 已知问题与边界

> 迁移过程中发现的问题、风险与已确认边界。已修复项移入「已解决」；已知业务/部署边界保留在「未解决 / 已接受边界」，不代表待开发缺陷。

## 未解决 / 已接受边界

| 编号 | 类别 | 描述 | 状态 / 边界 |
|---|---|---|---|
| K-010 | 依赖 | 同花顺原生 SDK（glibc）不可用于 Go | 已确认：tdx/东财替代，独有数据维持 503（D-018）。已评估 `angYuHao/go-thsdk`：仍是 cgo + `hq.so` 原生组件，非纯 Go 替代，暂不采用 |
| K-013 | 并发 | 后台任务池与 Cron 调度均在进程内，多副本部署会重复执行 | 已确认单实例（D-014），多副本时再设计 |
| K-019 | 部署 | 共享 SQLite 时进程必须同挂载命名空间 | 已写入 `architecture/deployment.md`，部署时遵守即可 |
| K-022 | 兼容 | 原 `xuanxue/calendar/month` 的 `zt_count` 因字典推导引用自身而恒为 1；Go 返回真实计数（有意差异） | 已确认：保留 Go 正确值（D-022） |
| K-027 | 功能 | `nt/sync` 基本面同步已补齐 PE(TTM)/PB；ROE、营收增长、净利增长、毛利率、净利率、股息率等财务衍生字段仍未迁移（腾讯实时快照不提供） | 部分解决（2026-12-30，D-049）：腾讯快照字段 39/46 已解析并写入 `pe_ttm`/`pb`；`pe_dyn` 不再用 PE(TTM) 冒充；其余字段待接入财务指标源 |
| K-050 | 复权 | 复权口径后续边界：`game` 经用户确认（2026-12-28）**维持原样**：直接记录，暂不考虑送转调整持股数、配股扣款、现金分红入账；历史已写入的 `picked` 表现、`track_daily` 行与旧无 `basis_date` 的跟踪记录不自动回溯；`xuanxue` 量能比未做送转股本调整。`portfolio` 后续已按用户要求补齐，见 D-034 / K-052 | 已确认（模拟交易不处理；其余为已知边界，见 D-033） |
| K-051 | 复权 | 国家队持仓复权（v2）已按 D-035 深度补齐，剩余数据边界如下：`CalcSingleHolderSeries` 按披露期重建实际股数与名义净成本，送转自动剥离、配股按“披露股数增量优先归因配股参与”推定参与比例（0~1），现金分红按机构类型简化税后（社保/汇金/证金/财政/国资等 0%，其他机构 10%）冲减成本；`nt_history_cost` 新增 `basis_date`/`calc_version`，`total_shares`/`total_invest` 改为实际披露股数/名义净成本（万元），`RunAnalysis` 自动回填/升级旧档案，`RepairAnalysis` 直接全量重建 `nt_positions_analysis`；`change_analysis` 不再把纯送转/配股误报为主动增持。剩余数据边界：披露只有报告期期末持仓，无法精确还原区间内每笔主动买卖时点，按“区间持续持有 + 除权日顺序模拟”拆分，主动增减归集到报告期；同一区间同时配股与主动买卖时参与比例只能推定；红利税按机构类型简化非税务意见；`curr_price` 仍为原始最新价，跨除权日不可直接与复权盈亏率相减核对 | 已实现（2026-12-28，D-035） |
| K-052 | 复权 | 组合公司行动账本的历史边界与简化规则：组合已实现送转/配股/分红自动入账；但不做交易流水全量重放：旧库 `portfolio_position.opened_at` 迁移按最早买入交易回填，若旧持仓曾在除权日前后部分买卖，可能不是当前持仓段精确起点；旧 `portfolio_trade.pnl` 与历史 `portfolio_nav` 不回溯重算；补录早于已处理除权日的交易不会回溯调整；现金分红按含税不扣红利税；配股默认自动足额参与，不支持按事件单独选择参与/放弃；股数按四舍五入取整，不考虑碎股/停牌特殊规则 | 用户要求先落地核心复权处理；复杂规则仅记录，见 D-034 / `docs/architecture/corporate-action-ledger.md` |
| K-053 | 数据边界 | 北交所排除规则的存量数据与第三方内容边界：全系统已按 D-036 接入统一识别与过滤：代码/问句/文本拒绝或过滤，指数仅沪深白名单，原第三方全网热度列表 iframe/代理已停用（410）。剩余边界：生产库历史北交所行已提供线上物理清理入口（数据管理 → 本地状态 → 清理北交所，`POST /api/data/purge-beijing` 异步启动 + `GET /api/data/purge-beijing/:task_id` 进度查询，仅超级管理员，不可恢复，建议先备份）；历史问句收藏/订阅/运行结果读取时隐藏但不改写；第三方外部链接（非本站代理）不再提供入口 | 2026-12-28 已实现代码、清理入口与文档；生产库是否实际执行物理清理由线上操作者点击确认（K-053 / D-036） |

## 已解决

| 编号 | 描述 | 解决方式 | 状态 |
|---|---|---|---|
| K-075 | 全站前端轮询未按数据类型与交易日历门控：A 股实时/盘后落库/新闻热榜/美股/加密/任务进度混用同一套定时器，收盘后、午休及节假日仍高频请求；App、预警、竞价均用“周一到周五”近似 | 统一共享交易日会话（`useCnTradingSession` + `/api/trading-day` 按日缓存、失败 5 分钟重试、未知 fail-closed），新增时段纯函数与 `usePoll` 的 `when` 门控（响应式立即启停 + 15s 轻量唤醒）；A 股实时仅交易日 9:15-11:30/13:00-15:00，盘后数据首屏/手动/18:00-23:00 低频，新闻热榜夜间停止，美股按纽约时段，加密 24h，竞价仅 9:25-9:31，任务进度仍仅 queued/running；`localAlerts` API 受同一门控；新增 Vitest 15 项（总 50 项）与构建通过；剩余边界：美股节假日历未接入、后端未收录年份按工作日近似 | 已解决（2026-12-29，D-048） |
| K-070 | 集合竞价历史验证一次性加载 120 天全市场快照和全市场日 K，17:35 与日更叠加导致内存/CPU 压力过大 | 只处理验证窗口（最新快照日向前 30 个自然日）内 `limit_up_pool` 出现过的股票，其余不处理；快照按验证日逐日读取，只保留当前及前 5 个快照日的股票池过滤行；日 K/复权事件/行业映射只按验证股票池加载；补充 30 天边界与过滤测试 | 已解决（2026-12-29） |
| K-071 | 日更与历史验证任务在 `run(ctx)` 超时后沿用已取消的 ctx 写入 attempts/retry，元数据丢失导致 15 分钟冷却失效、当日无限重试 | 成功/失败元数据写入改用独立的 3 秒超时 context；失败继续保留 15 分钟冷却、最多 3 次、次日恢复；补超时取消场景测试 | 已解决（2026-12-29） |
| K-072 | 日更全市场日 K 增量串行拉取数千只股票，单次 1 小时超时反复失败，且 `RefreshIncremental` 吞掉失败返回成功 | 拉取改为默认 8 个有界 worker 并发，SQLite 写入仍串行；TDX 日 K 读取使用 `WithContext` 让取消/超时生效；失败达到 20 只且占比 ≥10% 返回错误（少量停牌/退市可容忍）；日更各步骤记录 duration_ms；补并发、串行写库与失败阈值测试 | 已解决（2026-12-29） |
| K-073 | 自选行情 Redis 命中后反序列化为 `map[string]any`，`map[string]Quote` 断言失败返回空行情；Watchlist 父页面在切到其他 tab 或收盘后仍每 5 秒轮询 `/api/watchlist/quote` | `Quote` 改用 `GetOrSetJSON` 并按 `map[string]Quote` 反序列化，补缓存命中返回行情测试；前端轮询仅在「自选观察」页签且交易时段（9:15-11:30/13:00-15:00）运行，切 tab/午休/收盘自动停止；2026-12-29 起统一由共享交易日会话门控（K-075） | 已解决（2026-12-29） |
| K-074 | 代理池刷新时旧代理 `http.Client`/Transport 不清理导致连接泄漏；默认 GitHub ProxyClean 源已 404，每 30 分钟产生无效请求和告警 | 刷新/复用节点时移除不在新列表的 client 并 `CloseIdleConnections`；默认代理源置空（禁用自动拉取，仅复用 Redis/内存已有节点），需要时通过 `Options.SourceURL` 配置可用源；补旧 client 清理与禁用源测试 | 已解决（2026-12-29） |
| K-000 | `modernc.org/sqlite` 与 tdx 内置 `glebarez/go-sqlite` 重复注册驱动导致启动 panic | 统一使用 `glebarez/go-sqlite`，见 D-003 | 已解决 |
| K-001 | tdx 适配器缺离线测试 | 已抽出 6 方法的小接口 + 可注入拨号；Fake client 覆盖代码表、行情、日 K、区间过滤、指数成交额、拨号复用/失败与关闭 | 已解决 |
| K-002 | `glebarez/go-sqlite` 与 modernc 版本错配 | 将 modernc 钉回 glebarez 验证过的 v1.28.0（此前是我们在探测时升到了 1.64） | 已解决 |
| K-003 | [数据库] 原项目支持 MySQL / PostgreSQL | 已解决：三方言运行时 + 应用内备份（SQLite 物理快照；PG/MySQL 逻辑导出 data.sql + 方言 schema + manifest） | 已解决 |
| K-004 | 业务规则未逐模块对照 | 已完成：9 套策略 9/9、回测逐笔 68/68、跟踪 2105 行、国家队 11719 行；矩阵见 `analysis/09-business-parity-matrix.md` | 已解决 |
| K-005 | 认证与用户管理缺失 | 已实现 `modules/auth` 并通过单元/HTTP 测试 | 已解决 |
| K-006 | Vue 前端未迁移 | 已整体移植原前端源码（Vue 3 + TypeScript），并逐页联调 | 已解决 |
| K-007 | 缺少迁移执行器与基线 | `platform/database` + `migrations/0001_baseline.sql`，见 D-011 | 已解决 |
| K-008 | 原后台调度任务未迁移 | 已迁入当前 8 个 Cron Job（nt-sync / hot-rank / cb-rescan / proxy / auction / daily / backfill / wencai-subscriptions）；代理池按 D-026 修订调度刷新 | 已解决 |
| K-009 | Redis 缓存层（含熔断与 single-flight）尚未迁移 | 已实现 `platform/cache`（熔断、降级、single-flight、前缀失效），并接入多数模块 | 已解决 |
| K-011 | 原缓存 key 只含 kwargs，位置参数不入 key | Go 端 `cache.Key` 对完整参数对象做稳定哈希，已修复 | 已解决 |
| K-012 | 安全项：CORS 默认 `*`、日 K 补抓只认旧 token | CORS 默认关闭（仅显式配置来源时启用、不带凭证）；日 K 补抓改为按 `data:write` 权限判定，并抽出共享 `klinefill` 补线器 | 已解决 |
| K-014 | 玄学历法依赖 `lunar-python` | 已改用同作者同版本 `lunar-go v1.4.8`，锚点与 Python 实测一致 | 已解决 |
| K-015 | 基线 schema 需以实际库核对 | 已核对：生产库 48 表与迁移基线逐表比对，列差异 0、索引差异 0；新库多出 `call_auction_daily_stat`（0002，Python 由启动 create_all 建）。`cls_industry_board_snapshot` 已在基线中，只是 tables.py 未登记 | 已解决 |
| K-017 | 交易日历抓取未迁移 | 已原生移植新浪 klc_td_sh 位流解码器（Go），与 Node 跑原 JS 的 8797 个日期 sha256 一致；缺年份时按需抓取入库 | 已解决 |
| K-018 | 成交额数值与 Python 有约 0.1% 差异 | 交易所官方源已迁移为降级源；用户确认（2026-12-22）标记解决 | 已解决 |
| K-020 | 电报 `pages>1` 重复请求同一页 | Go 端写回游标，见 D-017（Python 原系统未改动） | 已解决 |
| K-021 | tdx IndexAmount 缺集成测试 | 已加默认可跳过的真实行情测试（`TDX_INTEGRATION=1`），实测取到上证指数 20261222 成交额 6441.87 亿元 | 已解决 |
| K-023 | 原国家队分析引擎 `prev_row` 只在最新行更新，变动分析恒为首见 | 用户确认修正（D-023 修订）：Go 每行更新 `prev_row`，补测增持文案与首期仍为首次观察 | 已解决 |
| K-024 | [阻塞] 外部抓取源 | 已解决：按 D-021 在 Go 中重建（东财三池/股东/日线/成交额榜/可转债列表等）；同花顺独有端点按 D-018 维持 503 | 已解决 |
| K-025 | 原 `history-trace` 大写字段/小写读取不一致 | Go 端归一字段（bug 修复） | 已解决 |
| K-026 | `today` 未补抓快照与涨停原因 | 腾讯全市场快照 + 财联社当日涨停原因均已实现 | 已解决 |
| K-028 | `ff/realtime-flow` 未迁移原实现的 socks5 代理池降级链 | 已实现 `platform/marketdata/proxypool` 并仅在 `eastmoney.RealtimeCapitalFlow` 直连失败时降级；注册 `proxy` 定时刷新任务（D-026 修订） | 已解决 |
| K-029 | `RouterDeps` 未传入任务池与带路径的 store，导致 `/api/pick` 503、`db_size` 显示「内存库」 | 交互联调发现；bootstrap 传入 `Tasks` 与 `dataStore` | 已解决 |
| K-030 | `game` 新建训练不支持随机选股与分时模式 | 已实现：tdx 日线补拉 + 落库、腾讯/东财分时；浏览器验证日线随机选股，分时由单测覆盖 | 已解决 |
| K-031 | 集合竞价采集端点未迁移 | 已实现 `POST /api/auction/capture`：9:25~9:29 时间戳窗口、覆盖率 97%、退避重试、质量 meta、缓存失效；自由流通市值见 K-035 | 已解决 |
| K-032 | 美股观察端点未迁移 | 已实现腾讯美股行情（312 只 + 4 指数）、last_good 兜底，并在前端页签联调 | 已解决 |
| K-033 | 加密观察端点未迁移 | 已实现 CoinLore + Gate.io 快照，并在前端页签联调 | 已解决 |
| K-034 | 竞价 AQS v2 与价格特征未迁移 | 已迁移 `price_features`/`aqs_v2`/批量排名并接入快照；8 组对照测试与 Python 逐值一致 | 已解决 |
| K-035 | 竞价采集的 `free_float_mv` 未迁移 | 已实现东财 F10 自由流通股本抓取（分页/最新期/按日缓存），采集时按 `股本 × 竞价价` 写入 | 已解决 |
| K-036 | 回测 `avg_pnl` 指标：Python `compute_metrics` 的循环变量 `pnls` 遮蔽了交易列表，`avg_pnl` 用了最后一天的样本（-0.28）；Go 返回正确的 2.01 | 已确认：保留 Go 正确值（D-029） | 已确认 |
| K-037 | MySQL 数值列变字符串 | 按列类型还原 `[]byte`（INT/DOUBLE/DECIMAL…） | 已解决 |
| K-038 | `pick-perf/summary` 在 PG/MySQL 500 | `both` 按方言引用；并列顺序稳定 | 已解决 |
| K-039 | `pick-perf/rows` 首行不同 | 分页增加 `COALESCE(score,-1e9) DESC, code` 稳定排序 | 已解决 |
| K-040 | 回补「停止」只能在年份之间生效 | worker 运行年份时轮询开关并取消上下文；`runYear` 每只标的检查 `ctx.Err()`，最多再拉完当前标的 | 已解决 |
| K-041 | 回测补 K 的覆盖判定 | 已实现末尾覆盖、信号日齐全、行数 ≥ 期望 80% 三条判定；按票使用自身信号日，窗口取 `max(最晚信号+20, need_cover)`（修正 Python 的全市场信号日与大 `hold_days` 空转） | 已解决 |
| K-042 | PG/MySQL 驱动注册共用 `sync.Once` | 拆为每方言独立注册；集成测试串行（`-p 1`）并自备数据，三方言测试全部通过 | 已解决 |
| K-043 | 前端 `echarts < 6.1.0` 的 XSS 通告（GHSA-fgmj-fm8m-jvvx） | 已评估：仅在使用 **lines 系列 + 内置 tooltip + data[i].name** 时触发；本前端只注册 Bar/Candlestick/Heatmap/Line/Pie/Scatter，未使用 lines 系列，不可触发。暂不升级（echarts 6 为破坏性升级，待有可视化回归测试后再评估） | 已解决 |
| K-044 | Python Q-012/Q-015 对应项（玄学整月涨停计数、国家队历史成本字段） | Go 版核对：Q-012（`CalendarMonth` 显式累加 `zt_dates`）原本即正确（K-022）；Q-015 存在同类问题——`RunHistoryTrace` 未把东财 `END_DATE`/`HOLD_NUM` 标准化为 `YYYYMMDD`/万股，且 `syncShareholders` 也写入原始格式。已按 Python 提交 `8e53c784` 口径修复并补测试 | 已解决 |
| K-045 | 任务池缺少排队状态与错误文本脱敏 | 新增对外 `queued` 状态并同步前端；错误文本脱敏（密钥/令牌/DSN 凭证）并截断 500 字节 | 已解决 |
| K-046 | 缺少 `GET /api/auction/validation`（Python 有、Go 404） | 已实现 `auction.Service.Validation` + HTTP 路由 + 300s 缓存；与 `snapshot` 共用 `assembleItems` 口径；Go/Python 在同一数据副本上输出逐项一致 | 已解决 |
| K-047 | `jobs.AuctionJob` 已实现但未注册，Go 不会在 09:26~09:29 自动采集竞价快照 | 已在 `wire_jobs.go` 注册 AuctionJob（第 6 个 Cron Job），调用 `auction.Service.Capture`，状态非 cached 时记录采集摘要日志 | 已解决 |
| K-048 | Go 缺少登录失败限流、旧版派生令牌仍默认可用、日更没有完整步骤、没有 OpenAPI 文档端点 | 已按 Python 补齐：LoginGuard（5/20/900s，429）、`allow_legacy_token` 默认关闭且默认密码下不启用、日更轻量组 9 步 + 重活组 11 步、`/api/openapi.json` + `/api/docs` | 已解决 |
| K-049 | 自绘日 K 未使用除权因子，除权日价格突变且收益/涨停误判 | 已新增 GBBQ 复权因子表与同步、K 线 `adjust` 参数、前端前复权展示与原始涨停判断；订阅至今表现改复权收益（D-032） | 已解决 |
| K-054 | P0-2：自选观察、复盘日记路由缺少业务权限校验 | 已修复（2026-12-28）：`watchlist.Register` 与 `diary.Register` 支持整组中间件，bootstrap 分别挂载 `RequirePermission(auth.PermWatchlist)` / `RequirePermission(auth.PermDiary)`；`TestWiringEndToEnd` 覆盖 23 个端点，验证未登录 401、viewer 403、admin/super_admin 放行及代表接口 200 | 已解决 |
| K-055 | P0-1：同源代理加载第三方 JS、iframe 无 sandbox、登录令牌存 localStorage | 已修复（2026-12-28）：全网热度代理已停用并移出匿名白名单/移除第三方 HTTP 客户端；EmChartModal 与 Cloud 的第三方 iframe 增加 `sandbox="allow-scripts allow-same-origin"`；登录改为 `ffs_session` HttpOnly/SameSite=Lax Cookie（HTTPS 自动 Secure，支持 `cookie_secure`），登录响应不下发 token，前端清理并停用 localStorage 令牌；新增 Origin/Referer CSRF 校验、CORS AllowCredentials 与 Cookie/CSRF 测试 | 已解决 |
| K-056 | P0-4：默认管理员密码 `admin123` 可被直接用于新部署且启动无提示 | 已按用户要求仅做启动告警（2026-12-28）：启动扫描启用中的 `super_admin`，通过实际密码哈希校验是否仍使用默认密码，命中时输出 WARN 提示修改默认管理员账号密码；不阻断启动、不输出密码明文；已改密/强密码初始化不告警。未实现强制拒绝策略 | 已处理（仅告警） |
| K-057 | P1-1：前端 401 无全局处理、默认请求超时 5 分钟、权限不足无明确提示 | 已修复（2026-12-28）：`api/index.ts` 默认超时 30s，同步长接口 65s（对齐后端 60s `write_timeout`），备份流式下载保持无总超时；全局 401 清空身份并跳转 `/login?redirect=...&expired=1`（登录/登出/`me` 跳过、并发只跳一次，登录页显示会话失效提示）；角色/权限已改为 Cookie + `/api/auth/me` 校验，不再使用 localStorage 缓存；403 路由守卫与侧边栏受限入口明确提示缺少权限 | 已解决 |
| K-058 | P1-2：多个 502 / 任务状态 / 降级字段直接拼接或返回上游与内部错误文本（上游 URL、状态码、文件路径、DSN） | 已修复（2026-12-28）：新增 `apperr.Upstream` / `apperr.ServiceUnavailable` / `apperr.PublicMessage`；失败信封新增 `request_id`，5xx 响应统一稳定中文文案；指数、热榜、情绪、国家队、数据管理（备份/日线/快照）、策略重算、资金流降级、盘面、报告、模拟游戏、竞价、可转债、玄学、问财等路径不再向客户端返回 `err.Error()`；任务池终态错误仅返回 `apperr.Message` 或通用文案，原错误脱敏后写服务端日志；北交所清理 `warnings` 也改为稳定文案；补 httpx 契约测试与任务脱敏测试，断言响应不含上游 URL/路径/DSN | 已解决 |
| K-059 | P1-3：多账号数据隔离不一致（问财收藏/订阅按 user_id 隔离；用户管理权限边界需明确） | 已修复（2026-12-28）：按个人使用定位移除 `wencai_favorite` / `wencai_subscription` 的 `user_id` 及用户级唯一约束（迁移 `0007` 三方言，sqlite 重建表、pg/mysql DROP COLUMN），改为全局 `question_hash` 唯一；Store/Service/Handler/回测全链路去掉 userID 与归属校验；`/api/wencai/*` 仅需 `pick:run`，所有登录账号共享。角色确认并补测：`super_admin` 全部权限（含 `user:manage`），`admin` 仅缺 `user:manage`，其余业务权限相同；`/api/users*` 对 admin 返回 403、super_admin 200；前端用户管理仅 `isSuperAdmin` 可见 | 已解决 |
| K-060 | 权限分层遗漏：只读分析页仅登录、`isAdmin` 误用、按钮缺权限控制、`/watchlist` 页签与 `/track` 读写不一致 | 已修复（2026-12-28）：只读分析页/读接口统一 `data:read`（`PAGE_PERMISSIONS`+侧边栏+后端路由）；`DataManage`/`NationalTm`/`FundFlow` 写按钮按 `data:write` 隐藏并避免只读时调用回补状态接口，用户管理/备份/清理北交所按 `user:manage`；`HotRank`/`Review`/`Live`/`Track`/`Auction` 的加自选按钮按 `watchlist:write`，`useWatchlistToggle` 无权限不拉自选，`AlertCenter`/`localAlerts` 以 `watchlist:write` 守卫；`/watchlist` 页面 `data:read`、写页签与添加按钮仅 `watchlist:write`，viewer 默认集合竞价；`/track` 后端 GET `data:read`、POST/DELETE `data:write`，前端只读隐藏写操作；`TestWiringEndToEnd` 增加只读 GET 200 / 写操作 403 测试 | 已解决（2026-12-28） |
| K-061 | P1-4：静态资源无缓存策略、缺失资源回退 index.html 200、每次请求读文件、Go 直连无压缩、Vite 隐藏大包告警 | 已修复（2026-12-28）：`serveSPA` 启动预读内嵌文件并计算 ETag/预压缩 gzip；`assets/*` 返回 `public, max-age=31536000, immutable`，`index.html`/SPA 回退返回 `no-cache`；支持 `If-None-Match` 304、HEAD；缺失 `/assets/*` 与带扩展名路径直接 404，仅无扩展名路由回退；Go 层按 `Accept-Encoding: gzip`（>=1KB 文本类，q=0 不压缩）返回并 `Vary: Accept-Encoding`；移除 `chunkSizeWarningLimit: 2000` 恢复默认 500KB 告警。按用户要求未做 ECharts 异步加载或独立 vendor chunk 拆分 | 已解决（2026-12-28，主包体积告警保留） |
| K-062 | P1-5：部分页面轮询/监听/防抖定时器未在卸载时清理（NationalTm 任务轮询、Portfolio 抽屉 keydown，以及其他页面同类泄漏） | 已修复（2026-12-28）：`NationalTm` 两条任务轮询迁移 `pollTask` + `AbortController`，`onBeforeUnmount` abort 并阻止在途响应回写；`Portfolio` 抽屉 keydown 成对绑定/解绑并清理搜索/blur/关闭定时器；`Watchlist`、`HotRank`、`Picker`、`TradeDatePicker` 补齐防抖/延迟定时器清理；`DataManage` 增加 `disposed` 守卫（卸载后在途请求不再创建轮询或触发下载）；`localAlerts.stopAlertEngine` 移除事件监听并在 `App.vue` 卸载时调用，全屏监听改为命名函数移除 | 已解决（2026-12-28） |
| K-063 | P1-6：关键 store 查询未纳入 PostgreSQL/MySQL 集成矩阵、写路由权限矩阵与并发边界测试不足、CI 缺 race/覆盖率门禁 | 已修复（2026-12-28，D-041）：`TestCriticalStoresIntegration` 覆盖 auth/wencai/watchlist/diary/portfolio/nationaltm 读写路径与并发边界，SQLite 常跑、PG/MySQL 经 `PG_TEST_DSN`/`MYSQL_TEST_DSN` 在 `db-matrix` 实跑；`TestWriteRoutePermissionMatrix` 覆盖全部写路由匿名 401/viewer 403/user:manage admin 403；补国家队任务 single-flight、登录限流并发、store 并发幂等测试；CI 增加 `go test -race ./...` 与 `check_backend_coverage.sh`（store >= 40%，写路由 handler >= 25%）。同时修复测试暴露的方言/并发缺陷：`0008` PG 公司行动自增序列、`UpsertNTStockBasic` 方言 upsert、auth MySQL 唯一冲突映射、`SaveDiary` 原子 UPSERT、`ApplyPortfolioCorporateAction` 先抢账本唯一键。前端 P1-6（lint/test/E2E）按用户要求不处理；govulncheck/npm audit 未接入 | 已解决后端部分（2026-12-28） |
| K-064 | P1-8：报告页 Markdown 渲染无消毒（`marked.parse` 输出直接 `v-html`，依赖“报告仅来自本仓库”假设） | 已修复（2026-12-28，D-042）：新增 `utils/reportMarkdown.ts`（marked 原始 HTML 转义 + DOMPurify 标签/属性/协议白名单 + 外链 `target=_blank rel="noopener noreferrer"`）；`Reports.vue` 改用 `renderReportMarkdown`；新增 Vitest + jsdom 消毒/外链断言（5 项通过）；`npm test` 纳入 CI 前端流程 | 已解决（2026-12-28） |
| K-065 | P2-1：API 契约与文档漂移（无 `docs/api/openapi.yaml`、请求体/权限描述泛化、状态文档过时） | 已修复（2026-12-28，D-043）：新增自动生成的 `docs/api/openapi.yaml` 与 `TestOpenAPIContract` 语义比对（完整路由装配，YAML/JSON 一致，全路由覆盖、权限分类、写路由请求体显式建模）；`docs.go` 输出 `x-required-permission`、Cookie/Bearer 认证、请求体 schema、`ErrorEnvelope`（含 `request_id`）与错误响应；`TestWriteRoutePermissionMatrix` 校验写路由权限声明与实际中间件一致；重写 `api-inventory.md`、新增 `docs/api/README.md`，README 去掉过时测试包数字并补充契约/三方言说明，`config.go` SQLitePath 注释修正，`status.md` 拆为 2026-12-28 当前状态与 `status-2026-12-24.md` 历史快照 | 已解决（2026-12-28；查询参数与成功响应 `data` 内部字段未逐接口建模，已登记边界） |
| K-066 | P2-6：自定义弹窗缺统一 Esc/焦点圈定、symbol-only 按钮缺 `aria-label`、API 错误提示直接拼接后端 message | 已修复（2026-12-28，D-044）：新增 `composables/useDialog.ts`（弹窗栈、Esc/Tab 圈定、焦点进入/归还、卸载解绑）并接入全部自定义弹窗/抽屉（App 登录与移动菜单、AlertCenter、KlineModal、EmChartModal、AuctionHistory/ValidationModal、UserManage、HotRank、FundFlow、Watchlist、NationalTm、Track、Portfolio、Review、Diary）；symbol-only 按钮与 TradeDatePicker/ThemePicker/导航补 `aria-label`/键盘操作；全局 `:focus-visible` 焦点环；新增 `api/error.ts` 统一脱敏 4xx/5xx/网络错误并移除 `err.response` 透传，`DataManage` 不再直接读原始响应；新增 Vitest 26 项（useDialog 6 + error 20）。按用户要求不对 HotRank 第三方外链做 HTTPS/代理改造（P0 已停用），不处理 P2-2 与 P2-3/4/5 | 已解决（2026-12-28） |
| K-067 | 后端整体扫描：交易日历缺行语义、组合交易/公司行动并发与零股、小游戏双盲与提前结算、问财运行并发、少量错误吞掉 | 已修复（2026-12-28）：`store.IsTradingDay` 以年度 `[min,max]` 覆盖区间判定缺行休市，区间外返回 nil；`NextOpenDays/Map` 直接查开市日；日历抓取后复查年份覆盖；问财跨年无日历按“不跳过”处理。组合新增 `ExecutePortfolioTrade` 单事务与按组合锁，公司行动冲突重读重算（最多 3 次），卖出允许一次性零股清仓；小游戏按 session 串行化、双盲同时脱敏 session 的 code/name、提前结束按可见最后一根 bar 结算并持久化持仓/现金/成本，已完成局使用已存 metrics。问财运行时按订阅串行化；auth 超级管理员保护加锁；watchlist/nationaltm 补 `rows.Err()`；dataadmin 日线任务读取股票列表失败显式记录错误；`dialect.go` 注释同步三方言。新增组合并发/回滚/送转派息/零股、小游戏提前结算/并发、问财跨年/并发、日历语义测试 | 已解决（2026-12-28） |
| K-068 | `GET /api/auction/validation` 在 HTTP 请求线程同步重算，线上单日约 24 秒、24 日超过 Cloudflare 100 秒超时（524） | 改为持久化预计算：`ComputeAndSaveValidation` 将结果写入 meta（`auction:validation:v1:<max_dates>`），每日 17:35 后定时任务预计算默认 120 日（成功幂等、失败 15 分钟冷却最多 3 次）；`GET /api/auction/validation` 只读缓存，未生成返回 404；新增 `POST /api/auction/validation/refresh`（`data:write`）提交后台任务并返回 task_id、`GET /api/auction/validation/task/:tid` 查询进度，前端轮询完成后自动刷新。同时把验证循环内逐日重复的 `CallAuctionDates`/`CallAuctionRowsForDates` 合并为一次预取（验证日 + 各日前 5 个快照日）以缩短预计算耗时；任务与定时任务按 `validationMu` 串行，等待期间已有新结果时直接复用 | 已解决（2026-12-28） |
| K-069 | 集合竞价快照接口线上原始响应约 8.9MB/5443 条，TTFB 约 4.8 秒；前端需本地筛选/排序，不能把请求 limit 降到 300 | 已修复（2026-12-28，D-047）：新增 `snapshotItemFields` 50 字段白名单（展示 17 列 + 本地筛选/排序/悬停说明/AQS 候选依赖），`buildSnapshot` 产出即裁剪，`auction:day:v2:<date>` 与 `auction:snap:v2:...` 缓存均保存精简条目；缓存 key 升 v2 旁路旧大对象，响应缓存先查、显式 date 不再额外查日期表，采集成功同时失效当日 day/snap 缓存；`sortKeys` 收敛为白名单子集，前端 `AuctionItem` 同步收窄；新增白名单/缓存/失效单测 | 已解决（2026-12-28；线上耗时待部署后复测） |
| K-076 | Python 与 Go 共库时启动报 `执行迁移 0003_wencai_subscriptions.sql: SQL logic error: no such column: user_id` | 已修复（2027-01-01）：Python 侧单租户改造已把问财表改为无 `user_id` 的全局结构，但 Go 的 `schema_migrations` 仍缺 `0003`，导致 `CREATE INDEX ... (user_id)` 失败。迁移执行器新增 `adoptExistingSchema`：四张问财表已存在且含 `question_hash` 时登记 `0003`；问财主表已无 `user_id` 时登记 `0007`；`nt_history_cost` 已有 Python 侧 `basis_date` 时只补缺失的 `calc_version`。新增共享库/旧表升级回归测试，`database`、HTTP、bootstrap 测试通过 | 已解决 |

## 关联文档

- [全局审查报告 2026-12-28](../audit/global-review-2026-12-28.md)
- [决策记录](decisions.md)
- [功能矩阵](feature-matrix.md)
- [技术债清单](../audit/technical-debt.md)
