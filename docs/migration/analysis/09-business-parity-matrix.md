# 09 · 业务规则对照矩阵（K-004）

> 目标：每个业务模块都要有「Go 与原 Python 行为一致」的证据，或明确记录差异。
> 对照方式：
> - **U**：纯函数单测，期望值由原 Python 函数生成（逐值比对）；
> - **A**：同一库副本下，Python 与 Go 的 HTTP 响应逐字段比对；
> - **B**：浏览器联调（原前端 + Go 后端）；
> - **M**：人工核对源码/口径。
>
> 状态：✅ 已对照 · ◐ 部分 · ✗ 未对照

## 1. 公共基础

| 模块 | 对照 | 证据 | 状态 |
|---|---|---|---|
| 响应信封/错误 | U+M | `httpx` 测试、`docs/api/response-standard.md` | ✅ |
| 数值舍入（Python round） | U | `numutil` 对照向量（12.345/2.675/1.005…） | ✅ |
| 情绪周期 `classify_cycle` | U | `marketcycle` 阈值表 + track 测试 | ✅ |
| 涨跌停幅度/板块/ST | U | `strategy/factors` 对照 | ✅ |
| 成交假设与成本 | U | `strategy/execution`（0.126/0.176/0.302%） | ✅ |
| 负面清单 | U | `strategy/negative` 七类场景 | ✅ |
| 玄学历法 | U | `lunar-go` 锚点与镜像内 lunar-python 一致 | ✅ |
| AQS v2 / 价格特征 | U | 8 组 JSON 对照 + 9 组原语对照（Python 生成期望值） | ✅ |
| 跟踪支撑位/凯利 | U | 三组支撑位、四组凯利（Python 对照值） | ✅ |

## 2. 行情与数据

| 模块 | 对照 | 证据 | 状态 |
|---|---|---|---|
| 复盘 `review/*` | A+B | overview/ladder/sector 一致；emotion 仅成交额口径差 | ✅ |
| 指数 `indices/*` | A | 腾讯源映射；外部失败已记录 | ◐ |
| 市场情绪 `sentiment` | A | 解析与缓存回退 | ✅ |
| 热榜 `hotrank/*` | A | 同一快照戳 history 完全一致 | ✅ |
| 资金趋势 `fundflow/*` | A | dates/board/history/rank-* 一致 | ✅ |
| 盘面动态 `live/*` | A | changes/stats/detail 一致；同花顺端点 503 | ◐ |
| 成交额 `market_amount` | A | 与 Python 差约 0.1%（官方源，K-018） | ◐ |
| 板块资金抓取 `/ff/fetch` | B+A | 东财失败自动降级财联社（451 行） | ✅ |
| 全市场快照 | U+M | 字段映射与 4.5% 过滤 | ✅ |
| 三池抓取 | M | 真实接口响应与生产库逐字段核对 | ✅ |

## 3. 策略与统计

| 模块 | 对照 | 证据 | 状态 |
|---|---|---|---|
| `ma-break` | U | 构造数据：突破日/量比/72 分 | ◐ |
| `closing-5pct` | U | 五模型代表分数 74/70/66/20/50 | ◐ |
| `stock-skill` | U | 四种形态 + 排序 | ◐ |
| `money-flow` | U | 五种模式与封顶分 | ◐ |
| `limit-up-pullback` | U | 涨停→缩量→企稳，100 分 | ◐ |
| `xuanxue-wuxing` | U | 分类矩阵、月相/节气/水逆 | ◐ |
| `zhaban-dip-buy` | U | 首板低吸 100 分 | ◐ |
| `trend-resonance` | U | 260 根上升趋势，95 分 | ◐ |
| `long-kong-long` | U | 92/70/40 三档 | ◐ |
| 9 套策略整体（同一交易日全信号） | A | 20261204：7/9 直接一致；`limit-up-pullback` 与 `trend-resonance` 的差异经查是 Python 运行时自动补 K 并改写自身库副本导致（在干净库上直接调用 Python `signals_for_date`，9/9 的票、模式、分数完全一致） | ✅ |
| picker `/pick` | B | 任务→轮询→结果渲染 | ◐ |
| pick_perf `/pick-perf/*` | A+B | summary/rows/signals/task 一致；run/reconcile 单测 | ✅ |
| 回测 `/backtest` | U+A+B | 指标单测；页面任务跑通；20261127~20261204 逐笔对照 68/68 完全一致（票、买卖价、毛/净收益、跳空、退出原因）；`avg_pnl` 指标因 Python 变量遮蔽 bug 不同（K-036） | ✅ |

## 4. 其它业务模块

| 模块 | 对照 | 证据 | 状态 |
|---|---|---|---|
| 涨停跟踪 `track/*` | U+A+B | 支撑/凯利、只读池/汇总、详情、入池、purge | ✅ |
| 自选 `watchlist/*` | A+B | 13 个端点、页面交互 | ✅ |
| 曾涨停/可转债池 | U | 档位/次数/日历空洞 | ✅ |
| 集合竞价 `auction/*` | U+B | AQS 对照；页签 AQS 筛选/排序 | ✅ |
| 模拟游戏 `game/*` | U+B | 盲 K、交易、结算、随机选股 | ◐（分时受时段限制） |
| 组合 `portfolio/*` | U+B | 费用/成本/盈亏、买入卖出、刷新与创建 | ✅ |
| 复盘日记 `diary/*` | U+B | CRUD、导入导出、页面保存 | ✅ |
| 每日报告 `report/*` | A+B | 天数/正文/检索、页面切换 | ✅ |
| 玄学 `xuanxue/*` | U+A+B | 日历锚点、9 个端点、页面 | ✅ |
| 国家投资 `nationaltm/*` | U+B | 分析引擎、修复、同步、页面任务 | ◐（基本面衍生字段，K-027） |
| 用户与权限 `auth/users` | U+A+B | 登录、权限、全站门禁 | ✅ |
| 数据管理 `dataadmin/*` | U+B | 状态/池/体检/备份/日线补全/今日 | ✅ |
| 加密/美股观察 | U+B | 快照与页签 | ✅ |

## 5. 已补充的逐表对照（2026-12-22）

| 对照 | 方法 | 结果 |
|---|---|---|
| 9 套策略全信号 | 同库、同窗口 `/api/pick` | 9/9 一致（2 处差异经查为 Python 运行时改写自身库） |
| 回测逐笔 | Python `engine.run`（禁用补 K）vs Go `/api/backtest` | 68/68 笔一致，信号 180、跳过 112 一致；`avg_pnl` 见 K-036 |
| 跟踪状态流转 | Python `refresh_all`（跳过补池）vs Go `track/refresh` | 2105 行 0 差异（updated 47、ready 0 一致） |
| 国家队整表 | Python `run_analysis()` vs Go `nt/reanalyze` | 11719 行 0 差异；置信分布 B9655/C2055/D9 一致 |

仍然未覆盖：少数外部源不可达时的降级行为（受网络时段影响）。

## 6. 结论

- 纯计算逻辑（因子/成本/AQS/玄学/支撑位/凯利）已逐值对照。
- 多数模块的 HTTP 输出已对照或已在原前端联调。
- 业务规则的**全量逐票对照**仍集中在策略、回测、跟踪引擎、国家队引擎四处（第 5 节）。
- K-004 保持「进行中」，以上第 5 节即为后续清单。
