# 前端轮询治理设计记录

> 日期：2026-12-29
> 范围：`web/src` 下全部页面与全局服务的接口轮询、定时器与市场时段门控
> 状态：已实现并提交（`6b4595a`），前端测试与构建通过；未执行线上部署与真实浏览器全天候观测

## 1. 背景与问题

开盘状态相关页面（自选观察、复盘、资金流、盘面动态、全网热榜、美股、加密、集合竞价）过去各自实现轮询：有的用 `usePoll`，有的直接 `setInterval`，有的在 `onMounted` 里只做本地时间判断。共同问题是：

1. **收盘后仍高频请求**：自选 5s、可转债/曾涨停 5s、资金流 10s、复盘指数 10s、盘面异动 5s 等定时器不区分交易时段；页面不卸载就一直打接口。
2. **午休仍按盘中频率运行**：部分页面只是把间隔从 10s 调到 30s，没有停止请求。
3. **节假日只判断周一到周五**：`App.vue` 的 `marketStatus`、`localAlerts.cnMarketStatus`、`Auction.vue` 的竞价窗口、各页面 `rtInterval()` 都是“工作日 + 时间”近似，法定节假日会空转。
4. **交易日历存在两套状态**：`App.vue` 单独请求 `/api/trading-day` 并缓存；页面无法复用，且 App 使用浏览器本地时区的小时分钟，和 `tradingDay.ts` 的东八区工具不一致。
5. **门控能力缺失**：`usePoll` 只支持固定/动态间隔与页面可见性，无法按“只在交易时段/页签/任务运行中”启停；各页面只好自己写 `setInterval` 检查条件。
6. **美股/加密被 A 股逻辑误伤的风险**：不能因为 A 股 15:00 收盘就把美股/加密轮询停掉；反过来，美股也不能沿用 A 股交易时段。
7. **任务进度轮询与行情轮询语义不同**：任务只在 `queued/running` 时轮询，终态立即停止；不能套用交易时段，也不能在收盘后停止正在等待的任务。

## 2. 设计原则

按数据变化规律而不是按页面名称决定轮询策略：

| 数据类型 | 代表接口 | 轮询规则 |
|---|---|---|
| A 股实时行情 | 自选报价、指数分时、资金流实时、盘口异动、成交额排行、创业板指 | 仅交易日 `09:15-11:30`、`13:00-15:00`（东八区）轮询；午休、15:00 后、节假日停止；页面打开时仍加载一次最后快照 |
| A 股盘后落库数据 | 可转债放量池、曾涨停池、市场情绪日序列、昨日涨停 | 不前端高频轮询；首屏加载一次 + 手动刷新；可转债/曾涨停池仅在交易日 `18:00-23:00` 每 5 分钟低频检查；情绪日序列在交易日白天 30 分钟检查、夜间停止 |
| 新闻 / 电报 / 全网热榜 | 财联社电报、全网热榜 | 盘后可能更新：交易时段较高频（电报 15s、热榜 5 分钟），其他白天降频（电报 120s、热榜 30 分钟），东八区 `23:00-07:00` 停止 |
| 美股 | 美股快照 | 按纽约时间周一至周五 `09:30-16:00`（自动处理 EST/EDT）每 15s；非美股时段停止，首屏加载一次 |
| 加密 | 加密快照 | 24 小时交易，保持 15s 轮询；不受 A 股收盘影响；页面隐藏时停 |
| 任务进度 | 日更补跑、K 线回补、备份、问财/跟踪/回测任务、历史验证重算 | 只在 `queued/running` 时轮询；`done/error/cancelled` 立即停止；不依赖交易时段；卸载时取消/清理 |
| 集合竞价 | 竞价快照 | 仅交易日 `09:25-09:31` 每 10s 补刷；其他时间不轮询 |
| 本地预警 | `localAlerts` 每 5s 扫描 | 定时器保留用于本地判断，但只有共享交易日会话 `open` 时才调用 `/api/watchlist/quote`；手动“立即检测”不受限制 |

补充原则：

- **交易日历优先**：A 股开市判断来自后端 `/api/trading-day`（最终来源 `trade_calendar`），不使用“周一到周五”代替。
- **fail-closed**：交易日状态未知（接口未返回/失败/缓存无）时按“非交易时段”处理，停止实时轮询；成功后恢复，失败 5 分钟重试。
- **先响应可见性**：任何轮询在页面隐藏时停止，恢复可见时立即补一次（若门控允许）。
- **首屏不空等**：被门控的接口在页面打开时始终先加载一次，避免收盘后进入页面看到空白；后续轮询才受门控约束。
- **不重复请求**：已有首屏加载的页面，`usePoll` 使用 `immediate:false`，避免挂载瞬间打两次。
- **不依赖浏览器本地时区**：所有东八区时间计算使用 `Intl.DateTimeFormat(..., { timeZone: 'Asia/Shanghai' })`；美股使用 `America/New_York`。

## 3. 总体设计

### 3.1 纯时间/时段工具：`web/src/utils/marketSession.ts`

无 Vue/DOM/网络依赖，便于单元测试：

- `cnSessionPhase(now)`：A 股连续竞价时段，东八区 `09:15-11:30`、`13:00-15:00`，左闭右开。返回 `open` / `lunch` / `closed`。
- `cnMarketStatusAt(now, tradingDay)`：合并交易日历与时段。`tradingDay === null` 返回 `null`；`false` 返回 `closed`；`true` 时映射为 `trading` / `lunch` / `closed`。
- `isCnMarketOpenAt(now, tradingDay)`：仅 `trading` 为 true。
- `isCnNight(now)`：东八区 `23:00-07:00`，用于新闻/电报/热榜夜间停止。
- `isCnPoolRefreshWindow(now, tradingDay)`：仅交易日 `18:00-23:00`，用于盘后落库数据的低频检查。
- `isCnAuctionWindow(now, tradingDay)`：仅交易日 `09:25-09:31`，用于集合竞价补刷。
- `usSessionPhase(now)` / `isUsMarketOpen(now)`：纽约时间周一至周五 `09:30-16:00`，左闭右开；由 `Intl` 自动处理 EST/EDT。

边界说明：

- 时间边界采用左闭右开，`11:30:00` 起算午休、`15:00:00` 起算收盘，避免收盘瞬间仍发起请求。
- 目前未接入美股交易所节假日历：美股页面只在纽约工作日时间判断，遇美国法定节假日仍会轮询；该限制属于低影响边界，记录在“已知限制”与 K-075。A 股页面的节假日判断全部使用交易日历，不依赖此近似。
- 当前后端 `/api/trading-day` 对未收录年份按工作日近似（既有行为）；前端始终信任接口返回值，不自行猜测节假日。

### 3.2 共享交易日会话：`web/src/composables/useCnTradingSession.ts`

模块级单例状态，App 与所有页面共享：

- 初始化：首次调用时创建唯一 `now` ref、1s 时钟 tick、`visibilitychange` 监听，以及独立 `effectScope` 监听 `isAdmin`（已登录）。
- 交易日拉取：
  - 当日 `localStorage` 缓存命中：直接使用，不请求 `/api/trading-day`；安排到东八区次日 `00:00:01` 刷新。
  - 缓存未命中：请求 `/api/trading-day`，成功写入 `{date, isTradingDay}` 缓存。
  - 失败：不写缓存，清空状态，最多 5 分钟后重试；窗口跨日时不超过次日零点。
  - 退出登录：立即清空状态并停止交易日定时器。
- 暴露：
  - `tradingDay`（`boolean | null`）
  - `phase`（`open/lunch/closed`）
  - `marketStatus`（`trading/lunch/closed/null`）
  - `isOpen`（仅交易日 + 交易时段为 true）
  - `statusLabel`（交易/午休/休市）
  - `poolRefreshWindow`（交易日 18:00-23:00）
  - `auctionWindow`（交易日 09:25-09:31）
- App 顶栏状态、页面轮询门控、本地预警引擎全部复用同一份状态，消除三套交易日判断。

### 3.3 通用轮询器增强：`web/src/composables/usePoll.ts`

在保留原有行为（启动即拉/`immediate:false`、可见性暂停与恢复、在途防重入、`stopOnError`、`reschedule`、卸载清理）基础上新增：

- `when?: () => boolean`：门控函数。为 false 时不发业务请求；保留一个 `wakeInterval`（默认 15s）的轻量唤醒检查，只执行条件判断。
- **响应式门控**：内部 `watch(() => allowed())` 追踪 `when` 中读取的响应式状态（如共享会话的 `isOpen`）。条件变化时立即启停，不必等待唤醒定时器；`when` 直接读取 `new Date()` 的非响应式场景仍由 `ensureWake` 定时兜底。
- `immediate?: boolean`：页面已有首屏加载时传 false，避免重复请求。
- 动态间隔：`interval: () => number` 返回下一次间隔；`mode: 'timeout'` 递归排期。动态间隔必须用 timeout（setInterval 无法改变周期）。

状态机：

```
mounted
  └─ start()
       ├─ when false → ensureWake(15s) ──(条件变 true)──┐
       └─ when true  → tick() → fn() → schedule()       │
                                                        │
hidden ── clearAll()；恢复可见 ── 若 running 且 when true → kick() 立即补拉
when 变 false → clear() + ensureWake()；在途请求继续但不再续期业务定时器
unmounted → disposed=true，清定时器与 watch
```

### 3.4 本地预警引擎：`web/src/alerts/localAlerts.ts`

- `startAlertEngine` 通过 `useCnTradingSession()` 获取共享会话，并用 `watch(session.marketStatus)` 同步既有 `marketStatus` ref（供 AlertCenter 展示）。
- 每 5s 的本地扫描保留，但 `scan()` 在非强制模式下先检查 `session.isOpen`；非交易日/午休/收盘不请求 `/api/watchlist/quote`，只更新提示文案并返回 `skipped:'window'`。
- 移除旧的 `inAlertWindow` / `cnMarketStatus` 工作日判断，统一使用交易日历。
- 手动“立即检测”（`scan(true)`）不受时段限制，便于休市时调试规则。

## 4. 逐页面策略与改动

| 页面/模块 | 接口 | 治理前 | 治理后 |
|---|---|---|---|
| `App.vue` | `/api/trading-day` | 独立实现交易日请求、缓存、重试；用浏览器本地时区判断 `marketStatus` | 复用 `useCnTradingSession`，顶栏状态与页面共享同一状态；删除重复逻辑 |
| `Watchlist.vue` | `/api/watchlist/quote` | 5s；仅在自选页签 + 写权限 + 旧 `cnMarketStatus()`；手写 30s 时钟 | `usePoll(when: 自选页签 + 写权限 + 共享 `isOpen`)`；交易时段切回页签由响应式门控立即补拉；非交易时段切换页签补拉一次快照，不轮询 |
| `CbVolume.vue` | `/api/cb-volume/pool`、`/api/watchlist/quote` | 池 60s 无条件；行情 5s 无条件 | 池首屏加载 + 手动刷新；仅交易日 18:00-23:00 每 5 分钟检查；行情 5s 仅交易时段，首屏仍加载一次 |
| `ZengZhangTing.vue` | `/api/zengzhangting/pool`、`/api/watchlist/quote` | 同 CbVolume | 同 CbVolume |
| `Review.vue` | `/api/indices/minute` | 盘中 10s / 午休 30s / 收盘 60s 持续轮询；工作日近似 | 仅交易时段 10s；午休/收盘/节假日停止；首屏加载一次；状态标签/样式改用共享会话 |
| `FundFlow.vue` | 成交额排行、创业板指、实时资金流、市场情绪 | 排行 60s、创业板 300s、实时 10s/30s/60s、情绪 600s 全时段 | 排行 60s、创业板 300s、实时 10s 仅交易时段；情绪交易日白天 30 分钟、夜间及非交易日停止；首屏各加载一次；资金趋势报警仅在 `isOpen` 时触发；状态标签改用共享会话 |
| `Live.vue` | 电报、盘口异动、昨日涨停 | 15s/5s/60s，靠接口返回的 `status` 停轮询，开盘无法自动恢复 | 电报：盘中 15s、其他白天 120s、夜间停；异动：5s 仅交易时段；昨日涨停：白天 5 分钟、夜间 30 分钟；全部交给 `usePoll` 门控与可见性管理；状态展示和语音播报改用共享会话 |
| `HotRank.vue` | 热榜静默刷新 | 5 分钟无条件 | 盘中 5 分钟、其他白天 30 分钟、夜间停止；文案同步更新 |
| `UsMarket.vue` | `/api/us-market/snapshot` | 15s 无条件（A 股逻辑下也会轮询） | 纽约工作日 9:30-16:00 每 15s；非美股时段停止，首屏加载一次 |
| `CryptoMarket.vue` | `/api/crypto/snapshot` | 15s | 保持 15s（24 小时交易），仅做注释明确不受 A 股影响 |
| `Auction.vue` | 集合竞价快照 | 手写 10s `setInterval`，窗口仅 UTC+8 时间、无星期/交易日校验 | `usePoll` + `auctionWindow`（交易日 9:25-9:31）；窗口外唤醒不请求；首屏 `loadDates+load` 保留 |
| `DataManage.vue` | 备份/清理/日更/抓取/回填状态 | 各自 `setInterval`，终态/错误/卸载清理 | 审计确认保留原有终态停止与 `onUnmounted` 清理；任务轮询不套交易时段 |
| `AuctionValidationModal.vue` | 历史验证重算任务 | 提交后每 2s 轮询，done/error/卸载停止 | 已符合任务轮询语义，保持；顶部已有功能说明 |
| `Picker/Track/Backtest/Game/NationalTm` 等 | 任务提交后进度 | `pollTask`（退避、20 分钟硬上限、AbortSignal） | 审计确认均只在提交任务后运行，终态返回；不套交易时段 |
| `localAlerts.ts` | 自选预警扫描 | 本地 5s 定时器 + 工作日时间判断 | 本地定时器保留，但 API 调用严格受共享交易日会话 `isOpen` 门控；手动检测可强制 |

## 5. 任务轮询不变式

任务类轮询不参与交易时段治理，必须满足：

1. **触发点**：只在用户提交任务/自动补跑提交成功后启动。
2. **状态机**：仅 `queued` / `running` 继续；`done` / `error` / `cancelled` 立即停止。
3. **硬上限与退避**：`pollTask` 默认 20 分钟上限、1.15 倍退避、最长 30s 间隔；避免后端状态卡死导致无限转圈。
4. **卸载/取消**：`AbortSignal` 或 `onBeforeUnmount` 清理定时器与在途回调；`disposed` 守卫防止卸载后写 ref/触发下载。
5. **失败可见**：轮询请求失败停止并提示用户刷新确认，不静默继续。
6. **与收盘无关**：收盘后提交的补算/回补任务照常轮询到终态。

本轮审计确认 `useTaskPoll.ts`、`AuctionValidationModal.vue`、`DataManage.vue` 的备份/清理/日更/抓取/回填定时器均满足上述不变式（`DataManage` 卸载清理全部 5 个 timer）。

## 6. 关键取舍与替代方案

| 取舍 | 选择 | 替代方案与不选原因 |
|---|---|---|
| 交易日历放前端还是后端 | 后端已有 `/api/trading-day`，前端只做缓存与门控 | 前端自行维护节假日表易过期且与后端不一致 |
| 交易日状态未知 | fail-closed（停止实时轮询） | fail-open（按工作日近似）会在节假日/断网时持续空转，违背原则 |
| 交易日缓存 | 按东八区自然日 localStorage 缓存，次日零点刷新；失败 5 分钟重试 | 每次页面加载都请求会增加接口压力；长期缓存会跨日错误 |
| 轮询门控实现 | `usePoll` 增加 `when` + 响应式 watch + 轻量 wake | 各页面手写 `setInterval` + visibility 会重复且易漏清理；引入 Pinia 无必要 |
| 午休策略 | A 股实时行情午休直接停止 | 保留 30s 降频仍会在午休产生无意义请求；午休价格不变，停止更合理 |
| 盘后数据 | 首屏 + 手动刷新 + 有限窗口低频检查 | 全时段 60s 轮询浪费资源；完全不检查则 18:00 后重扫结果需用户手动刷新 |
| 新闻/热榜夜间 | 23:00-07:00 停止 | 全天固定 5 分钟在夜间几乎无更新；停止并保留手动刷新更经济 |
| 状态标签来源 | 页面状态统一使用共享交易日会话 | 直接信任第三方接口的 `market_status` 会在节假日显示“交易中”，造成误导 |

## 7. 已知限制与后续项

1. **美股节假日**：`usSessionPhase` 未接入 NYSE 节假日历；美国法定节假日的工作日时段仍会轮询。后续若要严格处理，可引入可靠美股日历接口或静态维护年度休市表。
2. **后端交易日历未收录年份**：`/api/trading-day` 对未收录年份按工作日近似（既有行为）；前端不重复判断。需要保证交易日历抓取任务正常运行。
3. **前端时钟精度**：共享会话 1s tick；响应式门控在边界后 1s 内生效。对于需要秒级精度的场景可进一步改为“计算到下一时段的精确 timeout”，当前 1s 误差可接受。
4. **页面恢复可见**：`usePoll` 恢复可见时若门控为 true 会立即补拉一次；若门控为 false 只重新安排唤醒检查，不发请求。
5. **隐藏标签页**：浏览器会节流后台定时器；`visibilitychange` 隐藏时主动清理全部业务定时器，避免后台继续耗电/请求。
6. **真实浏览器全天候验证**：本轮以 Vitest/jsdom + 构建验证为主，未进行真实浏览器跨 9:15/11:30/13:00/15:00/18:00/23:00 的长时挂机观测；上线后建议观察 Network 面板与后端访问日志确认。
7. **提交与部署状态**：代码已随 `6b4595a` 提交到 `main`；线上部署与部署后的真实浏览器全天候验收尚未完成，需在发布后确认 Network 面板与后端访问日志。

## 8. 测试与验收

### 8.1 自动化测试

- 新增 `web/src/utils/marketSession.test.ts`（10 项）：
  - A 股 9:15/11:30/13:00/15:00 边界、午休；
  - 交易日历 false（模拟节假日）即使工作日时段也不开市；
  - 交易日状态 null 时 fail-closed；
  - 18:00-23:00 盘后窗口、9:25-9:31 竞价窗口、夜间 23:00-07:00；
  - 美股冬令时/夏令时/周末边界。
- 新增 `web/src/composables/usePoll.test.ts`（5 项）：
  - `when` 为 false 不请求、只按 wakeInterval 检查；恢复 true 后立即拉取并按周期轮询；再次 false 停止；
  - 响应式 `when` 变化立即启停（不等待 wakeInterval）；
  - `immediate:false` 初始不拉取；
  - 页面隐藏停止、恢复可见立即补一次；
  - 卸载后不再触发。
- 全量前端测试：6 个测试文件、50 项通过。
- `npm run build`（`vue-tsc -b && vite build`）通过。

### 8.2 验收清单（上线后人工核对）

- [ ] 交易日 9:14 前打开各页面：无高频行情请求；9:15 后 1-2s 内开始轮询。
- [ ] 11:30 后自选/复盘/资金流/盘面异动/热榜请求停止；13:00 恢复。
- [ ] 15:00 后 A 股实时接口停止；页面保留最后快照；手动刷新仍可用。
- [ ] 法定节假日（工作日）打开页面：A 股实时轮询不发起请求；App 顶栏显示“休市”。
- [ ] 18:00-23:00 可转债/曾涨停池每 5 分钟检查一次；23:00 后停止。
- [ ] 新闻/电报/热榜盘后降频、23:00 后停止；次日 7:00 恢复低频。
- [ ] 美股页面在纽约 9:30-16:00 轮询、之外停止（注意美国节假日边界）；加密页面保持 15s。
- [ ] 提交日更补跑/备份/历史验证重算后：只在 queued/running 轮询，完成/失败/卸载立即停止。
- [ ] 切换浏览器标签页：隐藏期间无请求；恢复可见立即补一次（交易时段内）。
- [ ] 后端访问日志中不再出现收盘后自选/复盘/资金流的高频请求。

## 9. 回滚方案

- 前端为纯展示/轮询策略改动，不涉及数据库 schema 与后端接口契约；回滚只需还原本轮 `web/src` 改动。
- 若交易日会话出现异常，可临时让相关页面回退为“首屏加载 + 手动刷新”，不影响核心数据读写。
- 后端 `/api/trading-day` 行为未改动，回滚前端不会影响后端交易日服务。

## 10. 涉及文件

新增：

- `web/src/utils/marketSession.ts`
- `web/src/utils/marketSession.test.ts`
- `web/src/composables/useCnTradingSession.ts`
- `web/src/composables/usePoll.test.ts`
- `docs/architecture/frontend-polling.md`

修改：

- `web/src/composables/usePoll.ts`
- `web/src/utils/tradingDay.ts`（导出 `cnClockParts` 供时段工具复用）
- `web/src/App.vue`
- `web/src/alerts/localAlerts.ts`
- `web/src/views/Watchlist.vue`
- `web/src/views/CbVolume.vue`
- `web/src/views/ZengZhangTing.vue`
- `web/src/views/Review.vue`
- `web/src/views/FundFlow.vue`
- `web/src/views/Live.vue`
- `web/src/views/HotRank.vue`
- `web/src/views/UsMarket.vue`
- `web/src/views/CryptoMarket.vue`
- `web/src/views/Auction.vue`
