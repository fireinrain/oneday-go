# 功能矩阵

> 状态取值：未分析 / 已分析 / 已设计 / 开发中 / 待测试 / 测试通过 / 已验收 / 暂缓 / 已批准删除。
> 只有完成行为对照与测试后才能标记「测试通过」「已验收」。
> 2026-12-21：四份子系统深度分析已完成，见 `docs/migration/analysis/`。

| 功能 | Python 位置 | Go 模块 | Vue 页面 | 状态 | 备注 |
|---|---|---|---|---|---|
| 登录 / 会话 / 权限 | `routers/auth.py`, `security.py` | `modules/auth` | Login | 测试通过 | PBKDF2 兼容；登录失败限流（5/20/900s→429）；旧令牌默认关闭（需显式开启且非默认密码）；HttpOnly Cookie 会话 + Origin/Referer CSRF 校验（D-038） |
| 用户管理 | `routers/users.py` | `modules/auth` | Users | 测试通过 | 内置管理员与最后超级管理员保护 |
| 数据库基线 / 迁移执行器 | `data/db.py` | `platform/database` | — | 测试通过 | 0001 基线 49 表，0002–0008 新增复权/公司行动/问财等表（当前 56 表），旧库自动登记；三方言 DDL |
| 健康检查 | `main.py` | `transport/http/handler/health.go` | — | 测试通过 | `/api/health`、`/api/ready` |
| 每日复盘 | `routers/review.py`, `review/engine.py` | `modules/review` | Review | 测试通过 | 5 个端点；成交额可补抓（官方源未迁移，约 0.1% 差异） |
| 策略选股 | `routers/strategy.py`, `strategy/*` | `modules/strategy` | Pick | 测试通过 | 9/9 套策略 + picker + `/pick` + pick-perf；回测由 `modules/backtest` 提供（缺 K 自动补抓见下） |
| 选股回测 | `backtest/engine.py` | `modules/backtest` | Backtest | 测试通过 | 引擎、3 个端点、逐笔对照通过；信号窗口缺 K 自动补拉（含空洞/信号日/80% 覆盖判定，K-041） |
| 选股历史 | `pick_perf.py` | `modules/strategy` | Pick | 测试通过 | 5 个端点全部迁移；收益计算前缺 K 自动补拉 |
| 自绘日 K 复权（新增） | —（新增能力，非原系统） | `shared/klineadjust` + `store/adjust_factor.go` + `klinefill/adjust.go` + `tdx/adjust.go` | `KlineModal.vue` / `api.kline` | 测试通过 | 迁移 `0004_adjust_factor.sql`（2 表，三方言）；`daily_kline` 保持原始价；`GET /api/stock/:code/kline?adjust=qfq\|hfq\|none` 默认前复权并返回 `raw_kline.pre_close`；日更 `adjust_factors` 全量同步 GBBQ，补线/查询按需兜底；自绘 K 线展示前复权、涨停用原始价；问财订阅至今表现用复权收益；真实 GBBQ 同步与 603596 样本验证通过 |
| 复权收益/回测/指标（第二阶段） | —（新增能力，非原系统） | `shared/klineadjust`（`InBasis/FromBasis/ShareMultiplier/PriceToBasis/VolumeToBasis`）、`strategy/pickperf_run.go`、`backtest/service.go`、`auction/validation.go`、`strategy/adjusted_store.go`、`store/watchlist.go`、`xuanxue`、`track`、`nationaltm`、`portfolio` | Portfolio / NationalTm | 测试通过 | 收益/回测/指标统一复权口径（D-033）；策略注入复权日线与原始 `day_pct`；跟踪按 `basis_date` 局部复权并处理确认/退出换算；国家队核心计算复权（K-051/D-035：实际披露股数、送转/配股被动剥离、配股参与推定、税后分红净成本、自动回填）；组合落地公司行动账本（D-034/K-052）；模拟交易 `game` 维持原样（D-033/K-050） |
| 问财选股（新增） | —（新增能力，非原系统） | `modules/wencai` + `handlers/wencai` | WencaiPick | 测试通过 | `POST /api/wencai/query`，`pick:run` 权限；基于 `github.com/fireinrain/wencai-go`；参数校验（问句≤200字/类型/页大小≤100）、30s 缓存、`Refresh` 强制回源、上游错误映射（403/429/401→友好提示）、按问财列元数据还原列顺序与单位；单测+真实接口联调通过；前端 `vue-tsc`/build 通过，未浏览器实测 |
| 问财收藏 / 策略订阅 / 回测（新增） | —（新增能力，非原系统） | `modules/wencai`（favorites/subscriptions/performance/values）+ `store/wencai` + `handlers/wencai/collections` + `jobs/wencai` | `WencaiPick.vue` / `WencaiFavorites.vue` / `WencaiSubscriptions.vue` | 测试通过 | 迁移 `0003_wencai_subscriptions.sql`（4 表，含 pg/mysql 方言）；2026-12-28 D-037 + `0007_wencai_global_scope.sql` 移除 `wencai_favorite`/`wencai_subscription` 的 `user_id`，收藏与订阅改为全局共享（个人使用，不按账号隔离），按 `question_hash` 全局唯一；订阅创建试查 >100 只返回 422 不落库；每个交易日 15:40–23:55 自动运行并落库 picks；支持改名/启停/删除/立即运行/运行明细/入选 K 线与回测（至今涨跌幅、均收益、胜率、最佳最差）；单测+真实接口联调通过（含周末手动运行归属最近交易日修复）；前端 typecheck/build 通过，待浏览器人工验收 |
| 数据管理 | `routers/data.py` | `modules/dataadmin` | Data | 测试通过 | 原 12/12 端点；`today` 快照与涨停原因已补齐（K-026）；另有北交所存量清理 `POST /api/data/purge-beijing`（仅 super_admin，后台任务）与 `GET /api/data/purge-beijing/:task_id` 进度查询 |
| K 线回补 | `backfill.py`, `routers/backfill_admin.py` | `modules/backfill` + `internal/jobs` | Data | 测试通过 | 7/7 端点；开关控制、按年回补 worker、日更补跑/任务轮询已迁移；停止可中断当前年份（K-040） |
| 涨停跟踪 | `routers/track.py`, `track/engine.py` | `modules/track` | Track | 测试通过 | 15/15 端点；状态流转已迁移，建议再做分值对照 |
| 资金趋势 | `routers/fundflow.py`, `fundflow.py` | `modules/fundflow` | FundFlow | 测试通过 | 10/10 端点；实时资金流直连失败时降级 socks5 代理池（D-026 修订） |
| 指数行情 | `routers/indices.py` | `modules/indices` | — | 测试通过 | 腾讯源；仅沪深主要指数白名单，北证指数（如 899050）及非白名单指数返回 400；解析/聚合有 httptest 覆盖 |
| 市场情绪 | `routers/sentiment.py` | `modules/sentiment` | — | 测试通过 | AShareHub 抓取 + 缓存 + stale 回退；真实上游待联调 |
| 全网热榜 | `routers/hot_rank.py`, `rank_fetcher.py` | `modules/hotrank` | HotRank | 测试通过 | 7 个端点全部迁移；capture 现需 data:write；拟合快照兜底未迁移；原第三方全网热度列表 iframe/代理已按北交所排除规则停用（410） |
| 盘面动态 | `routers/live.py`, `market_live.py` | `modules/live` + `hithink` | Live | 测试通过 | 7 个端点；同花顺 changes/popularity 接入官方 hithink，未配置 Key 时 503 |
| 自选观察 | `routers/watchlist.py` | `modules/watchlist` | Watchlist | 测试通过 | 后端 13/13；前端为原页面源码；区间涨幅缺 K 时补 180 天；整组路由校验 `watchlist:write`（未登录 401 / viewer 403），已补 bootstrap 全端点权限测试 |
| 曾涨停观察 | `routers/zengzt.py` | `modules/zengzt` | Watchlist | 测试通过 | 15 交易日滚动、档位与次数 |
| 可转债观察 | `routers/cb_volume.py`, `cb_fetcher.py` | `modules/cbvolume` | Watchlist | 测试通过 | 2/2 端点；观察池、懒补全、手动 backfill、凌晨重扫均已迁移 |
| 加密观察 | `crypto.py` | `modules/crypto` | Watchlist | 测试通过 | CoinLore + Gate.io；前端页签联调通过 |
| 美股观察 | `routers/usmarket.py` | `modules/usmarket` | Watchlist | 测试通过 | 腾讯行情 312 只 + 4 指数；前端页签联调通过 |
| 集合竞价 | `routers/auction.py`, `auction.py`, `auction_logic.py` | `modules/auction` | Watchlist | 测试通过 | 5/5 端点：dates/snapshot(AQS v2)/history/validation/capture；自由流通市值与历史验证已迁移；09:26~09:29 自动采集已注册（auction Job）；历史验证改为收盘后 17:35 后台预计算持久化（D-046），`GET /validation` 只读缓存，`POST /validation/refresh` 异步重算 + `GET /validation/task/:tid` 查询；2026-12-29 起只处理最新验证快照日前 30 个自然日内有涨停记录的股票，快照流式读取（K-070） |
| 模拟游戏 | `routers/game.py` | `modules/game` | Game | 测试通过 | 6/6 路由；随机选股与分时模式已迁移 |
| 组合模拟 | `routers/portfolio.py` | `modules/portfolio` | Portfolio | 测试通过 | 8/8 端点；缺 K 时补 400 天或指定日；已按 D-034 落地公司行动账本：送转加股、配股扣款、现金分红入账，详情新增 `corporate_actions`/`dividend_income`，前端展示公司行动流水；复杂/历史边界见 K-052 |
| 复盘日记 | `routers/diary.py` | `modules/diary` | Diary | 测试通过 | 10 个端点全部迁移；导入/导出含 md/txt 解析；整组路由校验 `diary:write`（未登录 401 / viewer 403），已补 bootstrap 全端点权限测试 |
| 每日报告 | `routers/report.py` | `modules/report` | Reports | 测试通过 | 4/4 端点；本地优先 + GitHub 回退 |
| 玄学预测 | `routers/xuanxue.py`, `xuanxue/*` | `modules/xuanxue` | Xuanxue | 测试通过 | 9/9 端点；日历/行业/盘局/个股/回测/预测/结算；整月涨停计数为真实计数（K-022/K-044） |
| 国家投资 | `routers/nationaltm.py`, `nationaltm/*` | `modules/nationaltm` | NationalTM | 测试通过 | 20/20 端点；`prev_row` 已按 D-023 修订为每行更新（变动分析识别增持/减持）；基本面衍生字段现状见 D-025；股东/历史成本字段标准化（K-044）；复权口径补齐（D-033/D-035：VWAP 与盈亏按报告期复权，原始 `curr_price` 保留；`nt_history_cost` v2 实际披露股数/名义净成本与 `basis_date/calc_version`；送转/配股被动剥离、配股参与推定、税后分红；旧档案自动回填、旧分析全量重建；剩余边界见 K-051） |
| 后台调度 | `scheduler.py` | `internal/jobs` | — | 测试通过 | 8 个 Cron Job（nt-sync / hot-rank / cb-rescan / proxy / auction / daily / backfill / wencai-subscriptions）；日更轻量组 9 步 + 重活组 11 步；代理池刷新每 30 分钟检查、距上次刷新 > 6 小时重拉（D-026） |
| 行情数据源 | `data/fetcher.py` 等 | `platform/marketdata` | — | 测试通过 | `injoyai/tdx` v2.3.0 + 腾讯/东财/财联社/同花顺官方 hithink |
| 数据库访问 | `data/db.py`, `store.py` | `platform/database` | — | 测试通过 | SQLite / PostgreSQL / MySQL 三方言 + 迁移与备份 |
| 统一响应 / 错误 | `responses.py` | `shared/httpx` | — | 测试通过 | 信封格式保持一致 |
| Redis 缓存 | `cache.py` | `platform/cache` | — | 测试通过 | 熔断 + 降级 + single-flight；多数模块已接入 |
| 前端工程骨架 | `web/vite-app` | `web/` | 全部 | 测试通过 | 原前端源码整体移植，构建通过，CSS/结构像素级一致 |
| 前端公共交互 / 可访问性（新增） | —（新增能力） | `web/src/composables/useDialog.ts`、`web/src/composables/usePoll.ts`、`web/src/api/error.ts`、`web/src/utils/reportMarkdown.ts` | 全部弹窗与表单页面 | 测试通过 | `useDialog` 统一弹窗栈/Esc/Tab 焦点圈定/焦点归还；全部自定义弹窗与抽屉已接入；symbol-only 按钮补 `aria-label`、统一 `:focus-visible` 焦点环；`describeApiError` 对 5xx/危险内部信息做前端兜底；Vitest 3 文件 31 项通过（P2-6 / D-044）；真实浏览器键盘回归未做 |
| 前端轮询治理（新增） | —（新增能力） | `web/src/composables/usePoll.ts`、`useCnTradingSession.ts`、`utils/marketSession.ts`、`alerts/localAlerts.ts` | 全部轮询页面 | 测试通过 | 2026-12-29 D-048：统一交易日历缓存与时段纯函数；`usePoll` 支持 `when` 响应式门控+轻量唤醒；A 股实时仅交易日 9:15-11:30/13:00-15:00，盘后数据首屏+手动/有限窗口低频，新闻热榜盘后降频夜间停，美股按纽约时段，加密 24h，任务进度仅 queued/running；本地预警 API 同样门控；Vitest 50 项 + build 通过；设计文档 `docs/architecture/frontend-polling.md`；美股节假日历未接入（K-075） |
| 登录页 | 前端登录框 | `web/src/views/Login.vue` | Login | 测试通过 | 独立现代化登录首页；全站强制登录（后端中间件 + 路由门禁） |
| 每日复盘页 | `views/Review.vue` | `web/src/views/Review.vue` | Review | 测试通过 | 原页面源码；Go 后端数据渲染正常，样式与 Python 版一致 |
| 资金趋势页 | `views/FundFlow.vue` | `web/src/views/FundFlow.vue` | FundFlow | 待测试 | 浏览器渲染与接口取数通过；交互未逐项验证 |
| 数据管理页 | `views/DataManage.vue` | `web/src/views/DataManage.vue` | Data | 待测试 | 同上 |
| 策略选股页 | `views/Picker.vue` | `web/src/views/Picker.vue` | Pick | 待测试 | 同上 |
| 问财选股页签 | — | `web/src/views/WencaiPick.vue`（嵌入 Picker 第 4 个页签） | — | 待测试 | 自然语言提问、示例/最近查询（localStorage）、动态列+单位/亿万格式化、本页列头排序、分页、`+自选`、点击股票看日 K、缓存命中/强制刷新标识、`?tab=wencai` 直达；构建通过，待浏览器逐项验收 |
| 复盘日记页 | `views/Diary.vue` | `web/src/views/Diary.vue` | Diary | 测试通过 | 浏览器实测：写日记落库并刷新列表 |
| 每日报告页 | `views/Reports.vue` | `web/src/views/Reports.vue` | Reports | 测试通过 | 浏览器实测：切换报告正文 |
| 玄学预测页 | `views/Xuanxue.vue` | `web/src/views/Xuanxue.vue` | Xuanxue | 测试通过 | 浏览器实测：六个接口 200、盘局渲染 |
| 国家投资页 | `views/NationalTm.vue` | `web/src/views/NationalTm.vue` | NationalTM | 测试通过 | 浏览器实测：重算任务 done（11719 行） |
| 后台任务池 | `tasks.py` | `platform/tasks` | — | 测试通过 | 固定 Worker + 有界队列、超时/取消/panic recover/关闭接纳；结果 TTL 2 小时，对外状态为 queued/running/done/error（前端已适配） |
| 交易日服务 | `store.py`, `main.py` | `store` + `modules/calendar` | — | 测试通过 | HTTP 已接入；日历年抓取已原生移植（K-017） |
| 组合根 / 装配 | `main.py` | `internal/bootstrap` | — | 测试通过 | bootstrap 唯一 Composition Root；Router 只处理 HTTP（wire_* 拆分） |
| 架构守卫 | — | `internal/archtest` | — | 测试通过 | 静态检查包依赖方向，随 `go test ./...` 执行 |
| API 文档 | FastAPI `/api/docs`、`/api/openapi.json` | `transport/http/docs.go` + `internal/transport/http/apidocs_contract.go` | — | 测试通过 | `docs/api/openapi.yaml` 自动生成并签入；运行时 `/api/docs`（Swagger UI）与 `/api/openapi.json` 同源输出；`TestOpenAPIContract` 校验契约与全量路由一致（P2-1 / D-043） |
| 模块边界 | `routers/` + 业务 Service | `modules/*` + `transport/http/handlers/*` | — | 测试通过 | 27 个业务模块的 HTTP 适配已迁出 modules；22 个模块通过 `ports.go` 定义 Store 小接口（*store.Store 天然满足）；archtest 白名单 0 项 |
| 北交所/北证/新三板排除（硬性规则） | —（数据边界规则） | `shared/stockcode` + Store 过滤 + 各模块/数据源 | 全部页面输入校验 | 测试通过 | 2026-12-28 D-036：只处理沪深股票与内容；4/8/92 前缀、BJ/BSE 标识、北证指数、含北交所/北证/新三板文本的问句与记录全部拦截/过滤；前后端双保险；详见 `docs/architecture/beijing-exchange-exclusion.md`；已提供「数据管理 → 本地状态 → 清理北交所」线上物理清理按钮与 `POST /api/data/purge-beijing` / `GET /api/data/purge-beijing/:task_id`（超级管理员、二次确认、后台异步、进度轮询、清理后按需重算统计）；生产库是否执行由线上操作者确认（K-053） |
