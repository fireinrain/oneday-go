# 迁移进度

## 2026-12-28（国家队 K-051 深度补齐 · 第五阶段）

### 已完成

- 迁移 `0006_nationaltm_history_cost_v2.sql`（三方言）：`nt_history_cost` 新增 `basis_date VARCHAR(16)`、`calc_version INTEGER NOT NULL DEFAULT 1`；不新增表（仍 56 张）。
- `nationaltm/adjust.go`：重构为 `CalcSingleHolderSeries` 按披露期重建状态：送转自动加股不计成本；配股按披露股数增量推定参与比例（0~1），被动股数单列 `PassiveDelta/BonusShares/RightsShares`，超出足额配股部分才归主动增持、低于仅送转部分归主动减持；现金分红按机构类型简化税后冲减净成本；主动增持按报告期 90 日 VWAP×0.95、减持按移动平均净成本结转；>180 天重置持有段；首期缺行情标记 `CostKnown=false`；同一报告期 `TOP10/TOP10_FLOAT` 去重优先 `TOP10`。
- `nationaltm/historytrace.go` + `store/nationaltm.go`：`NTHistoryCostRows/NTHistoryCosts` 读取 v2 字段；`UpsertNTHistoryCost` 改为 `store.NTHistoryCostRecord`；`RunHistoryTrace` 写入实际披露股数/名义净成本/`basis_date`/`calc_version=2`；增量考古目标纳入 `calc_version<2` 旧档案。
- `nationaltm/engine.go`：`RunAnalysis` 自动回填/升级缺失、旧版或落后于最新披露的 `nt_history_cost`，并用当期披露序列重建 `nt_positions_analysis`；成本/当前价换算按持有人视角事件（税后分红、按参与比例缩放配股）；`generateChangeAnalysis` 剥离送转/配股被动变化，纯被动不再误报增持/减持，被动与主动抵消/叠加分别列示；`RepairAnalysis` 改为直接全量重建。
- 前端：`NtHistoryCost` 接口补 `basis_date/calc_version`；`NationalTm.vue` 历史成本表头改为“回溯净成本/最新披露持股(万股)/净成本投入(万)/口径基准”。
- 测试：更新原有跨除权断言（送转后成本 4.75、实际股数 200、净投入 950 万元；跨除权盈亏 15.79%；修复 profit_opt 21.88%）；新增 `k051_test.go` 覆盖配股未参与/半额/足额/超额主动增持、红利税（0%/10%）、TOP10 与 TOP10_FLOAT 去重、变动文案主动/被动拆分；`adjust_test.go` 增加旧 `nt_history_cost` 自动回填与重复披露只生成一条分析结果断言。
- 文档：D-035、K-051、D-033、feature-matrix、data-lineage、migrations README。

### 已知边界（公开披露数据限制）

- 披露数据只有报告期期末持股，无法还原区间内每笔主动买卖的精确时点；按“区间持续持有 + 除权日顺序模拟”拆分，主动增减归集到报告期，配股与主动买卖同区间时参与比例只能推定。
- 红利税为简化假设：长期国家队机构 0%、其他机构 10%，不构成税务意见；不处理持股期限分档、红利税递延到卖出等细则。
- `nt_history_cost` 自动回填基于本地 `nt_shareholders` 可见披露；更早的完整历史仍需 `RunHistoryTrace(full)` 全量考古，增量考古会自动重试旧版本档案。
- `nt_positions_analysis.curr_price` 仍为原始最新价，跨除权日不可直接与复权盈亏率相减核对。

### 验证

- 后端：`gofmt -l internal` 无输出；`go vet ./...`、`go build ./...`、`go test ./...` 全部通过（`internal/modules/nationaltm` 全量测试通过，含新增 K-051 配股/红利税/去重/文案/自动回填用例；数据库迁移三方言集成测试通过，表数仍为 56）。
- 前端：`web` 下 `npm run build`（含 `vue-tsc -b`）通过。

## 2026-12-28（组合 portfolio 公司行动账本 · 第四阶段）

### 已完成

- 迁移 `0005_portfolio_corporate_actions.sql`（三方言）：`portfolio_position.opened_at` 记录当前持仓段首次买入日；新增 `portfolio_corporate_action` 幂等账本（唯一键 `portfolio_id+code+ex_date`），记录事件快照、股数/成本/现金变动、状态与说明；新库 56 张表。
- `store/portfolio.go`：`UpsertPortfolioPosition` 写入/保留 `opened_at`；新增 `ApplyPortfolioCorporateAction`（事务：查重 -> 更新持仓并清空旧价 -> 更新组合现金/已实现 -> 写流水）、`PortfolioCorporateActions`、`PortfolioDividendIncome`；`DeletePortfolio` 同步清理流水。
- `modules/portfolio/corporate.go` + `service.go`：
  - `applyCorporateActions` 懒结算：送转加股摊薄成本、现金分红（含税简化）入现金与已实现、配股默认自动足额参与（现金不足整笔放弃并记 `partial`/`skipped` 原因），事件按除权日排序；`ex_date > opened_at` 判断享权，除权日当天买入不享权。
  - `Trade` 成交前先结算至成交日再按原始价撮合；`Detail/snapshot`、`Refresh`、`RefreshAll`（盘后 `portfolio_refresh`）自动补记；`adjust_factors` 日更顺序在组合刷新之前。
  - 组合指标新增 `dividend_income`，`realized` = 卖出已实现 + 累计分红；详情响应新增 `corporate_actions`。
- 前端 `Portfolio.vue` + `api/index.ts`：新增“公司行动”流水表（除权日、方案说明、股数/现金变动、成本、状态）与“累计分红”展示。
- 测试：新增 `modules/portfolio/corporate_test.go` 覆盖送转+派息、配股足额/不足/部分、除权日买入不享权、除权日卖出先结算，以及重复查询/刷新幂等。
- 文档：`docs/architecture/corporate-action-ledger.md` 更新为组合已实施/模交未实施；D-034、K-052、K-050、feature-matrix、data-lineage、migrations README。

### 已知边界（K-052）

- 不做历史交易全量重放：旧库 `opened_at` 迁移按最早买入交易回填，旧持仓若曾在除权日前后部分买卖需人工核对；旧 `portfolio_trade.pnl` / 历史 `portfolio_nav` 不回溯重算。
- 补录早于已处理除权日的交易不会回溯调整，建议按时间顺序录入或重建组合。
- 现金分红按含税不扣红利税；配股默认自动足额参与，不支持逐事件选择参与/放弃；送转/配股股数四舍五入取整，不考虑碎股/停牌特殊规则。
- 模拟交易 `game` 仍按用户确认维持原样。

### 验证

- `gofmt -l internal` 无输出；`go vet ./...`、`go build ./...`、`go test ./...` 全部通过（含新增 `TestCorporateAction*` 与迁移表数 56 断言）。
- 前端 `npm run build`（含 `vue-tsc -b`）通过。

## 2026-12-28（国家队持仓复权口径补齐 · 第三阶段）

### 已完成

- `shared/klineadjust`：新增 `ShareMultiplier(fromDate,toDate,events)`（区间送转/配股股数倍率）、`PriceToBasis(price,baseDate,date,events)`（任意日原始价换算到指定基准，date 早/晚于基准分别走 QFQ/InBasis）、`VolumeToBasis(volume,baseDate,date,events)`（成交量按股数倍率折算到基准股本），并补跨除权单测。
- `nationaltm` 核心计算改复权口径：
  - 新增 `nationaltm/adjust.go`：`windowVWAPInBasis` 对窗口内每日原始 VWAP（`amount/(volume*100)`）和成交量都换算到基准日再加权；无除权事件时退化为原 `SUM(amount)/(SUM(volume)*100)`，结果与改造前完全一致。
  - `CalcSingleHolder` 保留旧签名转调 `CalcSingleHolderAdjusted`：连续持有段以 `first_buy_date` 为基准，90 日买入 VWAP 按基准复权，买入/卖出股数按 `ShareMultiplier` 折算到基准股本，返回成本/股数/投入均为基准口径；`RunHistoryTrace` 读取 `adjust_factor` 后调用，写回 `nt_history_cost`。
  - `engine.RunAnalysis` / `RepairAnalysis`：读取 `NTLatestDates`（每票最新交易日）和 `adjust_factor`；30/60/90 日 VWAP 换算到报告期 `end_date` 基准；原始最新价保留写入 `curr_price` 供展示与市值计算，但盈亏率/状态/`change_analysis` 用「折算到报告期基准的现价」对比同基准的成本；`nt_history_cost` 的历史成本按 `first_buy_date -> end_date` 换算后再对比。
  - `store/nationaltm.go` + `ports.go`：新增 `AdjustEvents` / `AdjustEventsMany`、`NTMarketRowsRange`、`NTLatestDates`。
- 测试：新增 `nationaltm/adjust_test.go` 覆盖 `CalcSingleHolderAdjusted` 跨 10 转 10、`RunAnalysis`/`RepairAnalysis` 跨除权（原始现价 5.5 展示、复权盈亏 10%、修复 `profit_rate_opt=0.1579`）、`RunHistoryTrace` 从 `adjust_factor` 读取事件（cost 9.5 / shares 150 / invest 1425）。
- 文档：`decisions.md`（D-033）、`known-issues.md`（K-050、新增 K-051）、`feature-matrix.md`、`data-lineage.md`。

### 已知边界（复杂规则，只记录不实现）

- 东财股东披露股数变化不剥离送转/配股导致的被动增减：`diff>0` 仍按「买入」、`diff<0` 仍按「卖出」处理；送转后披露股数增加会被当作买入，按 `ShareMultiplier` 折算为基准股本，因此基准股数不完全等于实际披露股数，`total_shares`/`total_invest` 为基准口径。
- 未处理配股是否参与、现金红利税、股东报告期与实际除权日之间的精确对应/买入时点拆分。
- 历史 `nt_history_cost` 旧数据不会自动回溯；需重新执行 `RunHistoryTrace(full)`（UI 历史追溯全量模式）才会按新口径重算。旧 `nt_positions_analysis` 需重跑 `RunAnalysis` 或修复分析后刷新。
- `nt_positions_analysis` 的 `curr_price` 仍为原始最新价（展示/市值不变）；`profit_rate`/成本区间为复权口径，两者跨除权日不可直接相减核对。

### 验证

- `gofmt -l internal` 无输出；`go vet ./...`、`go build ./...`、`go test ./...` 全部通过（含新增跨除权测试）。
- 前端 `npm run build` 通过。

## 2026-12-28（复权口径全量审计：收益/回测/策略/跟踪统一 · 第二阶段）

### 已完成

- `shared/klineadjust`：新增 `InBasis(price, baseDate, date, events)`（把 date 原始价换算回 baseDate 原始价轴，局部后复权）与逆变换 `FromBasis`；`AdjustRows` 同步调整 `vwap`。
- 收益与回测：
  - `strategy/pickperf_run.go`：买卖价按买入日基准换算，`open_2/close_2/r_oo/r_oc/r_co/r_cc/n_*` 全部复权口径；封死涨停判断仍用原始 `pre_close`；新增跨除权单测（10 转 10 后 `r_cc≈2.83%`）。
  - `backtest/service.go`：T+1 竞价缺口用除权参考昨收，T+2 卖出价用 `InBasis` 回到买入日基准；T 日昨收优先读原始日线收盘（`sig.Price` 来自策略复权序列，不能直接当原始价），仅缺失时回退信号价；新增跨除权单测（T+1 除权，gap=5%，pnl≈2.86%）与 `rawSignalClose` 回归测试。
  - `auction/validation.go`：T+1 跌停判断用 `ReferenceClose`，退出收益率与 MFE/MAE 日线用 `InBasis`；新增跨除权单测（000001 10 转 10 后平均净收益≈2.528%）。
- 策略与指标：
  - 新增 `strategy/adjusted_store.go`：为所有策略提供以查询末日为基准的前复权日线，并注入 `day_pct`（原始收盘相对除权参考昨收）与复权 `vwap`；5 个策略逻辑文件改用 `dayPctOf`（`mabreak/moneyflow/limitup_pullback/zhaban/trendresonance`），避免把除权缺口当成涨停/放量。
  - `store/watchlist.go` `KlineRecentMAPct`：按最新日期为基准前复权后计算均线与区间涨幅；新增跨除权单测。
  - `modules/xuanxue`：`Predict` 昨收用除权参考昨收，`techMetrics`/`Settlement`/`kline5d` 使用前复权序列；新增 `kline5d` 跨除权单测（5 日涨幅应为 +9.0% 而非 -45.5%）。
- 涨停跟踪：
  - 新增 `track/adjust.go`（`rowsToBaseForward` / `rowsToBaseBackward` / `fromBasisAny`）；建池前历史日线 QFQ 到 `zt_date`，后续日线 `InBasis` 回基准。
  - `RefreshOne`/`RefreshEntered` 按 `basis_date` 计算均线、支撑、回撤、止损/止盈/移动止盈；`Confirm` 把涨停日基准的 `entry_price/entry_stop` 换算到入场最新日原始价并同步写顶层字段；`Exit` 把退出价换算回 `basis_date` 基准。
  - 新增 `RefreshEntered` 跨除权（不触发假止损，peak 正确）与 `Confirm/Exit` 跨除权专项单测。
- 文档：`decisions.md`（D-033）、`known-issues.md`（K-050）、`feature-matrix.md`、`data-lineage.md`；新增 `docs/architecture/corporate-action-ledger.md`（组合/模拟交易账本调研存档，**暂不实施**）。

### 已知边界

- 组合 `portfolio` 与模拟交易 `game` 经用户确认（2026-12-28）**维持原样**：直接记录，暂不考虑送转调整持股数、配股扣款、现金分红入账这些因素，不做代码改动，也不作为待办。
- 历史已写入的 `picked` 表现与 `track_daily` 行不自动回溯重算；旧 `track_pool` 无 `basis_date` 的记录继续走原始价逻辑（不做历史迁移）。
- `xuanxue` 的成交量比等量能指标未做送转股本体量调整。

### 验证

```
go test ./internal/shared/klineadjust       通过
go test ./internal/modules/strategy         通过
go test ./internal/modules/backtest         通过
go test ./internal/modules/auction          通过
go test ./internal/modules/watchlist        通过
go test ./internal/modules/xuanxue          通过
go test ./internal/modules/track            通过
```

## 2026-12-28（复权因子体系：原始日线 + GBBQ 因子 + 前复权自绘 K 线）

### 已完成

- 新增迁移 `0004_adjust_factor.sql`（SQLite/MySQL/PostgreSQL 三方言）：
  - `adjust_factor(code,date,fenhong,peigujia,songzhuangu,peigu,qfq_mul,qfq_add,source,updated_at)`
    按除权除息日保存通达信 GBBQ XRXD 事件；`daily_kline` 保持不复权原始价不动；
  - `adjust_factor_sync` 记录 `code='*'` 全市场同步与单只按需同步时间，避免重复抓取；
  - 迁移后新库 55 张表。
- 新增 `shared/klineadjust`：按「每 10 股」口径的仿射复权（现金分红/送转/配股精确），
  提供 `qfq`、`hfq`、`none` 以及 `pre_close`（除权参考昨收）计算；单测覆盖送转、分红、配股、多事件复合。
- 数据源与同步：
  - `tdx.Provider.AllAdjustEvents` 每日 HTTPS 下载一次 `gbbq.zip`（约 6MB、6.9 万条 XRXD），
    `AdjustEvents(code)` 通过 `GetGbbq` 单只兜底；
  - `klinefill.FactorSyncer`：`SyncAll` 原子全量替换；`EnsureCode` 按 24h TTL 单只兜底；
  - 日更重活组新增 `adjust_factors` 步骤（全市场日线更新之后执行）；
  - `klinefill.Ensurer` 在补线写入或命中缓存时顺带确保因子最新（失败仅告警不阻断 K 线）。
- `GET /api/stock/:code/kline` 新增 `adjust=qfq|hfq|none`（缺省 `qfq`）：
  - 返回 `kline` 复权序列 + `raw_kline` 原始序列（带 `pre_close` 除权参考昨收）、`adjust`、`factor_count`；
  - 非法 `adjust` 返回 422；涨停判断仍用原始价，不拿复权价硬比。
- `KlineModal.vue` 展示默认前复权，涨停标注改读 `raw_kline` + `pre_close`，标注价跟随复权价格轴；
  区间统计使用复权序列；`api.kline` 默认 `adjust=qfq` 并补充类型。
- 问财策略订阅「选出后至今表现」：入选价按区间除权事件折算到最新基准后计算收益，
  避免除权日造成假亏损（例如 603596 除权后应约 +2.3%，不是 -28%）。
- 文档：`migrations/README.md`、`decisions.md`（D-032）、`known-issues.md`（K-049）、`feature-matrix.md`。

### 验证

```
gofmt -l internal                      无输出
go build ./...                       通过
go test ./internal/...               全部通过
go vet ./...                         通过
cd web && npm run build              vue-tsc + vite build 通过
真实 GBBQ 同步（临时库）              69,803 条事件；603596 qfq 27.11→19.0915、hfq 19.53→59.5689
```

未完成/说明：MySQL/PostgreSQL 真实库迁移仍依赖 CI `db-matrix`；本地无 PG/MySQL 实例未实跑。

## 2026-12-27（修正国家队 prev_row：变动分析不再恒为首见）

### 已完成

- `modules/nationaltm/engine.go`：`prevRow` 改为每处理完一行就更新（去掉 `if isLatest`
  限制），后续披露期可正确对比上一期持仓并生成「未变 / 增持 / 减持」文案；
  Python 原项目不改动。修订 decisions.md D-023，K-023 移入 known-issues「已解决」。
- `engine_test.go`：中央汇金最新行断言为 `(20251231) 🔺 披露增持20.0% | 60日VWAP≈10.00, 现价较其+20.0%`，
  首期仍为 `🆕 首次观察持仓`；补充社保基金带历史回溯成本的增持文案断言。

### 验证

```
gofmt -l ./internal/modules/nationaltm   无输出
go test ./internal/modules/nationaltm/   ok
```

## 2026-12-25（第一百五十二轮：Go 实现 socks5 代理池，修订 D-026）

### 已完成

- 新增 `backend/internal/platform/marketdata/proxypool`（对齐 Python `app/proxy_pool.py`）：
  - 节点来源 GitHub `HankNovic/ProxyClean` 的 `SOCKS5.txt`，只保留 `#cn` 节点，
    Redis key `proxy_pool:socks5_cn`（TTL 24h，经 `platform/cache` 的 JSON 读写）；
  - **仅作为特定数据请求失败时的 fallback**：先直连 emdatah5 镜像，再直连 push2；
    全部失败或 data 为空后才依次尝试 socks5 代理；域名由代理解析（等价 `socks5h`，
    使用 `golang.org/x/net/proxy`）；
  - 候选顺序：直连 → sticky（上次成功节点，1 小时内）→ 列表轮转（跳过冷却）；
    失败节点冷却 120 秒、最多 6 个候选；全部冷却时重置一次；
  - `RefreshProxies` / `TryLoad`：拉取失败时回退 Redis/旧内存，带日志与冷却清理；
- `eastmoney.Source` 增加 `WithProxyPool`，`RealtimeCapitalFlow` 在配置代理池时
  改走 `FetchCapitalFlow`（直连两个 URL → 代理只用 `urls[0]`）；
- `bootstrap/wire_infra.go` 创建代理池并只注入 `emSource`；
- `bootstrap/wire_jobs.go` 注册 `jobs.ProxyPoolJob`（第 7 个 Cron Job，每 30 分钟检查，
  距上次刷新 > 6 小时重拉），与 Python `_proxy_loop` 一致；
- 修订 `docs/migration/decisions.md` 的 **D-026**，并更新
  `known-issues.md`（K-028）、`marketdata-capabilities.md`、`feature-matrix.md`、
  `status.md`、`technical-debt.md`。

### 验证

```
gofmt -l .                          无输出
go vet ./...                       通过
go test ./...                      54 个测试包全部通过
go test -race ./internal/platform/marketdata/proxypool/ ./internal/platform/marketdata/eastmoney/ ./internal/bootstrap/ ./internal/jobs/
                                     全部通过
go test -v ./internal/archtest/    已检查 240+ 个 Go 文件，规则全部通过（白名单 0 项）
```

新增测试：
- `proxypool`：`TestParseProxies`、`TestFetchCapitalFlowDirectSuccessNoProxy`、
  `TestFetchCapitalFlowDirectSecondURLSuccess`、`TestFetchCapitalFlowFallbackToProxy`、
  `TestFetchCapitalFlowAllFail`、`TestCandidatesStickyAndCooldown`、
  `TestAllCoolingDownResetsOnce`、`TestRefreshRedisAndTryLoad`；
- `eastmoney`：`TestRealtimeCapitalFlowProxyFallback`（直连两个 URL 均失败后代理只用
  urls[0]）。

## 2026-12-25（第一百五十一轮：对齐 Python 功能——登录限流、旧令牌关闭、完整日更与 OpenAPI 文档）

### 已完成

- **登录失败限流**（对齐 Python `app/login_guard.py`）：
  - `modules/auth/loginguard.go`：固定窗口，同 (IP, 账号) 默认 5 次、同 IP 默认 20 次、
    窗口 900 秒；登录成功只清账号桶，IP 桶保留至窗口结束；
  - `Service.LoginWithLimit(ctx, req, ip)`：超限返回 HTTP 429
    `{"message":"登录尝试过多，请 N 秒后再试"}`；只对 401 凭证失败计数；
  - Handler `Login` 通过 `ClientIP`（X-Forwarded-For → X-Real-IP → RemoteAddr）
    传入 IP；配置 `[auth] login_max_fails / login_ip_max_fails / login_window_sec`
    （环境变量 `LOGIN_MAX_FAILS` / `LOGIN_IP_MAX_FAILS` / `LOGIN_WINDOW_SEC`）。
- **旧版派生稳定令牌默认关闭**（对齐 Python `5fa43ec6`）：
  - `auth.Config.AllowLegacyToken` 默认 false；仅显式
    `[auth].allow_legacy_token=true`（或 `AUTH_ALLOW_LEGACY_TOKEN=1`）**且**管理员密码
    不是默认 `admin123` 时才接受旧令牌；默认配置下 `ResolveToken(LegacyToken(...))`
    返回 nil；
  - `ResolveToken` 在 `legacyToken == ""` 时不比较，避免空串匹配；
  - `backend/configs/config.toml` 增加 `[auth]` 配置段。
- **日更任务步骤补齐**（对齐 Python `scheduler._run_light_steps` / `_job`）：
  - 新增 `bootstrap/wire_daily.go`，轻量组：`pool`、`pool_catchup`（近 10 日缺失涨停池）、
    `market_amount`（status=failed 计失败）、`market_amount_backfill`（近 10 日回补）、
    `snapshot`、`sector_flow`、`rank_boards`（创业板权重 TOP12 + 成交额 TOP20 落库）、
    `track_catchup`（近 20 个有池交易日补入池）、`yesterday_zt`（昨涨停表现落库）；
  - 重活组：`related_klines`（当日池/快照/跟踪/组合相关标的日线增量）、
    `market_klines`（全市场日线增量）、`portfolio_refresh`（持仓刷新 + 当日净值快照）、
    `track_refresh`、`track_purge`（废票清理，meta `track_purge` 当日幂等）、
    `pick_perf`、`reconcile_orphans`、`kline_year_stat`、`wal_checkpoint`、`health`（数据体检）；
  - 新增 `portfolio.Service.RefreshAll`、`dataadmin.KlineJobManager.RefreshIncremental`、
    `store.Checkpoint`、`store.SaveYesterdayZTPerf` / `YesterdayZTPerfExists`、
    `live.Service.CaptureYesterdayZT`；
  - 日更日志记录各步骤结果与失败步骤。
- **OpenAPI 文档端点**（对齐 Python FastAPI 自带文档）：
  - 新增 `transport/http/docs.go`：`GET /api/openapi.json`（动态汇总所有已注册
    `/api/*` 路由，OpenAPI 3.0.3，含 tags、路径参数、Bearer 安全方案、统一信封 schema、
    `:param` → `{param}`）、`GET /api/docs`（Swagger UI 页面，指向 `/api/openapi.json`）；
  - `isPublicAPIPath` 放行 `/api/docs`、`/api/openapi.json`（与 Python
    `_PUBLIC_API_PATHS` 一致）；Router 挂载完业务路由后注册文档端点。
- **文档同步**：`docs/architecture/backend.md`、`docs/migration/feature-matrix.md`、
  `known-issues.md`（K-048）。

### 验证

```
gofmt -l .                       无输出
go vet ./...                    通过
go test ./...                   54 个测试包全部通过
go test -race ./internal/modules/auth/ ./internal/platform/tasks/ ./internal/bootstrap/ ./internal/transport/http/...
                                  全部通过
```

新增测试：
- `auth`：`TestLoginGuardLimits`、`TestLoginGuardSuccessClearsAccountOnly`、
  `TestLoginWithLimitHTTP429`、旧令牌默认关闭/默认密码拦截/显式开启；
- `handlers/auth`：`TestLoginRateLimitHTTP`（429 信封 + 其它 IP 不受影响）；
- `bootstrap`：`TestCatchUpRecentPools`、`TestRelatedCodes`、`TestShiftDateStr`；
- `live`：`TestCaptureYesterdayZT`；`portfolio`：`TestRefreshAll`；
  `dataadmin`：`TestRefreshIncremental`；
- `transport/http`：`TestAPIDocsEndpoints`、`TestAPIDocsPublicWithAuth`。

## 2026-12-25（第一百五十轮：注册竞价自动采集调度任务）

### 已完成

- `bootstrap/wire_modules.go`：将 `auction.Service` 的创建提前到挂载闭包之外并保存到
  `moduleWiring.auctionSvc`，确保 `wireJobs` 可以拿到实例。
- `bootstrap/wire_jobs.go`：注册 `jobs.AuctionJob`（第 6 个 Cron Job）：
  - 每 20 秒检查，交易日的 09:26~09:29 自动调用
    `auction.Service.Capture(ctx, "", false)`（与 Python `_auction_loop` 一致）；
  - `Capture` 内部自带「今日已采集」幂等与覆盖率/退避重试；
  - 采集状态非 `cached` 时输出结构化日志
    （date/status/count/kept/total/coverage/dead_batches/attempt）。
- 测试：`TestJobsRegisteredBeforeStart` 断言启动前注册 6 个 Cron 任务；
  `jobs.TestAuctionJob` 覆盖周六/9:27/9:30 与非交易日/交易日分支。

### 验证

```
gofmt -l .                                      无输出
go vet ./...                                   通过
go test ./...                                  54 个测试包全部通过
go test -race ./internal/bootstrap/ ./internal/jobs/
                                                 全部通过
真实进程：
  {"msg":"后台调度已启动","jobs":6}
```

## 2026-12-25（第一百四十九轮：补齐竞价的 AQS 历史验证接口）

### 已完成

- **Go 补齐 `GET /api/auction/validation?max_dates=`**（此前返回 404，Python 已有）：
  - `modules/auction/service.go` 把快照条目构建抽成 `assembleItems`，
    `buildSnapshot` 与历史验证共用同一口径（含 AQS v2、上一日环比、5 日均量、历史特征）；
  - 新增 `modules/auction/validation.go`：`Validation`、`LimitUpLocked`、`LimitDownLocked`、
    `mfeMaePct`、`spearmanIC`、`validationSummary`、`ValidationResult` 等类型；
  - `transport/http/handlers/auction` 新增 `Validation` 处理器与路由，
    使用 `cache.Key("api", "auction/validation", {"max_dates": ...})` 缓存 300 秒；
  - 默认 `max_dates=120`、夹取 1~240，空库返回 `small_sample=true` 的空汇总，
    JSON 字段与前端 `AuctionValidationResult` 类型一致；
  - `bootstrap` 注入缓存，路由检查加入架构测试。
- 测试：
  - `TestValidationHelpersMatchPython`（Spearman 0.9487、涨跌停封死判定、MFE/MAE）；
  - `TestValidationSummaryMatchesPython`（用 Python `validation_summary` 生成的逐值期望）；
  - `TestValidationEndToEnd`（SQLite 真实种子数据，验证计数、used_dates、样本与 IC）；
  - `TestValidationEmpty`（空库形态）；
  - `bootstrap` 端到端测试断言 `/api/auction/validation` 返回 200。

### 验证

```
gofmt -l .                    无输出
go vet ./...                 通过
go test ./...                54 个测试包全部通过
go test -race ./internal/modules/auction/ ./internal/transport/http/... ./internal/bootstrap/
                               全部通过
```

**Go / Python 同库对比**（同一份 `stock.db` 副本，`max_dates=120`）：

| 字段 | Go | Python |
|---|---|---|
| dates_n / used_dates_n | 7 / 6 | 7 / 6 |
| snapshots_total | 37055 | 37055 |
| not_rankable | 6091 | 6091 |
| not_tradable | 24462 | 24462 |
| missing_kline_t1 | 2 | 2 |
| limit_down_locked_t1 | 1 | 1 |
| used / samples | 6499 / 6499 | 6499 / 6499 |
| days / from ~ to | 6 / 20261126 ~ 20261203 | 6 / 20261126 ~ 20261203 |
| ic_mean / ic_positive_rate | -0.092 / 50 | -0.092 / 50.0 |
| all.avg_ret / median / win_rate / avg_mfe / avg_mae | 0.406 / -0.302 / 46.9 / 3.824 / -2.75 | 同 |
| candidates | n=6229, avg_ret=0.448, win_rate=47.1 | 同 |

真实 HTTP 验证：首次请求 `200`（8.5s，计算并写缓存），第二次 `200`（3ms，命中 Redis），
`max_dates=abc` 返回 `422 {"message":"max_dates: 必须是整数"}`。

## 2026-12-24（第一百四十八轮：技术债清理——任务排队状态与错误脱敏）

### 已完成

- **Task 对外状态新增 `queued`**：
  - 任务被接纳后进入 `queued`，Worker 开始执行时转为 `running`，
    终态仍为 `done` / `error`；任务 ID、`started/finished`、TTL 与 JSON 字段不变；
  - `SubmitOptions.Timeout` 现在真正生效（此前被忽略，统一用 Manager 默认超时）；
  - 前端 `web/src`（及 Python 前端同步）更新：`TaskStatus` / `PickTaskResult`
    类型加入 `queued`；`Picker.vue`、`DataManage.vue` 把 `queued` 视为进行中。
- **任务错误文本脱敏**：
  - `sanitizeErrorText` 掩码 `password/passwd/pwd/secret/token/api_key/access_token/
    refresh_token/cookie/credential/dsn` 键值（含 JSON 引号形式）、
    `Authorization: Bearer ...`、独立 `Bearer ...`、`scheme://user:pass@host`
    与 `scheme://user@host`，最后截断 500 字节；
  - 普通错误文本（如 `boom`）保持原样，兼容既有测试与前端展示。
- **修复测试竞态**：`handlers/backfill/handler_test.go` 的队列满用例现在等待首个任务进入
  `running` 再提交第二个，避免因 worker 启动时序导致的偶发 `task queue is full`。

### 验证

```
gofmt -l .                    无输出
go vet ./...                 通过
go test ./...
go test -race ./internal/platform/tasks/ ./internal/transport/http/handlers/backfill/
                               全部通过
cd web && npm run build     通过（vue-tsc + vite）
```

### 仍未处理（有意保留，见 technical-debt.md）

- 模块 Store 接口签名仍使用 `store.*` 数据契约类型；
- Review 池记录 / Backtest 交易与指标仍透传 `map[string]any`；
- 部分模块自带外部抓取器（由 bootstrap 注入）。

## 2026-12-24（第一百四十七轮：模块边界收口 + P-Q-012/Q-015 对应检查）

### 背景

用户询问技术债清单中两项「迁移期例外」能否消除，并提供了 Python 侧本地提交
`8e53c784`（Q-012 玄学整月涨停计数、Q-015 国家队历史成本字段标准化）要求核对 Go 版。

### 已完成

- **P-015 国家队股东字段标准化（Go 确实存在同类问题，已修复）**
  - 新增 `nationaltm/holders.go`：
    - `normalizeTraceHolders`：`HOLDER_NAME` 去空白、`END_DATE`（`YYYY-MM-DD 00:00:00`）→
      `end_date=YYYYMMDD`、`HOLD_NUM`（股）→ `hold_amount=万股`；空名称/非法日期丢弃；
    - `NormalizeShareholderRows`：同步写入 `nt_shareholders` 时同样标准化 `end_date`/`ann_date`、
      `hold_amount`/`chg_amount`（万股）、`hold_ratio`，并按
      `(ts_code, holder_name, end_date, report_type)` 去重；
  - `NewEastmoneyHolderFetcher` 按接口区分 `sty`：仅 `RPT_F10_EH_FREEHOLDERS` 请求
    `HOLD_RATIO,HOLD_NUM_CHANGE`（`RPT_F10_EH_HOLDERS` 不支持，会返回字段不存在）；
  - `RunHistoryTrace` 先标准化再匹配/计算；`syncShareholders` 使用标准化行；
  - 测试数据改为东财真实格式，新增 `TestNormalizeTraceHolders` 与同步落库字段断言。
- **P-012 玄学整月涨停计数（Go 原本正确）**
  - `xuanxue.Service.CalendarMonth` 用显式 `for` 累加 `ztDates[d]++`，
    且 `TestCalendarMonth` 已断言 2/1/0；无差异，无需修改（对应 K-022）。
- **模块内 Echo 适配全部迁出**
  - 24 个业务模块的 `handler.go` / `routes.go` 从 `internal/modules/<domain>/`
    移到 `internal/transport/http/handlers/<domain>/`，模块包不再导入 Echo；
  - `modules/auth` 的 HTTP 处理器与 `RequireUser` / `RequirePermission` /
    `PrincipalFrom` / `HasPermission` 一并移到 `transport/http/handlers/auth`；
  - `modules/backtest` 增加 `Service.SaveRun` / `Service.RecentRuns`，
    handler 不再访问未导出 `store` 字段；
  - `cbvolume` / `zengzt` 的 Handler 从合并文件中拆出到 handlers 包；
  - `modules/live` 新增领域类型 `THSAnomaly` / `THSHotStock`，Handler 不再依赖 `hithink`；
  - `diary` / `track` / `strategy` 定义 `Filter` / `PickPerfFilter` 类型别名，
    Handler 不再直接导入 `store`；
  - `game.ClampInt` 改为导出。
- **所有业务模块定义 Store 小接口**
  - 20 个模块新增 `ports.go`（`type Store interface { ... }`，只列本模块实际调用的方法），
    模块内所有 `*store.Store` 字段/参数改为本模块 `Store`；
    `*store.Store` 天然满足这些接口，运行时与构造方式不变；
  - `review` 保持独立 `Repository` + `storeadapter`；
  - `storeadapter.NewFromSource` 支持其它模块的 `Store` 接口构造 Review Service。
- **架构守卫加强**：`internal/archtest` 白名单清空（0 项），规则新增
  「modules 不得声明 `*store.Store`」，并禁止 modules 导入 Echo。

### 验证

```
gofmt -l .                    无输出
go vet ./...                 通过
go test ./...                54 个测试包全部通过
go test -v ./internal/archtest/
  已检查 238 个 Go 文件，架构依赖规则全部通过（白名单 0 项）
go test -race ./internal/platform/tasks/ ./internal/platform/cache/ ./internal/bootstrap/ ./internal/jobs/ ./internal/modules/nationaltm/ ./internal/modules/xuanxue/ ./internal/modules/review/... ./internal/transport/http/... ./internal/archtest/
  全部通过
真实进程（临时数据副本 + Redis）
  后台调度已启动 jobs:5；/api/health 200；/api/review/dates 未登录 401；/api/auth/me → guest
```

## 2026-12-24（第一百四十六轮：架构优化 Phase 0~7）

依据 `oneday-go架构优化/` 全部文档完成架构优化，未改变 HTTP 契约、数据库 schema、
策略算法、交易参数与前端页面。

### 已完成

- **Phase 0**：新增 `docs/architecture/refactor-baseline.md`（基线提交、测试结果、
  依赖地图、任务提交点、前端任务状态、Provider 实例化清单）。
- **Phase 1**：`bootstrap` 拆为 `app.go` / `wire_database.go` / `wire_infra.go` /
  `wire_modules.go` / `wire_http.go` / `wire_jobs.go`；`transport/http/router.go` 从
  687 行缩到约 100 行，`RouterDeps` 只保留 `Config`、`Log`、`DB`（健康检查）、`Auth`
  与 `Mounts []RouteMount`，不再创建任何行情源、Service、任务或 Cron。
- **Phase 2**：`platform/tasks` 改为固定 Worker + 有界队列：
  - `Config{Workers, QueueSize, TaskTimeout, ShutdownGracePeriod, ResultTTL, MaxRetainedTasks}`，
    配置项 `[tasks]` / `TASKS_*`；
  - `Submit(ctx, SubmitOptions{Kind, Timeout}, TaskFunc)` 返回 `(TaskID, error)`，
    `ErrQueueFull`（HTTP 429）、`ErrClosed`（HTTP 503）；
  - 任务 Context 由 Manager root 派生，独立超时，不继承 HTTP 请求取消；
  - panic recover、超时/取消失败终态、按 TTL 与最大条数清理最旧终态任务；
  - 对外 JSON 与状态（`running/done/error`）、ID 格式、2 小时 TTL 不变。
- **Phase 3**：
  - `CronScheduler` 接收应用 root Context，每个 Job 独立超时
    （`[scheduler] job_timeout_sec`，默认 3600），panic 保护，结构化日志；
  - `App.Shutdown(ctx)` 幂等、聚合错误；顺序为 HTTP → Cron → 取消 root →
    Task 池停止接纳/排空/取消 → Cache → Market → DB；`Close()` 为兼容包装；
  - `cmd/server/main.go` 用信号推导应用 root Context，并区分运行错误与关闭错误。
- **Phase 4**：`platform/cache` single-flight 回源 Context 由 Cache 生命周期派生并带
  `LoaderTimeout`（`cache.loader_timeout_sec`，默认 120s）；waiter 取消不影响共享回源；
  全部 waiter 取消后回源仍跑完并写入缓存；`Cache.Close()` 取消在途回源并让新调用返回
  `ErrClosed`；Redis 熔断降级契约不变。
- **Phase 5**：`modules/review/ports.go` 定义 `Repository`、`PoolKind`、`PoolStock`、
  `MarketAmount`；`modules/review/storeadapter` 实现适配器；`review.Service` 不再依赖
  `*store.Store`，单测可用 Fake Repository；`LadderLevel.Stocks` 类型化为 `LadderStock`。
- **Phase 6**：所有行情源在 `wire_infra.go` 创建；新增
  `marketdata.IntradayCoordinator`（分时组合器，带来源元数据与结构化日志），
  热榜分时改为 `tencent → eastmoney` 命名来源；新增
  `docs/architecture/marketdata-capabilities.md` 能力矩阵。
- **Phase 7**：新增 `internal/archtest/arch_test.go` 静态依赖守卫（7 条规则 + 2 项白名单）；
  新增 `docs/architecture/agent-architecture-rules.md` 并在 `AGENTS.md` 末尾引用。
- 文档同步：`docs/README.md`、`docs/architecture/backend.md`、`README.md` 配置表、
  `docs/migration/feature-matrix.md`。

### 新增测试

- `tasks`：并发上限、队列满、Shutdown 拒绝新提交并排空、Shutdown 超时取消并报告、
  任务超时、忽略错误但仍超时判失败、panic 后 Worker 继续、TTL、最大条数清理、
  Submit/Get/Shutdown 并发且已接纳任务全部执行（`-race`）、`Get` 返回独立快照。
- `cache`：leader 取消不影响共享回源、follower 取消、全部 waiter 取消仍写缓存、
  loader 超时（多 waiter 收到同一错误）、Close 取消在途回源并拒绝新调用。
- `marketdata`：组合器主源成功、主源错误/空结果降级、参数错误不降级、
  全部失败/空、超时、日志字段。
- `jobs`：Cron Job 注入 root Context、单 Job 超时、root 取消中断；
  backfill worker 取消（上一轮）。
- `bootstrap`：完整装配端到端（全局鉴权、复盘日期、日 K 补抓权限）、
  App.Shutdown 幂等与任务取消（被取消时数据库仍可用）、5 个 Cron 任务在启动前注册。
- `review`：Fake Repository 单测、HTTP 契约测试（路径/状态码/JSON 字段/池记录透传）、
  Store Adapter 集成测试。
- `docs/audit/technical-debt.md`：剩余技术债与原因记录。

### 验证

```
gofmt -l .                        无输出
go vet ./...                      通过
go test ./...                     50 个测试包全部通过
go test -race ./internal/platform/tasks/ ./internal/platform/cache/ ./internal/bootstrap/ ./internal/jobs/ ./internal/platform/marketdata/
                                    全部通过
go test -v ./internal/archtest/   已检查 215 个 Go 文件，规则全部通过（白名单 2 项）
```

真实进程冒烟（临时数据副本 + Redis）：`/api/health` 200、未登录 401、
`/api/auth/me` 返回 guest；`/api/auction/snapshot?date=20261203` 首次 1.19s、
二次 0.55s（命中 `auction:day:20261203` 缓存）。

## 2026-12-24（第一百四十八轮：依赖与工具链加固）

### 已完成

- **Go 工具链 1.27.1 → 1.27.5**（`go.mod`）：`govulncheck` 从 20 个标准库漏洞降到
  **No vulnerabilities found**。
- `go mod tidy`：清掉 libc 降级后残留的间接依赖。
- **前端依赖**（`npm audit fix`）：axios 1.20 → 1.23、follow-redirects 1.16.0 → 1.16.3、
  source-map-js 1.2.1 → 1.3.0，三个 high 级通告消除。
- **echarts XSS 通告评估（K-043）**：触发条件是 lines 系列 + 内置 tooltip +
  `series.data[i].name`；本前端未注册 lines 系列，不触发，故不做 6.x 破坏性升级。

### 验证

```
govulncheck ./...        No vulnerabilities found.
go vet ./...             ok
go test ./...            46 个测试包全部通过
go mod tidy -diff        无差异
交叉编译 linux/amd64、windows/amd64  ok
npm ci + npm run build   通过
npm audit --omit=dev     仅剩 echarts 1 个 moderate（已评估）
```

## 2026-12-24（第一百四十七轮：统一日K弹窗尺寸）

### 已完成

- 自绘日K（`KlineModal`）与东财 iframe（`EmChartModal`）尺寸统一，**以东财为准**：
  - 宽度 `min(1180px, 96vw)`，宽版 `min(1320px, 96vw)`（原自绘为 880px）；
  - 图区高度 560px（原为 `min(430px, 58vh)`），与东财 iframe 高度一致。
- `wide` 随切换状态传递：从宽版东财切到自绘（或反向）仍保持宽版，不来回变窄。
- Python 前端同步相同改动并构建通过。

### 验证

- 两个前端 `npm run build`（含 `vue-tsc`）均通过。
- 后端未改动。

## 2026-12-24（第一百四十六轮：日K弹窗自绘/东财互切）

### 已完成

- **全站日K弹窗互切**：自绘日K（`KlineModal`）与东财 iframe 日K（`EmChartModal`）
  头部各加一个切换按钮（「东财K」/「本地K」）。
  - 两个弹窗在 11 / 12 处页面使用，切换状态集中在 `klineSwitch.ts`，
    由 `App.vue` 内挂载一次的 `KlineSwitchHost` 渲染目标弹窗，页面无需逐个改造。
  - 切换顺序为「先 emit close，再 open」，无论当前弹窗由页面还是 Host 持有都不会闪断。
- **market 推断统一**：新增 `utils/emMarket.ts`，个股/转债/指数共用；
  指数未显式传 market 时按 399/980 为深市、其余沪市推断。
  `Review.vue` 的指数入口显式传 market 与 kind，避免 000001 上证指数被当成平安银行。
- Python 前端同步相同实现（`web/vite-app/src`），两边代码一致。

### 验证

- 两个前端 `npm run build`（含 `vue-tsc`）均通过。
- 切换逻辑用 esbuild 打包后在 Node 跑断言：market 推断 8 组
  （个股/转债/指数/显式覆盖）与 open/switch/close 状态机全部通过。
- 后端未改动。

> 只保留最近 15 轮；第 1~130 轮见 [archive/progress-rounds-1-130.md](archive/progress-rounds-1-130.md)。
> 当前状态摘要见 [status.md](status.md)。

## 2026-12-24（第一百四十五轮：竞价当日结果缓存 23h30m）

### 已完成

- Go 与 Python 同步：把某日**完整**竞价快照（含 AQS v2、价格特征与全部列表）
  在采集结束后构建一次，写入 Redis `auction:day:{date}`，TTL **23h30m**
  （次日开盘前过期）。
- 读接口只从当日缓存取数，再做排序/截断；缓存未命中时（历史日期或 Redis 重启）
  构建一次并回填，不再每 60 秒重复查库与计算。
- 采集成功（或部分成功）后先失效该日缓存再重建；`api:auction` 的原有失效保留。

### 验证

- Go：`TestSnapshotDayCache`（删掉明细后仍返回缓存列表、TTL 23h~23h30m）；
  `gofmt`、`go vet ./...`、`go test ./...` 46 个测试包全部通过。
- Python：`test_auction_day_cache.py`（TTL、命中不查库、未命中构建并写缓存）；
  `unittest discover` 45 个测试全部通过。

## 2026-12-24（第一百四十四轮：PostgreSQL / MySQL 集成测试实跑）

### 已完成

- 用本机 Docker 启动 PostgreSQL 17 与 MySQL 8，实际执行全部集成测试：
  `MYSQL_TEST_DSN=... PG_TEST_DSN=... go test -p 1 ./...` → **46 个测试包全部通过**。
- 修复 `platform/database/url.go` 的驱动注册 bug：PG 与 MySQL 共用同一个
  `sync.Once`，先打开任一方后另一方报 `unknown driver "pgx-rebind"`；
  改为每方言独立 `sync.Once`（生产单方言不会触发，测试/多目标会）。
- `TestMySQLBackupIntegration` 改为自备中文/反斜杠/引号数据并清理，
  不再依赖库中残留行；集成测试需 `-p 1` 串行跑，避免多个包共用同一测试库互相删表。

### 验证

- `TestMySQLIntegration`、`TestPostgresIntegration`、`TestMySQLBackupIntegration` 全部 PASS。
- 默认（无 DSN）`go test ./...` 仍为 46 个测试包通过。

## 2026-12-24（第一百四十三轮：回测补 K 覆盖判定对齐）

### 已完成

复刻 Python `_covers` 的三条判定，并在发现覆盖不足时强制重拉：

1. 末尾覆盖到 `need_cover`（最晚信号日 + `hold_days + 2`）；
2. 信号日当天都有日线；
3. 行数不低于交易日历期望的 80%（日历缺失时与原实现一样退化为不检查）。

`klinefill` 新增 `Refetch`：最新日期已覆盖但存在中间空洞时仍重新拉取并幂等写入。

### 有意修正（相对 Python）

- 信号日按**个股自身**分组；Python 使用全市场信号日集合，导致每只票都被要求拥有其它票信号日的 K 线，产生大量多余补拉。
- 拉取窗口 `end = max(最晚信号日 + 20, need_cover)`；Python 在 `hold_days > 18` 时 `need_cover` 永远超出窗口，导致每次重拉。

### 验证

- 新增 `TestCoversKlines`（空/末尾不足/缺信号日/行数不足/达标/无日历期望）。
- 新增 `TestEnsureKlines`：空洞票强制重拉、无数据票普通补拉、已覆盖票跳过。
- `gofmt`、`go vet ./...`、`go test ./...` 全部通过（46 个测试包）。

## 2026-12-24（第一百四十二轮：四处缺 K 自动补抓）

### 已完成

按原 Python 的 `ensure_kline` 调用点补齐 Go 侧缺失的自动补抓：

- **自选观察**：区间涨幅 5/10/30/60 日全空时补 180 天，再算一次；
  结果仍缓存 1 小时（`watchlist.WithKlineEnsurer`）。
- **组合模拟**：最新收盘缺失时补 400 天；指定日收盘缺失时只补该日
  （失败按无数据处理，与原实现的 `try/except` 一致）。
- **选股回测**：信号窗口 `[最早信号-45天, 最晚信号+20天]` 内为涉及个股补拉日线，
  单票失败不阻断整体回测（`backtest.WithKlineEnsurer`）。
- **选股历史**：收益计算前对已结算代码补拉 `[买入日-10, 卖出日+10]`。

### 已知差异

- K-041：回测补 K 的覆盖判定使用 `klinefill`（只看最新日期），
  未复刻 Python 的中间空洞/信号日/80% 行数判定。

### 验证

- 新增测试：自选补抓后重算、组合最新与指定日补抓、回测批量补拉、选股历史补拉。
- `gofmt`、`go vet ./...`、`go test ./...` 全部通过（46 个测试包）。

## 2026-12-24（第一百四十一轮：回补停止粒度对齐 K-040）

### 已完成

- 回补 worker 在运行年份期间每秒检查 `history_backfill` 开关；
  关闭时取消该年份的上下文，`runYear` 在每只标的处检查 `ctx.Err()`，
  因此最多再拉完当前标的即退出（与原实现的 `kill()` 语义一致）。
- 被取消的年份不写完成标记，`history_backfill_current` 被清理，
  开关保持关闭。
- 停止提示恢复为原文案：「已停止回补（当前标的最多再拉完本品即退出）」。

### 验证

- 新增 `TestBackfillWorkerCancel`：运行中关闭开关，worker 在 1 秒轮询内退出、
  返回 nil、不写完成标记、清理当前年份。
- `gofmt`、`go vet ./...`、`go test ./...` 全部通过（46 个测试包）。

## 2026-12-24（第一百四十轮：提交 hithink + backfill/cb_volume 收尾）

### 已完成

- **提交同花顺接入**（`3180b9a`）：hithink 客户端（官方文档 129 个路径）、
  `/api/live/ths/*` 接入、`[hithink]` 配置。工作区已无 hithink/live 未提交改动。
- **backfill_admin 补齐到 7/7 端点**：
  - `POST /api/admin/backfill`：start/stop、`auto` 只补未完成年份、`force`；
    已运行时拒绝调整范围；全部完成时不开开关（与原实现的消息和分支一致）。
  - `POST /api/admin/backfill/daily-run?light_only=`：异步提交日更补跑；
    `light_only=true` 只跑秒级组并返回失败步骤名，`false` 返回 `done`/`retry`。
  - `GET /api/admin/backfill/daily-task/{tid}`：任务结果轮询（任务池）。
- **按年回补 worker**：年份之间响应停止开关，写入/清理
  `history_backfill_current`；状态接口据此返回 `running.year/done/total`
  （原实现为内存态）。
- **可转债观察补齐到 2/2 端点**：
  - `GET /api/cb-volume/pool` 空库懒补一次，使用独立 `cb_volume_init` 标记，
    不占用正式日更标记；失败仍返回空池。
  - `POST /api/cb-volume/backfill?days=&force=`：天数夹取 10~90；非 force 同日幂等；
    上游抓取失败 502，空结果返回 `empty` 且不写正式标记；成功后失效 `api:cb_volume`。

### 说明 / 假设

- 回补停止只能在年份之间生效（K-040）；原实现可在当前标的粒度中断。
- `daily-run` 的「秒级组」在 Go 侧映射为：池、成交额、快照、板块资金、跟踪刷新；
  全流程另加选股统计与按年汇总。失败步骤名为英文标识（`pool`、`snapshot` 等）。

### 验证

```
gofmt -l .            # 无输出
go vet ./...          # 通过
go test ./...        # 46 个测试包全部通过
```

- 新增测试：回补开关四种分支、日更异步任务与轮询/404/未配置 503、
  可转债 backfill 幂等/force/夹取/上游全空。

## 2026-12-21（第一百三十九轮：hithink 真实联调 + 问财结论）

### 真实 API 联调（HITHINK_API_KEY）

```
search: 600519.SH 贵州茅台
hot[0]: 000158 常山北明 rank=1
600519 last=1535.84 turnover=4667534800
trading days: 243 (last 20261223)
--- PASS: TestLiveIntegration (0.24s)
```

- 新增 `live_integration_test.go`（默认跳过，需 `HITHINK_API_KEY`）。

### 问财

- 官方仓库文档中**没有**问财 / wencai 的 REST 接口，无法通过该 API 迁移；
  保持未实现并记录（若需要，只能走其它数据源）。

### 验证

- `go test ./...`：46 个测试包全部通过。


> 注：第 135~138 轮在记录中缺失（未找到对应条目），此前后的工作见第 134 与 139 轮。

## 2026-12-21（第一百三十四轮：tdx v2 升级的遗留风险核对）

用临时探针**同时**导入 tdx v1 与 v2，对同一服务器逐字段比较：

### 1. 非股票成交量单位

| 品种 | v1 | v2 | 比值 |
|---|---|---|---|
| 股票 600000 | 738854 | 73885400 | 100 |
| ETF 510300 | 14516113 | 1451611300 | 100 |
| LOF 161725 | 412262 | 41226200 | 100 |
| 可转债 110059 | 无数据 | 无数据 | 未证实 |

结论：统一 `/100` 对股票、ETF、LOF 正确；可转债仍无样本（代码可能需其它市场前缀）。

### 2. 交易所代码表

| 市场 | v1 | v2 |
|---|---:|---:|
| SH | 28126 | 28126 |
| SZ | 25001 | 25001 |
| BJ | 361 | 363 |

沪深完全一致；北交所多 2 只（本项目不支持北交所，不影响）。

### 3. 指数日线

- v1 最新一根出现整数溢出（`vol=-2335243950140424192`、`amt=-9223372036854776`）；
- v2 返回正常值（`vol=39553560000`、`amt=591529836544`）。
- 说明 v2 修复了 v1 的溢出问题；指数成交量单位仍按 `/100` 处理（v1 已溢出，无法对照）。

### 4. 端到端

- 真实调用已在黄金样本中覆盖：三市场代码表、盘口、日 K、区间、指数成交额。
- 服务层「随机选股」已重跑（Go 服务 + 生产库副本）：
  `POST /api/game/new` → 任务 `done`，`bar_count=10`（预热可见根数）。
  该路径会走 tdx 补日线并落库，证明 v2 适配器在业务链路中可用。

### 补充结论

- 可转债命中样本（123157/127045）显示 v1/v2 比值约 **1000**（且带取整），
  与股票/基金不同；但股票池不含可转债、转债 K 线由腾讯源获取，
  因此该差异不影响现有业务，仅记录。
- ETF/LOF 与股票一致（100），服务层路径已验证。


## 2026-12-21（第一百三十三轮：通达信 v1 → v2）

### 已完成

- 按四步计划迁移 `injoyai/tdx` v1.0.0 → **v2.3.0**（新模块路径 `/v2`）。
- **第一步 黄金样本**（v1，真实行情服务器）：交易所代码数/前 10、三只票盘口、
  最近 5 根日 K、14 日区间 K 线、上证指数某日成交额。
- **第二步 重写适配器**：
  - `Dial` → `*StConn`（`WithRedial` 保留）；`CloseAll` → `Close`；
  - 统一查询 `GetKlineDay` / `GetKlineDayUntil`（指数与个股同一入口）；
  - 代码/盘口/日 K 改用 v2 的类型；
  - **单位换算**：v2 价格已是元（不再 /1000），成交量是「股」→ /100 还原为「手」，
    成交额元；时间从 `YYYY-MM-DD` 解析为 `time.Time`。
- **第三步 比对**：与 v1 黄金样本**逐值一致**（`黄金样本一致`）。
- **第四步**：`go mod` 移除 v1，仅保留 v2；`go test ./...` 45 个测试包全部通过。

### 说明

- 黄金样本测试保留为集成测试（`TDX_INTEGRATION=1` 才运行）：
  记录用 `TDX_GOLDEN_OUT`，比对用 `TDX_GOLDEN_IN`。
- 单元测试已更新为 v2 的 Fake client，覆盖代码映射、盘口单位、日 K、区间、指数成交额、
  拨号复用与关闭。


## 2026-12-21（第一百三十二轮：MySQL 备份实证）

- 用真实 MySQL 8 容器 + 3 行小数据（中文、反斜杠、单引号）验证：
  - `cmd/migrate-db` 迁入：49 表、3 行、行数校验通过，hex 与源库完全一致；
  - 应用内备份任务：`data.sql` 含 `浦发银行`、`中文\\反斜杠''引号`、反引号标识符 `` `watchlist` ``。
- 新增默认可跳过的集成测试 `TestMySQLBackupIntegration`（`MYSQL_TEST_DSN` 开启）。
- `go test ./...`：45 个测试包全部通过。


## 2026-12-21（第一百三十一轮：三方言应用内备份）

### 已完成

- `BackupManager` 支持方言：
  - SQLite：保持原物理快照（`VACUUM INTO`）+ zip；
  - PostgreSQL / MySQL：进程内**逻辑导出**到 `data.sql`（逐表 INSERT、方言标识符引用、
    字符串转义，MySQL 额外转义反斜杠），并附 `schema_*.sql`（该方言迁移脚本）与
    `manifest.json`（方言/表数/行数/时间）。
- `Dialect.ListTablesQuery()`：三种方言的业务表清单。
- 恢复流程：建空库 → 执行 schema → 执行 data.sql。
- 备份下载、取消、过期清理等原有行为不变。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（45 个测试包）。
- 测试覆盖：SQL 字面量转义（引号/反斜杠/NaN/NULL）、逻辑导出产物
  （data.sql、manifest、schema 文件）与内容断言。

### 备注

- 逻辑导出为单线程逐表读取；大数据量下比 SQLite 文件快照慢，但无需外部工具。
- 生产库整库的逻辑导出时间尚未压测。


## 2026-12-27（第一百三十二轮：后端性能与生命周期优化 1~11 条）

### 已完成

- 按后端审查清单落地第 1~11 条（详见 `docs/audit/technical-debt.md` 第 4 节）：
  - 日线批量查询 `store/klinebatch.go`（`KlineCloseAndNext` / `KlineMaxDate` / `KlineRecent` /
    `LatestKlineMany`），选股/策略/小游戏/回测/跟踪不再逐只拉全量历史；
  - 国家队 VWAP 记忆化、批量成本更新、批量基础信息 upsert；
  - `SaveDailyKline` 走统一 `upsertGrouped`，批量写 SQL 列集合稳定；
  - 组合刷新批量取价 + 事务回写；涨停跟踪入池三查询合为批量；
  - 竞价验证批量取数 + `NextOpenDaysMap` 一次推导；`report` 缺报计算透传请求 ctx；
  - `KlineJobManager` / `BackupManager` / `NTJobManager` 接入 `SetRootContext` + `Shutdown`，
    bootstrap 停机统一等待；`NTJobManager` 任务表仅留最近 50 条已结束任务；
  - auth `ResolveToken` 主体短缓存（30s）及登出/改密/改用户即失效；
  - `cache.GetOrSetJSON` 原始字节缓存，10 个 handler 接入；备份回退路径改流式复制。
- 新增单测：`store/klinebatch_test.go`、`cache_test.go`（`GetOrSetJSON`）、
  `auth/cache_test.go`（查询次数与失效）、`nationaltm/ntjob_test.go`（Shutdown 与有界）。

### 验证

- `gofmt -l internal` 无输出；`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。

### 备注

- 第 12~15 条（巨型文件/map 泛滥、抓取重试重复、错误吞掉、日更串行）只记录不处理。
- 本轮改动未提交，等待确认后提交；`klinejob` 串行抓取并发化未做（依赖上游限流评估）。


## 2026-12-27（第一百三十三轮：技术债第 14 条，收敛错误吞掉）

### 已完成

- 按 `docs/audit/technical-debt.md` 4.3 节，收敛写库、外部请求、文件操作相关的错误忽略点，
  非测试代码 `_ =` / `, _ :=` 从 186 处降到 61 处（剩余为类型断言、展示字段解析兜底、资源 Close、
  已注释的 `sql.ErrTxDone` 等可接受类别）：
  - 调度元数据/抓取标记：`jobs/market.go`、`auction/capture.go`、`cbvolume/detect.go`、`dataadmin/service.go`
    等改为带日志助手，失败记录 Warn；
  - 数据库写入：池写入、榜单落库、涨停原因、日历写入等失败返回错误或记录 Warn；
  - 外部数据源：降级链失败记录原因；小游戏/回测/复盘/策略的懒补日线失败记录 Warn 后继续；
  - 文件操作：备份打包读写/Close/schema 导出/manifest 序列化失败改为任务失败，清理失败记录日志；
  - 新增 `store.rollbackTx` 统一事务回滚，`sql.ErrTxDone` 外的失败记录 Warn；
  - `httpx` 错误响应写出失败、缓存失效失败、JSON 元数据解析失败、读库降级均留痕。
- 文档：`docs/audit/technical-debt.md` 新增 4.3 节并更新 4.2 第 14 条状态。

### 验证

- `gofmt -l internal` 无输出；`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。

### 备注

- 本轮仅处理第 14 条，第 12、13、15 条不动；改动未提交。


## 2026-12-27（第一百三十四轮：新增「问财选股」页签）

### 已完成

- 后端新增 `internal/modules/wencai` + `internal/transport/http/handlers/wencai`：
  - 引入 `github.com/fireinrain/wencai-go v0.0.0-20261224173233-758ac1a7e7ab`（网页端问财查询客户端）；
  - `POST /api/wencai/query`（`pick:run` 权限）：入参 `{question, query_type?, page?, per_page?, sort_key?, sort_order?, refresh?}`；
    返回 `{question, query_type, columns[], rows[], row_count, page, per_page, page_count, pages_fetched, cached, fetched_at}`；
  - 问句归一化与校验（≤200 字、类型仅 stock/zhishu/fund、per_page≤100、sort 方向校验）；
  - 30s Redis 短缓存（按问句/类型/页/排序生成 key，`refresh=true` 跳过读取并回写）；上游 `ErrNoRows` 视为空结果；
  - 错误映射：ErrAntiBot/HTTP 401/403/429 → 429 友好提示（提示配置 `WENCAI_COOKIE`），5xx/未知 → 502，BusinessError → 422，ResponseError → 502；原始错误只进日志；
  - 从 `Result.Components[].data.columns` 还原列顺序/标题/单位/类型，缺失键排序补齐；
  - 配置：`WencaiConfig`（cookie/proxy_url/timeout_sec/min_interval_ms/max_retries）+ 环境变量 `WENCAI_COOKIE`、`WENCAI_PROXY_URL`、`WENCAI_TIMEOUT_SEC`、`WENCAI_MIN_INTERVAL_MS`、`WENCAI_MAX_RETRIES`，`configs/config.toml` 增加 `[wencai]` 示例；bootstrap 装配客户端（初始化失败仅告警，接口返回 503）。
- 前端：
  - `web/src/api/index.ts` 新增 `WencaiColumn`/`WencaiQueryRequest`/`WencaiQueryResult` 与 `api.wencaiQuery(body, signal)`；
  - 新增 `web/src/views/WencaiPick.vue`：自然语言输入框（字数计数/Enter 提交/清空）、A股/指数/基金分段选择、示例问题、最近查询（localStorage 最多 8 条）、首次引导、骨架加载、错误提示（含 Cookie 配置指引）、结果摘要（总数/类型/缓存命中/数据时间/强制刷新）、动态列（日期列拆分显示、单位标注、金额自动亿/万、百分比涨跌色、长文本截断+悬停）、点击列头本页排序、分页（首页/上一页/下一页/末页、每页 20/50/100）、`+自选/已自选`、点击股票名打开日 K 弹窗、空结果状态、请求取消（切查询/卸载时 abort）；
  - `Picker.vue` 在「选股回测」之后新增「问财选股」页签（第 4 个），支持 `?tab=wencai` 直达。
- 单测：`modules/wencai/service_test.go`（校验、归一化、列顺序、排序/分页参数、Redis 缓存与 Refresh、ErrNoRows、nil 客户端、错误映射、非表格列兜底）、`handlers/wencai/handler_test.go`（成功信封与校验错误）。
- 文档：`docs/architecture/backend.md` 环境变量说明、`docs/migration/feature-matrix.md` 新增两行。

### 验证

- 后端：`gofmt -l internal` 无输出；`go vet ./...`、`go build ./...`、`go test ./...` 通过（含 `archtest`）。
- 前端：`npm run build`（`vue-tsc -b && vite build`）通过。
- 真实接口联调（临时 SQLite + 禁用调度/缓存，`127.0.0.1:18080`）：
  - 未登录 → 401；空问句 → 422 + 校验提示；
  - 「今日涨停，非ST，封单额大于1亿」per_page=5 → 6 条/2 页，第 2 页 1 条，列含单位与日期后缀，数值格式正常；
  - 「主力资金净流入前20名，非ST」→ 20 条；「今日上涨的指数」query_type=zhishu → 60 条，列顺序为指数代码/简称等。
- 联调后已停止临时服务并删除临时目录；未在浏览器中人工点击验收。

### 备注

- 匿名访问问财当日可用；若后续被要求登录或限流，按错误提示配置 `WENCAI_COOKIE` / `WENCAI_PROXY_URL` 即可。
- 本轮改动未提交。

## 2026-12-27（第一百三十五轮：问财「我的收藏 / 策略订阅 / 回测」）

### 已完成

- 后端：
  - 迁移 `0003_wencai_subscriptions.sql` 新增 4 表（收藏、订阅、订阅运行、入选股票），同步生成 postgres/mysql 方言迁移；
  - `internal/store/wencai.go`：4 表扫描/查询/upsert/事务保存 run+picks/级联删除/`LatestOpenDayOnOrBefore` 等；
  - `modules/wencai`：收藏 CRUD（幂等、上限 200、用户隔离）；策略订阅 CRUD（仅 A 股、上限 50、同名冲突、名称默认取问句前 22 字）；创建/修改试查，`RowCount>100` 返回 422「结果集过大，不适合作为策略订阅」且不落库；`RunSubscriptionNow` 手动强制运行；`RunDueSubscriptions` 每日自动运行（同日幂等、失败最多 3 次/间隔 15 分钟、休息日跳过）；`performance.go` 计算入选股至今涨跌幅与每次运行/整体汇总；`tradingDayStatus` 兼容交易日历只落库开市日（周末无行）并修复了周末手动运行未归属最近交易日的问题；
  - `handlers/wencai/collections.go` + `routes.go`：收藏 3 个、订阅 7 个接口（`pick:run` 权限、按当前用户隔离）；
  - `jobs/wencai.go`：`WencaiSubscriptionJob`（每 5 分钟，周一至周五 15:40–23:55 执行），bootstrap 任务数 7→8；
  - 单测：`collections_test.go` 覆盖收藏、订阅创建校验/过大拒绝/暂态策略、手动运行落库与回测、周末归属、too_large/failed 记录、盘后幂等重试、picks 解析去重。
- 前端：
  - `web/src/api/index.ts` 新增收藏/订阅/运行/回测类型与 10 个 API 方法；
  - `web/src/components/WencaiFavorites.vue`（收藏列表：点击/按钮重跑、设为订阅、取消收藏、刷新/重试/空态）；
  - `web/src/components/WencaiSubscriptions.vue`（新建订阅与结果过大提示、启停/改名/删除/立即运行/去查询、汇总统计卡、运行记录表、入选明细与自选/K 线、focus 定位）；
  - `web/src/views/WencaiPick.vue`：问财子导航（问财选股/我的收藏/策略订阅 + 计数）、收藏问句与设为策略订阅快捷按钮、结果过大错误提示、子组件事件联动。

### 验证

- 后端：`gofmt -l internal`、`go vet ./...` 无输出；`go test ./...` 58 个包全部通过（含 archtest、bootstrap 任务数 8）。
- 前端：`npx vue-tsc -b`、`npm run build` 通过。
- 真实接口联调（本地 127.0.0.1:8080，SQLite）：
  - 收藏新增/重复幂等/删除通过；
  - 创建「沪深A股」订阅返回 422「命中 5225 只股票，结果集过大，不适合作为策略订阅」；
  - 创建「今日涨停，非ST，封单额大于1亿」订阅并立即运行成功，落库 6 只，trade_date 归属 20261225，入选价与最新收盘价对齐、至今涨跌幅 0%；
  - 订阅详情统计与删除级联清理通过；联调产生的数据已删除。
- 本地后端已重编译重启（8 个调度任务，端口 8080），前端 Vite（5173）热更新可用。

### 备注

- 本轮改动尚未提交；未在浏览器内人工验收。


## 2026-12-27（第一百三十六轮：问财区间问句格式改由前端提示）

### 问题与原因

- 用户问句 `股价大于60天均线|均线60天向上|股价不大于30|市值大于100亿小于300|最近30天涨幅小于10%|非亏损|前50个` 在官网可查到，但接口返回空数据。
- 逐项拆解上游返回：`市值大于100亿小于300` 这一段缺第二个单位「亿」，问财上游解析器将其判为无法解析的条件，wencai-go 最终抛出 `no rows`，服务按空结果返回。
- 补全为 `市值大于100亿小于300亿` 后，同一问句上游可正常返回（10 条、74 列）。

### 修复内容（最终方案：仅前端提示）

- 已撤回后端 `modules/wencai/service.go` 的区间单位归一化及 `service_test.go` 对应测试，后端查询保持原问句，不再静默改写。
- 新增 `web/src/utils/wencaiQuestion.ts`：识别区间比较第二个数值缺少单位的写法（如 `市值大于100亿小于300`、`换手率大于3%小于10`、`市值在100亿到300之间`），返回原文/建议写法/缺失单位，并提供一键补全函数；已带单位或首段无单位的问句保持不变。
- `web/src/views/WencaiPick.vue`：输入问句时在搜索框下方直接展示格式提示与「按建议修正」按钮；存在格式问题时阻止查询、收藏、设为策略订阅，并聚焦输入框。
- `web/src/components/WencaiFavorites.vue` / `WencaiSubscriptions.vue`：收藏设为订阅、订阅新建同样在提交前做格式校验并提示。

### 验证

- 前端：`npx vue-tsc -b`、`npm run build` 通过；问句检测工具覆盖缺单位/已带单位/无单位/到至区间等用例全部通过。
- 后端：恢复后 `gofmt` 无改动，`go test ./...` 58 个包全部通过；已重新编译并重启本地后端（通过 `STOCK_DATABASE_URL` 指向旧项目数据库）。
- 原问句不再由后端自动补单位；用户在页面点击查询前会看到「区间『大于100亿小于300』中的第二个数值缺少单位『亿』，建议改为『大于100亿小于300亿』」，可点「按建议修正」后再查询。


## 2026-12-28（第一百三十七轮：全系统硬性排除北交所/北证/新三板）

### 背景

用户提出硬性规定：整个系统不要处理任何涉及北交所股票的数据，也不要处理北交所/北证/新三板内容，优先处理。

### 实现摘要

- 新增 `backend/internal/shared/stockcode`（统一代码/市场/文本识别与 SQL 谓词）及 `backend/internal/store/stock_scope.go`（Store 读写过滤助手），覆盖全部 Store 查询/计数/汇总与写入。
- 数据源层过滤：东财涨停/炸板/跌停池、自由流通股本、资金流排行，腾讯行情/分时/日 K，同花顺热股/异动，通达信代码表/行情/日 K/指数成交额/复权事件（bj 交易所不再支持），thsweb 可转债正股，klinefill 补线拒绝北交所。
- 业务层过滤/拒绝：策略入口与各策略出口、问财问句与结果、收藏/订阅/盘后执行/至今表现、组合交易/搜索/行情/公司行动、自选、模拟游戏、跟踪池、国家队同步与历史回溯/分析、集合竞价采集与快照/验证、回测、指数白名单、玄学、资金流、全网热榜/异动/电报、曾涨停、可转债观察。
- 问财前端校验：`stockScope.ts` 与 `wencaiQuestion.ts` 增加北交所文本识别，`WencaiPick` / `WencaiFavorites` / `WencaiSubscriptions` 提交前直接提示；`Game` / `Watchlist` / `Portfolio` 代码输入同步拦截；A 股类型提示改为“沪深上市公司（不含北交所/北证/新三板）”。
- 原第三方全网热度列表 iframe 及同源代理停用：`HotRank.vue` 移除入口与 iframe，`heatlist_proxy.go` 返回 410（新增/更新单测验证不再请求上游）。
- 文档：新增 `docs/architecture/beijing-exchange-exclusion.md`，并更新 `architecture/overview.md`、`migration/data-lineage.md`、`migration/decisions.md`（D-036）、`migration/known-issues.md`（K-053）、`migration/feature-matrix.md`。

### 验证

- 后端：`go build ./...`、`go vet ./...`、`gofmt` 检查无输出；`go test ./...` 全部通过（含新增 `stockcode` 单测、停用代理测试、指数白名单测试、数据源/热榜/竞价/国家队等更新后的既有测试）。
- 前端：`npm run build`（`vue-tsc -b && vite build`）通过。
- 未做：生产历史库北交所数据物理清理（需用户批准），浏览器人工逐页验收。

### 备注

- 当前工作区原有复权/组合/国家队等未提交改动与本轮改动均未提交、未推送、未发布；未执行 `git reset/checkout/clean` 或覆盖用户改动。


## 2026-12-28（第一百三十八轮：数据管理新增“清理北交所”线上物理清理入口）

### 背景

用户要求在「数据管理 → 本地状态」的“数据备份”按钮右侧新增“清理北交所”按钮，将北交所/北证/新三板数据的物理移除逻辑放到该入口，便于线上直接执行清理。

### 实现摘要

- Store：新增 `PurgeBeijingData(ctx)`（`backend/internal/store/purge_bse.go`）与单测；动态读取三方言 schema，单事务按子表优先清理游戏/跟踪/自选/问财子表后删主表，再按代码列与文本列通用清理；板块表与可转债观察表按领涨股/正股清理；跳过用户私有内容与账本汇总表；提交后重算 `kline_year_stat`/`kline_year_code_cnt`、竞价日统计（分组写回，兼容 MySQL）与 `pick_perf_snapshot` 计数。
- dataadmin：Store 接口新增 `PurgeBeijingData`；Service 新增 `PurgeBeijing` 并在成功后失效 `api:` 缓存；HTTP 新增 `POST /api/data/purge-beijing`（`adminMW` 超级管理员，与备份一致）。
- 前端：`DataManage.vue` 在“本地状态”面板“数据备份”右侧新增“清理北交所”按钮（仅超级管理员显示），点击二次确认并提示先备份；新增 `api.purgeBeijing()` 与结果类型；成功后展示清理条数、涉及表分布并刷新本地状态；清理期间禁用备份/清理按钮。
- 文档：更新 `architecture/beijing-exchange-exclusion.md`、`migration/decisions.md`（D-036 补充）、`migration/known-issues.md`（K-053）、`migration/feature-matrix.md`。

### 验证

- `go test ./internal/store -run TestPurgeBeijingData -v` 通过；`go test ./internal/modules/dataadmin ./internal/store` 通过；`go build ./...` 通过。
- `web` 下 `npm run build`（`vue-tsc -b && vite build`）通过。
- 未做：未在真实生产库执行物理清理（需操作者线上点击确认并先备份）；未在浏览器人工验收按钮。


## 2026-12-28（第一百三十九轮：补齐自选观察与复盘日记路由权限校验）

### 背景

全局审查报告 P0-2 指出：自选观察（`/api/watchlist/*`）与复盘日记（`/api/diary/*`）只经过全站登录校验，未校验 `watchlist:write` / `diary:write`，只读账号绕过前端后可直接读写甚至清空数据。

### 修复

- `handlers/watchlist/routes.go`、`handlers/diary/routes.go`：`Register` 增加可变参数 `mw ...echo.MiddlewareFunc`，在 `/watchlist`、`/diary` 分组上统一挂载（整组含 GET 均受保护），避免单个路由遗忘。
- `bootstrap/wire_modules.go`：为日记路由注入 `RequirePermission(in.auth, auth.PermDiary)`；把 `watchlistMW`（`RequirePermission(in.auth, auth.PermWatchlist)`）提前到自选路由装配前并传入自选路由组，继续复用给 `zengzt/pool`。
- `bootstrap/app_test.go`：`TestWiringEndToEnd` 扩展现有端到端装配测试，覆盖自选 13 个、日记 10 个端点：未登录 401、viewer 403、admin 与 super_admin 不被权限拦截；并验证具备权限时自选列表/日记情绪接口返回 200。
- 文档：更新 `architecture/backend.md`、`migration/feature-matrix.md`、`migration/known-issues.md`（K-054）。

### 验证

- `go test ./internal/bootstrap -run TestWiringEndToEnd -v` 通过。
- `gofmt -l internal cmd migrations` 无输出；`go vet ./...` 通过；`go test ./...` 全部通过。


## 2026-12-28（第一百四十轮：修复 P0-1 第三方代理/iframe/登录令牌存储）

### 背景

全局审查 P0-1：全网热度列表经本站同源代理加载第三方 JS、iframe 未设 sandbox、登录令牌存 localStorage。热度列表 iframe 与代理在上一阶段已停用，本轮补齐剩余的 Cookie 会话、CSRF 防护、匿名白名单清理与 iframe sandbox。

### 实现

- **认证迁移为 HttpOnly Cookie**：登录 Handler 将 token 写入 `ffs_session` Cookie（`HttpOnly`、`SameSite=Lax`、`Path=/`、7 天；TLS/`X-Forwarded-Proto: https` 或 `[auth].cookie_secure`/`AUTH_COOKIE_SECURE` 时 `Secure`），响应 DTO `token` 改为 `omitempty` 且 HTTP 清空；`TokenFromRequest` 优先 Bearer、否则 Cookie；Me/Logout/RequireUser/RequirePermission 全部接入；登出清除 Cookie 并吊销会话。
- **CSRF 与 CORS**：新增 `auth.CSRFGuard` 全局中间件，Cookie 写请求必须同源 Origin/Referer 或显式 CORS 白名单；显式 Bearer 与安全方法放行。CORS 显式配置时开启 `AllowCredentials`（Echo 拒绝 `*` 与凭证混用）。
- **热度代理**：保留 410 墓碑响应但移出匿名白名单，并移除 `wzslinker.top` HTTP 客户端装配。
- **前端**：`api` 停止读取 localStorage token，启用 `withCredentials`；`auth.ts` 启动清理旧 token/身份缓存，仅通过 `/api/auth/me` 以 Cookie 校验身份；路由守卫首次导航必校验；登出立即清 UI 并请求后端清 Cookie。
- **iframe**：`EmChartModal`（东方财富）与 `Cloud`（大盘云图）第三方 iframe 增加 `sandbox="allow-scripts allow-same-origin"`。
- **文档/配置**：`api.md`、`architecture/backend.md`、`architecture/beijing-exchange-exclusion.md`、`known-issues.md`（K-055）、`configs/config.toml`。

### 验证

- `go test ./internal/transport/http/handlers/auth ./internal/transport/http ./internal/bootstrap` 通过（新增 Cookie 属性/HTTPS Secure/登出清 Cookie、CSRF 9 个用例、23 个业务端点权限测试）。
- `gofmt -l internal cmd migrations` 无输出；`go vet ./...` 通过；`go test ./...` 全部通过；`web` 下 `npm run build` 通过。


## 2026-12-28（第一百四十一轮：默认管理员密码启动告警）

### 背景

全局审查 P0-4：默认管理员密码 `admin123` 可直接用于新部署，启动时无告警。用户明确要求只在启动时如果仍是默认账号密码则打印告警日志提示修改，不做拒绝启动。

### 实现

- `modules/auth/service.go`：新增 `DefaultAdminPasswordInUse(ctx)`，扫描启用中的 `super_admin`，对实际密码哈希校验 `DefaultAdminPassword`（避免管理员已改密但配置仍为默认值时误报）。
- `bootstrap/app.go`：`authSvc.Init` 后调用 `warnDefaultAdminPassword`，命中时输出 `WARN`「检测到超级管理员仍在使用默认密码，请立即修改默认管理员账号密码」；检测失败仅记录告警日志，不阻断启动；不输出密码明文。
- 测试：`TestDefaultAdminPasswordInUse`（默认初始化命中、改密后不再命中、强密码初始化不命中）、`TestWarnDefaultAdminPassword`（日志出现且不含默认密码明文、改密后不再告警）。
- 文档：`architecture/backend.md`、`migration/known-issues.md`（K-056）。

### 验证

- `go test ./internal/modules/auth ./internal/bootstrap -run 'TestDefaultAdminPasswordInUse|TestWarnDefaultAdminPassword' -v` 通过。
- `gofmt -l internal cmd migrations` 无输出；`go vet ./...` 通过；`go test ./...` 全部通过。


## 2026-12-28（第一百四十二轮：修复 P1-1 前端 401 全局处理与请求超时）

### 背景

全局审查 P1-1：前端 401 无全局处理、统一 Axios 超时 300s（后端 `write_timeout_sec=60`）、角色权限依赖 localStorage 缓存且权限不足无明确提示。

### 实现

- `web/src/api/index.ts`：默认超时改为 `DEFAULT_REQUEST_TIMEOUT = 30_000`；同步长耗时接口（问财查询/订阅立即运行、组合刷新、日记导入导出、可转债回填、清理北交所、补跑覆盖度、删除年度数据）使用 `LONG_REQUEST_TIMEOUT = 65_000`（后端 60s 多留 5s 接收错误响应）；备份 zip 流式下载保持 `timeout: 0`。新增 `setUnauthorizedHandler`，对非 auth 接口的 401 触发全局处理并保留 `status`。
- `web/src/main.ts`：注册全局 401 处理器，清空 auth 状态并跳转 `/login?redirect=...&expired=1`，并发 401 只跳转一次，捕获导航异常；登录/登出/`me` 请求在拦截器中跳过。
- `web/src/views/Login.vue`：展示会话失效提示，跳转目标仅允许站内绝对路径（防开放重定向）。
- `web/src/router.ts`、`web/src/App.vue`：权限不足跳转 `/review?login=1&denied=<path>`，打开切换账号弹窗并明确提示缺少对应页面权限；侧边栏受限菜单点击同样提示；游客带 `login=1` 时清理参数跳转登录页。
- `web/src/auth.ts`：导出 `clearAuthState` 供全局 401 处理。
- 文档：`architecture/overview.md`、`migration/known-issues.md`（K-057）。

### 验证

- `web` 下 `npm run build`（`vue-tsc -b && vite build`）通过。
- 未做浏览器人工验收（401 跳转、会话失效提示、权限不足弹窗）。


## 2026-12-28（第一百四十三轮：修复 P1-2 错误响应泄露上游/内部细节）

### 实现

- `shared/apperr`：新增 `Upstream(message, err)`（502）、`ServiceUnavailable(message, err)`（503）、`PublicMessage(err, fallback)`；原始错误只进入 `Err`，不进入对外消息。
- `shared/httpx`：失败信封增加 `request_id`（`omitempty`，成功响应不带）；5xx 一律使用稳定中文文案并保留日志，不再透传 `echo.HTTPError.Message`；补齐 500/502/503/504 文案。
- 业务模块：指数分时/日K、热榜分时、情绪缓存降级与 502、国家队 engine/service/job、数据管理备份/快照/三池/日线任务、策略表现兜底重算、资金流缓存降级、盘面/同花顺、报告、模拟游戏、竞价、可转债、玄学、问财兜底错误均改为稳定文案 + 服务端日志。
- 任务池：`tasks.publicTaskError` 只展示 `apperr.Message`、超时/取消固定提示或通用「任务执行失败，请稍后重试」；原始错误经 `sanitizeErrorText` 写日志，不再进入任务状态接口。
- 北交所清理告警：`PurgeBeijingData` 的 `warnings` 改为稳定文案，原始 DB 错误写日志。
- 文档：`docs/api/response-standard.md`、`docs/architecture/backend.md`、`known-issues.md`（K-058）。

### 验证

- 新增 `TestErrorHandlerUpstreamHidesDetailsAndReturnsRequestID`（502、`request_id`、响应不含上游 URL/路径/DSN）、`TestErrorHandlerHTTP500HidesMessage`、`TestTaskStatusHidesRawErrorDetails`。
- `go test ./...`、`go vet ./...` 结果见最终回复。


## 2026-12-28（第一百四十四轮：P1-3 问财数据全局化与角色权限边界确认）

### 实现

- 新增迁移 `0007_wencai_global_scope.sql`（sqlite / postgres / mysql）：`wencai_favorite`、`wencai_subscription` 移除 `user_id`、用户级唯一约束与 `idx_wencai_favorite_user`；改为全局 `question_hash` 唯一；旧库重复问句保留最小 id，重复订阅的 run/pick 一并清理（README 说明）。
- Store `wencai.go`：收藏/订阅结构体移除 `UserID`，查询/写入/删除均不再带 `user_id`；`AddWencaiFavorite` upsert 冲突键改为 `question_hash`。
- Service `wencai`（favorites/subscriptions/performance/ports）与 HTTP `collections.go`：全部移除 `userID` 参数、归属校验与 `currentUserID`；`/api/wencai/favorites*`、`/api/wencai/subscriptions*` 仍仅受 `pick:run` 权限保护，所有登录账号共享全局收藏/订阅/运行记录/回测。
- 角色权限：确认 `RolePermissions` 已满足 `super_admin` 全部权限（含 `user:manage`）、`admin` 仅缺 `user:manage`；新增 `TestAdminAndSuperAdminPermissionDifferenceIsOnlyUserManage`、`TestAdminRoleCannotManageUsers`（admin 访问 `/api/users` 403，super_admin 200）。前端「用户管理」入口保持仅 `isSuperAdmin` 可见。
- 测试：`TestFavoritesCRUDGlobal`、订阅重复冲突改为全局语义；新增 `TestWencaiGlobalScopeMigrationUpgrade` 覆盖旧库重复数据清理、`user_id` 列移除与全局唯一约束。
- 文档：`architecture/backend.md`、`api/api-inventory.md`、`migration/feature-matrix.md`、`decisions.md`（D-037）、`known-issues.md`（K-059）。

### 验证

- `go test ./...`、`go vet ./...` 结果见最终回复；前端未改代码，沿用上一轮 `npm run build` 通过结果。


## 2026-12-28（第一百四十五轮：页面/按钮/接口权限分层收口）

### 实现

- 只读分析页统一 `data:read`：`web/src/auth.ts` `PAGE_PERMISSIONS` 补齐 `/review /hot-rank /ff /cloud /live /xuanxue /nt /quotes`，`/track` 与 `/watchlist` 页面改为 `data:read`；`web/src/App.vue` 侧边栏 `perm` 同步；后端 `review/indices/sentiment/live/xuanxue/fundflow(GET)/hotrank(GET)/nationaltm(GET)/usmarket/crypto` 全部显式挂载 `data:read`。
- `/track` 读写拆分：`track.Register` 接收读/写两组中间件，后端 GET `data:read`、POST/DELETE `data:write`；前端 `Track.vue` 只读隐藏刷新、补跑、批量停用、入场/退出/停用与复选框，保留只读的“刷新列表”“详情/K线”和加自选（`watchlist:write`）。
- 解除 `isAdmin` 误用：`FundFlow.vue` 抓取最新、`HotRank.vue` 加自选、`AlertCenter.vue` 与 `localAlerts.scan` 全部改为具体权限点；`useWatchlistToggle` 暴露 `canToggle`（`watchlist:write`），无权限时不拉 `/api/watchlist`、`toggle` 给出提示。
- 写操作按钮收口：`DataManage.vue` 抓取行情/日更/K线回补/资金导入包在 `can('data:write')` 内，只读时跳过 `loadBfStatus`，用户管理/备份/清理北交所改用 `user:manage`；`NationalTm.vue` 同步/重算/考古/修复仅 `data:write`；`HotRank`/`Review`/`Live`/`Auction` 加自选按钮按 `watchlist:write` 隐藏。
- `/watchlist`：页面权限 `data:read`；自选/曾涨停/可转债页签与添加按钮仅 `watchlist:write`，viewer 默认落到集合竞价并纠正地址栏，`onMounted` 仅在有写权限时加载自选与分组。
- 测试：`TestWiringEndToEnd` 增加 viewer 对 `/api/review/dates`、`/api/ff/dates`、`/api/nt/latest-date`、`/api/track/summary` GET 200，以及 `/api/track/refresh`、`/api/track/catch-up`、`/api/track/pool/999`、`/api/ff/fetch`、`/api/nt/sync` 返回 403。
- 文档：`architecture/backend.md`、`api/api-inventory.md`、`migration/decisions.md`（D-038）、`known-issues.md`（K-060）。

### 验证

- `npm --prefix web run build` 通过。
- `go test ./...`、`go vet ./...` 结果见最终回复。


## 2026-12-28（第一百四十六轮：P1-4 静态资源缓存、缺失资源 404 与 Go 层 gzip）

### 实现

- `backend/internal/transport/http/spa.go`：启动时预读内嵌静态资源，预计算 SHA-256 ETag 与 gzip 内容；请求阶段不再 `fs.ReadFile`。`assets/*` 返回 `Cache-Control: public, max-age=31536000, immutable`，`index.html` 与 SPA 回退返回 `no-cache`；支持 `If-None-Match` 304、HEAD、`Content-Length`、`X-Content-Type-Options: nosniff`。缺失的 `/assets/*`、`/assets` 及任何带扩展名路径直接 404，只有无扩展名路由回退 `index.html`；`/api*` 保持 API 404。
- Go 层 gzip：对 >=1KB 的文本/JS/JSON/XML/SVG 按 `Accept-Encoding: gzip` 返回预压缩内容（解析 q=0），附加 `Vary: Accept-Encoding`，gzip 与原始内容使用不同 ETag；Nginx 侧 gzip 保持启用。
- `web/vite.config.ts`：移除 `chunkSizeWarningLimit: 2000`，恢复 Vite 默认 500KB 告警。
- 按用户明确要求，未对 ECharts 做异步加载或独立 vendor chunk 拆分，仅保留大包告警可见。
- 测试：新增 `spa_test.go` 覆盖缓存头、ETag/304、缺失静态资源 404、SPA 路由回退、gzip 解压一致性、q=0、gzip ETag 304 与 HEAD；`TestSPAFallback` 补充缓存头与缺失资源 404 断言。
- 文档：`architecture/deployment.md`、`migration/decisions.md`（D-039）、`known-issues.md`（K-061）。

### 验证

- `go test ./internal/transport/http -run TestSPA -count=1` 通过。
- `go test ./...`、`go vet ./...`、`npm --prefix web run build` 结果见最终回复。


## 2026-12-28（第一百四十七轮：P1-5 前端生命周期清理收口）

### 实现

- `NationalTm.vue`：移除两个裸 `setInterval`，同步/修复任务轮询改用 `pollTask` + `AbortController`（2s 间隔、不退避、串行请求）；`onBeforeUnmount` abort 两路轮询并设置 `disposed`，在途响应/终态刷新不会在卸载后执行；新任务先 abort 旧轮询。
- `Portfolio.vue`：抽屉 `keydown` 改为 `bindDrawerKey`/`unbindDrawerKey` 成对管理（`nextTick` 回调校验 `drawerOpen`/`disposed`）；搜索防抖、blur 延迟与抽屉关闭延迟定时器统一清理；搜索异步回调加 `disposed` 守卫。
- `Watchlist.vue`（自选搜索防抖）、`HotRank.vue`（行点击防抖）、`Picker.vue`（复制提示）、`TradeDatePicker.vue`（blur 延迟）补齐卸载清理与卸载后回写守卫。
- `DataManage.vue`：新增 `disposed` 守卫，`onUnmounted` 标记后所有在途请求/回调不再创建新轮询、更新进度或触发备份下载。
- `localAlerts.ts` / `App.vue`：`stopAlertEngine` 一并移除 `storage` 与 `visibilitychange` 监听；`App.vue` 卸载调用 `stopAlertEngine` 并移除命名全屏监听，保留时钟/交易日轮询清理。
- 文档：`architecture/overview.md` 新增「生命周期与清理约定」，`decisions.md`（D-040）、`known-issues.md`（K-062）。

### 验证

- `npm --prefix web run build`（`vue-tsc -b && vite build`）通过。
- 本轮未改后端，未运行后端测试；未做浏览器手工切换页面验收。
