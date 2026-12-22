# 03 · 策略 / 回测 / 跟踪 / 集合竞价 / 复盘引擎 迁移分析

> 分析对象：`fight-for-stock/backend/app`（原 Python 项目，只读）。
> 目标：迁移到 Go + Echo v5 前，冻结业务口径与数值语义。
> 所有结论均来自代码；无法从代码确认的标注「待确认」。

---

## 0. 模块地图与公共依赖

| 子系统 | 文件 | 入口 |
|---|---|---|
| 策略注册/分发 | `strategy/registry.py` | `run_strategy()` `registry.py:17` |
| 公共因子 | `strategy/factors.py` | `limit_pct` `factors.py:62`、`classify_cycle` `factors.py:151` |
| 成交假设/成本 | `strategy/execution.py` | `net_pnl_pct` `execution.py:105` |
| 负面清单 | `strategy/negative_list.py` | `negative_check` `negative_list.py:11` |
| 回测 | `backtest/engine.py` | `run()` `engine.py:117` |
| 跟踪 | `track/engine.py`、`support.py`、`migrate.py` | `refresh_all()` `engine.py:296` |
| 集合竞价 | `auction.py`、`auction_logic.py` | `capture()` `auction.py:158`、`snapshot()` `auction.py:438` |
| 选股工作台 | `picker.py` | `signals_for_date()` `picker.py:43` |
| 收益统计 | `pick_perf.py` | `run_date()` `pick_perf.py:238` |
| 复盘 | `review/engine.py` | `daily_overview()` `engine.py:16` |

数据访问统一走 `app.data.store`（`get_pool`、`get_snapshot`、`trading_dates`、`get_kline_series_many` 等）。表结构见 `data/tables.py`。

---

## 1. 策略接口：输入 / 输出 / 参数 / 模式 / 注册分发

### 1.1 统一签名
每套策略都是模块级函数 `run(date_from: str, date_to: str, params: dict | None) -> list[dict]`：
`stock_skill.py:29`、`closing_5pct.py:46`、`limit_up_pullback.py:92`、`long_kong_long.py:106`、
`ma_break.py:36`、`money_flow.py:66`、`trend_resonance.py:33`、`xuanxue_wuxing.py:55`、`zhaban_dip_buy.py:130`。
参数全部用 `p.get(key, default)` 就地解析，**没有统一的参数 schema**（例如 `stock_skill.py:35-39`、`limit_up_pullback.py:95-103`、`zhaban_dip_buy.py:133-146`）。

### 1.2 统一输出结构
每条信号是一个普通 dict，公共字段：
```
date, code, name, strategy, mode, price, score, meta_json
```
（`stock_skill.py:173-191`、`closing_5pct.py:232-252`、`limit_up_pullback.py:292-312`）。
- `meta_json` 是 `json.dumps` 字符串，由 `pack_meta()` 生成，**自动剔除 None 值**（`factors.py:141-142`）。
- 个别策略额外带 `tradeable`（布尔，`ma_break.py:117`、`money_flow.py:279`）。
- `mode` 是中文标签，是**下游判断语义的唯一依据**：回测用 `"回避"`、`"弱转强"`、`"低吸"` 做子串匹配（`backtest/engine.py:101, 212-213`），选股/统计用 `AVOID_KEY="回避"`（`picker.py:22, 145`）。

### 1.3 模式(modes)与注册表
`STRATEGIES` 是手写 dict，每个策略含 `label` 与 `modes` 列表（`registry.py:39-139`）。
`run_strategy()` 是**长 if/elif 链**，每个策略接受多个别名（hyphen / underscore / 中文），未知名称抛 `ValueError`（`registry.py:17-36`）。没有装饰器自动注册，也没有统一基类。

### 1.4 共用的截断口径
几乎所有策略末尾都有同一段「按 (date, code, mode) 去重 + 按 score 降序 + 截断到 `top_n * len(dates)`」：
`stock_skill.py:194-204`、`closing_5pct.py:254-262`、`limit_up_pullback.py:315-325`、`ma_break.py:133-141`、`money_flow.py:112-121`、`trend_resonance.py:138-147`、`xuanxue_wuxing.py:180-189`。
> **迁移风险**：`top_n * len(dates)` 意味着结果依赖调用窗口长度。`picker.py` 的文档明确警告：工作台与收益统计必须用同一窗口，否则「看到的票」≠「统计的票」（`picker.py:51-54`）。Go 端必须保留这个窗口相关性，不能「优化成每日独立 top_n」。

---

## 2. 九套策略的核心规则（归纳）

### 2.1 stock-skill（四大短线形态）`stock_skill.py`
- 候选 = 当日涨停池 ∪ 炸板池，仅沪深 A 股（`is_a_share`，`stock_skill.py:65-70`）。
- 先过负面清单 + 成交额门槛（默认 3 亿，`stock_skill.py:82-95`），再在**存活集**上算成交额排名（`:97`）。
- 四形态互斥、取最高分（`:171`）：
  1. 弱转强：炸板次数 ≥ `weak_break`(1) 且换手 ≥ `weak_turnover`(10) 分（`:121-134`）。
  2. 新龙头卡位：前日最高连板 ≥ 3 且断板、今日早封（< 30 分钟）（`:136-148`）。
  3. 逆市加速：`env_bad`（跌停 ≥ 10 或涨停 < 20，`:58`）且秒板（< 15 分钟）或 09 点封板（`:150-157`）。
  4. 高辨识度核心：成交额排名 ≤ `leader_amt_rank`(5) 或成交额 ≥ 15 亿（`:159-167`）。
- 依赖表：`limit_up_pool`、`break_pool`、`limit_down_pool`。

### 2.2 closing-5pct（收盘涨幅 ≥ 5% 四模型）`closing_5pct.py`
- 候选 = 涨停池 ∪ 炸板池（pct ≥ 5%）∪ 全市场快照中 5% ≤ pct < 涨停价-0.5 的「隐形大阳」（`:67-85`）。
- 板块白名单只放主板/创业板，科创板仅参考（`BOARD_ALLOW`，`:32, 108`）。
- 模型优先级（后写的用 `max` 保留最高分）：
  1. 诱多出货（回避）：未封板且振幅 ≥ 10%，或成交额 ≥ 15 亿且振幅 ≥ 6%（`:134-149`）。
  2. 大阳强洗（未封板）：换手 ≥ 15 且额 ≥ 5 亿 → 66 分（`:151-170`）。
  3. 烂板弱转强：炸板 ≥ 2 且换手 ≥ 8 → 68 分（`:172-185`）。
  4. 高辨识度流动性：额 ≥ 15 亿或排名 ≤ 3 → 74 分（`:187-201`）。
  5. 主升温和加速：连板 ≥ 2、换手 < 15、早封 → 70 分（`:203-219`）。
  6. 兜底普通涨停：额 ≥ 6 亿 → 45 分（`:221-228`）。
- 依赖：`limit_up_pool`、`break_pool`、`market_snapshot`。

### 2.3 long-kong-long（龙空龙）`long_kong_long.py`
- 先定环境（`classify_cycle`），再定龙：`_pick_leader` 按 (连板数降序, 封板时间升序, 成交额降序) 排序取第一（`:53-79`）。
- 合格龙头：高度 ≥ `min_height`(3)、且 (唯一 或 梯队 ≥ 3)、且梯队 ≥ `breadth_min`(2)（`:138-143`）。
- 主升/发酵 + 合格 → 龙头炸板回封=「分歧转一致」(86+)，否则「总龙头主升」(80+)；另扫 2 板烂板回封「弱转强试错」(70)（`:145-169`）。
- 否则强制空仓：「空·退潮」「空·无龙」，仍对龙头输出 40 分的回避信号（`:170-181`）。

### 2.4 limit-up-pullback（涨停缩量回调）`limit_up_pullback.py`
- 先按 code 聚合历史涨停，定位「最近一次涨停距窗口 ≤ max_gap」，补拉日线（`:120-140`）。
- 逐日、逐票对最后一次涨停日 `ref_d` 计算：`pull_chg`（回调幅度）、`vol_ratio`（当日量/涨停日量）、`avg_ratio`（回调期均量比）、下影线、十字星、是否破位（`< 涨停日 low`）、是否深调（`pull_chg <= pull_min`）（`:189-208`）。
- 回避类（各 40 分）：连板 > `board_max`(2)、破位、放量（`vol_ratio ≥ 1`）、深调（`:233-248`）。
- 可买：非退潮、环境 ∈ (主升/发酵) 或 `allow_choppy`、`vol_ratio ≤ vol_max(0.65)`、`avg ≤ avg_vol_max(0.85)`，且末端企稳（跌幅收窄/长下影/十字星）（`:249-279`）。评分从 50 起，按连板、缩量、回调深度、企稳、封板时间、换手、环境累加。

### 2.5 ma-break（MA20 放量突破 + 缩量小阳）`ma_break.py`
- 突破日：前收 < MA20 且当日涨停收 ≥ MA20（`_break_signal`，`:145-163`）。
- 量比 `vr = 当日量 / 前5日均量`：< 3 回避、≥ 6 回避、3~4 标准（60 分）、4~6 偏大（64 分）（`:175-184`）。
- 入场：突破后 1~10 日内首个「缩量小阳」（收 > 开、0.3% ≤ 涨幅 ≤ 3%、量 ≤ 前5日均量）（`:98-131, 196-208`）。

### 2.6 money-flow（龙头资金接力）`money_flow.py`
- 候选仅当日涨停池；用 K 线倒推连板身位（`_board_count`，`:151-163`），因为池里的 `consecutive` 历史常为空。
- 身位权重 `_BOARD_SCORE = {1:6,2:10,3:22,4:18,5:4,6:16}`（`:60`）。
- 分档：≥ 5 板「五板陷阱」封顶 45 不可买；退潮封顶 40；3 板「三板主攻」上限 100 可买；4+ 板「高标接力」上限 90；2 板仅在发酵/主升给 55 观察档（`:194-209`）。
- 总分 = 身位 + 周期 + 封板率 + 资金额档 + 质量（首封/炸板/封单）+ 主线集群 + 量能（`:269`）。
- 依赖 `review.engine.daily_overview` 算情绪周期（`:90-95`，延迟导入避免循环依赖）。

### 2.7 trend-resonance（趋势共振）`trend_resonance.py`
- 候选 = 当日快照 ∪ 涨停池 ∪ 日线成交额 ≥ `min_amount` 的全市场（补齐名称）（`_build_candidate_pool`，`:157-208`）。覆盖沪深全口径含科创板。
- 指标：MA5/10/20/50/120/250、量比、120 日高点偏离、MA120 斜率与上行天数、MACD(12,26,9)（`:259-335`）。
- 8 条趋势过滤（`:343-383`）：价格 > MA50/120/250；MA50 > MA120/250；MA120 > MA250；MA120 上行 ≥ 15 天；距 120 日高 ≤ 25%；20 日涨幅处于候选前 30%；量比 ≥ 1。
- 买入信号取最高分（`:436-474`）：回踩 MA20 企稳(80) > MACD 零轴上金叉(78) > 均线粘合突破(76) > 缩量回调结束(74) > MACD 零轴下金叉(70) > 趋势确认(60 兜底)。
- 趋势强度加分 0~15（`:391-428`）。

### 2.8 xuanxue-wuxing（玄学五行）`xuanxue_wuxing.py`
- 依赖 `xuanxue.calendar.daily` 与 `industry_wx`（行业→五行映射）。
- 环境系数 `env_mult = 月相 × 节气 × 水逆`（`:86-89, 218-251`）：满月 0.85、新月 1.10；吉节气 1.12；2026 水逆区间 0.80。
- 分级 `_classify`（`:194-211`）：凶日优先回避；五行 ∈ attack∩strong=0 级、仅 attack=1、仅 strong=2、随缘=3、凶=4。基础分 `{0:85,1:70,2:55,3:35,4:10}`，最终 `min(100, base×env_mult)`（`:214-215, 153`）。
- 含硬编码 2026 水逆表与农历日名映射（`:39-52`）——**迁移时需数据化，不可硬编码**。

### 2.9 zhaban-dip-buy（涨停炸板次日低吸）`zhaban_dip_buy.py`
- 候选 = 窗口内炸板池、可交易板块、非 ST（`:166-172`）。
- 逐票判据：冲板高度（`_prev_boards+1`）、炸板次数、换手、收盘涨幅、MA5、VWAP、收盘强度、板块共振涨停数、封板时间、情绪周期（`:266-315`）。
- 13 类回避各 40 分；可买从 55 起加分（早封、首板、少炸板、健康换手、强势收盘、缩量、好环境）（`:316-349`）。
- 次日低吸窗口由回测引擎按 mode 含「低吸」处理（见 §3）。

### 2.10 共用负面清单 `negative_list.py`
`negative_check()` 返回 `(是否否决, 理由集合)`（`negative_list.py:11-58`）：
- 否决：ST/退市、成交额 < 5000 万、开盘一字 + 极低换手 + 连板 ≥ 2、连板 ≥ 6。
- 警示（不否决）：炸板未回封、换手 > 25% 未封板。

### 2.11 公共因子 `factors.py`
- `limit_pct`：**只看代码分档**，300/301/688/689 = 20%，其余 10%；ST **不降档**（`factors.py:62-82`）。前端 `limitUp.ts` 同口径。
- `is_tradable_board`：正向白名单（主板+创业板，不含科创）（`:31-54`）。
- `classify_cycle`：退潮优先（跌停 ≥ 12 或封板率 < 55 或涨停 < 25 或成交额环比 ≤ -2000），主升（涨停 ≥ 45 且封板率 ≥ 65 且跌停 ≤ 6 且最高板 ≥ 4），发酵（≥ 35 / ≥ 60 / 跌停 ≤ 12），否则震荡（`:151-165`）。
- `seal_time_seconds`：封板时间距 09:25 的秒数（`:110-122`）。

---

## 3. 回测口径 `backtest/engine.py`

- **T 日收盘出信号**（`run_strategy`，`:126`），先丢掉含「回避」的信号（`_confirm_good`，`:99-101`）。
- **T+1 买入**（`buy_on="open"` 默认，`:135`）：用开盘价近似竞价确认。
  - 弱转强类：要求高开 ≥ `high_open_pct`(2%)，否则作废（`:212-218`）。
  - 低吸类（mode 含「低吸」）：要求 `dip_low_floor(-7%) ≤ gap ≤ dip_high_ceil(3%)`（`:219-224`）。
  - 其它：低开不得低于 `low_open_floor(-1%)`（`:225-228`）。
  - `buy_on="close"` 时买价为 T+1 收盘。
- **封死涨停买不进**：`is_sealed_limit_up(k1, 信号日收盘, 涨停幅度)` 为真则跳过；基准价必须是**信号日收盘**而非 T+1 开盘（`:232-244`）。
- **止损**：T+1 盘中最低价触及 `stop_loss(-5%)` 则按止损价成交；跳空击穿按开盘价；一字板按理论价记账并标注（`:249-263`，配合 `execution.sell_fill_price` `execution.py:90-102`）。
- **T+2 卖出**：`hold_days=1` 时取 T+2 开盘（`:264-269`）。
- **费用**（`execution.py:24-32`）：佣金万 2.5 双边 + 印花税 0.05% 单边（卖）+ 过户费 0.001% 双边 + 滑点 0.1% 双边。往返约 0.302%。`net_pnl_pct = 毛收益 - 买入成本 - 卖出成本`（`execution.py:105-110`）。
- **序列定位**：T+1/T+2 用**个股自身日线序列**的下标，规避停牌（`:187-194`）；中间有空洞时 `_covers` 会重拉（`:71-96`）。
- **统计**（`compute_metrics`，`:319-395`）：
  - 胜率、平均、合计、盈亏比、最大回撤、最终净值；
  - **净值曲线为逐日等权**：同日多笔取均值，`equity *= (1 + day_pnl/100)`，避免同日复利虚增（`:336-350`）；
  - 并列输出成本前后的 `metrics["net"]`（`:371-394`）。

> **必须保留的数值口径**：往返成本 0.302%、逐日等权净值、封死涨停判定用信号日收盘做基准、跳空止损取开盘价。

---

## 4. 跟踪池（涨停缩量回调）状态机与仓位

### 4.1 状态机（`track_pool.status`）
`watching` → `pulling_back`（回调 ≥ 2 天且收盘 < 涨停价，`engine.py:518-519`）→ `ready`（命中入场信号，`:554-562`）→ `entered`（人工确认，`routers/track.py:157-177`）→ `exited` / `expired`。

终态/清理条件（`_refresh_one`，`:521-547`）：
- `days_since_zt > MAX_TRACK_DAYS(7)` → `expired/max_days`；
- 支撑位 `broken` → `exited/broken_support`；
- `pull_pct < MAX_PULL_PCT(-15)` → `exited/too_deep`；
- 派发形态（连续 3 天放量且下跌）`_check_distribution` → `exited/distribution`（`:597-606`）。

### 4.2 入池（`pool_from_limit_up`，`:86-152`）
过滤：非 688/8/4 开头、非 ST/退、成交额 ≥ `MIN_AMOUNT(2e8)`、连板 ≤ `BOARD_MAX+1=3`、去重（`code+zt_date`）。
入池时算四档支撑并落库：`support_close/half/open/low`（`compute_supports`，`support.py:12-48`）。一字板四档坍缩时用前一日结构补足（`support.py:40-48`）。

### 4.3 入场信号（`_detect_entry`，`:627-656`）
只在主升/发酵期评估 1、2；斐波那契窗口(3/5/8/13)独立；断板反包在非退潮期。取最高分：
- `_entry_shrink_staple` 缩量回踩企稳（`:659-706`）；
- `_entry_reversal_ma5` 回马枪站上 5 日线（`:709-758`）；
- `_entry_fib_window` 斐波那契变盘窗口（`:761-792`）；
- `_entry_break_rewrap` 断板反包（只认最新一根，`REWRAP_MAX_GAP=3`，`:795-833`）。

### 4.4 已入场跟踪（`_refresh_entered`，`:323-396`）
- 固定止损：`low ≤ entry_stop` → `stop_loss`。
- 止盈：`high ≥ entry + risk×TAKE_PROFIT_RATIO(2)` → `take_profit`。
- 移动止损：浮盈 ≥ 8% 激活，回撤 3% 触发 `trailing_stop`（常量 `:43-46`）。

### 4.5 凯利仓位（`support.py:147-208`，在路由层挂载）
- 胜率由入场分映射：≤ 50 → 0.30，≥ 100 → 0.65，线性插值（`score_to_win_rate`，`:150-155`）。
- `b = 盈亏比 = (target-entry)/(entry-stop)`，`f_full = (b·p - q)/b`，用半凯利 `f_half`，封顶 `KELLY_MAX_PCT = 0.30`（`:158-208`）。
- 目标价 `target = max(zt_close, entry + risk×2)`（`routers/track.py:57, 70`）。

### 4.6 存量迁移 `track/migrate.py`
- `backfill_supports`：修复一字板坍缩支撑位（`:49-107`）。
- `reset_misjudged`：把 `broken_support` 误判行复位到 `watching`，需 `support_rejudged` 标记（含当时 `support_low`）防反复复活（`:139-216`）。
- `fix_exit_dates`：把 ISO 格式 `exit_date` 修成 `YYYYMMDD`（`:247-271`）。
三步顺序不可反，且写库必须复用 `conn_scope` 的连接（`:20-22, 274-283`）。

---

## 5. 集合竞价 `auction.py` + `auction_logic.py`

### 5.1 采集（9:26 快照）
- 本地触发窗口 09:26~09:29，行情时间戳必须落在 09:25:00~09:29:59（`auction.py:40-43`）；9:30 后 vol/amount 变全天累计，**绝不能入库**（`auction_logic.filter_kept` `:19-47`）。
- 免费源只有当下值，历史日期直接拒绝（`auction.py:172-176`）。
- 覆盖率门禁 97%，不足则退避重试，最多 4 次（`auction.py:45-50, 231-257`）；质量 JSON 写 `meta`。
- 幂等门禁：`fetch_meta` + `meta` 的 retry/attempts/quality 键（`:177-190, 229-251`）。
- 自由流通市值 = 东财 F10 自由流通股本 × 竞价价，进程内按日缓存（`:118-131, 195-207`）。

### 5.2 AQS v2 评分模型（`auction_logic.py:303-901`）
三层：**竞价信号 60 + 历史趋势 40 − 风险惩罚 ≤ 40**，最终 0~100（固定分母，缺失维度按横截面中位数先验或 0.5 中性填充，`aqs_v2` `:670-826`）。
- 信号维度权重：gap 15、vol_vs5 10、amount_ffmv 15、amount_liq 5、gap_chg 5、industry 10（`:584-587`）。
- 历史维度：trend_3_5 15、trend_10 10、excess_5d 10、ma_pos 5（`:588-590`）。
- 风险：过热（≤15）+ 连板（≤10）+ 波动（≤10）+ 走弱（≤5），组间相加封顶 40（`:716-724`）。
- 派生标记：`aqs_rankable`（正向覆盖 ≥ 80% 且风险覆盖 ≥ 75%）、`aqs_tradable`（非 ST、竞价额 ≥ 200 万、非竞价涨停开）、`aqs_candidate`（rankable+tradable+非一致过热）（`:683-686, 745-763`）。
- 批量 `aqs_v2_batch`：先算同板块量比先验，再逐票评分，最后在 rankable 样本内算 `aqs_pct`/`aqs_decile`/`aqs_rank`（`:829-901`）。
- 分段打分统一「左闭右开」，`NaN/inf` 返回 None 而非落最高档（`_band` `:149-168`）。

### 5.3 历史验证（`auction.validation`，`auction.py:516-650`）
严格口径：信号日 T 的 AQS 用 9:25 快照 + **严格早于 T** 的日 K（防未来数据，`price_features` `:382-460`）；入场 T 收盘、出场 T+1 收盘；同一套成本；剔除不可交易/一字涨停买不进/一字跌停卖不出/缺日线（`:621-626`）。
汇总 `validation_summary`（`auction_logic.py:1005-1055`）：按日 Spearman IC、十分位分组统计、候选组表现、小样本提示。

### 5.4 写入/读取的表
- 明细：`call_auction_snapshot`（主键 `(date, code)`，`tables.py:382-401`）。
- 按日汇总：`call_auction_daily_stat`（`tables.py:406-415`），采集后同步刷新、历史回补 `GROUP BY`（`auction.py:150-155, 658-676`）。
- 质量/重试：`meta` 表。

---

## 6. 复盘引擎 `review/engine.py`

- **赚钱效应 `daily_overview`**（`:16-90`）：剔除 ST 后的涨停/炸板/跌停数；`seal_rate = 涨停/(涨停+炸板)`；`break_rate`；连板梯队（高度封顶 6，`:28-31`）；最高板；晋级率（昨日 ≥ 2 板今日仍涨停的比例，`:42-55`）；两市成交额及环比；行业热度。
- **情绪序列 `emotion_series`**（`:93-120`）：逐日 overview 的 zt/zb/dt/封板率/炸板率/最高板/晋级率/成交额/环比。
- **连板梯队 `ladder`**（`:123-144`）：按 `consecutive` 分组（剔 ST）。
- **板块生态 `sector_board`**（`:147-170`）：区间内各行业涨停累计与逐日趋势，取前 6 画趋势。
- **情绪周期**由 `classify_cycle` 给出（`factors.py:151-165`），复盘本身不单独定义周期，只提供指标；周期判定被 money-flow、track、picker、pick_perf、auction 多处复用。

---

## 7. picker / pick_perf

### 7.1 picker（选股工作台）`picker.py`
- `signals_for_date`：用 `(上一交易日, d]` 窗口跑策略（单日窗口会让 stock-skill 等静默返回空，`:43-67`），再按 `date==d` 过滤、去重、截断 `top_n`。
- `build_picks`（`:110-216`）：补日线、读当日池/快照、算情绪周期、参考买入价（竞价=次日开盘 / 尾盘=当日收盘）、次日高开幅度、个股因子、空仓原因（`:99-107`）。现算 `run_pick` 与读库快照共用它，保证同源。

### 7.2 pick_perf（历史收益重算）`pick_perf.py`
- 口径：T 出信号 → T+1 买（竞价开盘/尾盘收盘）→ T+2 卖，四种组合 `r_oo/r_oc/r_co/r_cc`（`:3-8`），并给成本后 `n_*`。
- T+1/T+2 由 `trade_calendar` 解析（`_next_dates` 优先 `store.next_open_days`，否则用池 + 14 天间隔防护，`:76-103`）。
- `run_date`（`:238-380`）：按 `(日期, 策略)` 粒度复用快照、否则真跑；回填 T+1/T+2 开收盘；T+1 封死涨停则四种净收益置空 `untradable=1`（`:324-345`）。
- `pending_reason`：`awaiting_date`（等 T+2）/ `no_kline` / `calendar_gap` / `suspended`（`:354-372`）。
- 滚动窗口 `ROLLING_DAYS=12`、`TOP_N=60`，孤儿 pending 由 `reconcile_orphans` 兜底（`:39-44, 185-231, 383-420`）。
- 落库：`strategy_pick_perf`（明细，`tables.py:52-86`）+ `pick_perf_snapshot`（跑批留痕，`tables.py:91-102`）。

---

## 8. 迁移到 Go 的建议

### 8.1 风险清单
1. **浮点与 NaN 语义**：`_band` 对 NaN/inf 返回 None、缺失维度中性填充、左闭右开区间（`auction_logic.py:149-168, 581`）。Go 的 `math.NaN()` 比较与 `float64` 一致，但必须显式判 `IsNaN/IsInf`，不能依赖默认零值。
2. **窗口相关性**：`top_n * len(dates)` 与 `(上一交易日, d]` 上下文（`picker.py:51-54`）。Go 若改成「每日独立」会改变选股集合。
3. **日期/时区**：多处按东八区取「今天」（`track/engine.py:23`、`pick_perf.py:37`、`routers/track.py:21`）。Go 必须用 `time.FixedZone("CST", 8*3600)`，不要依赖 `time.Local`。
5. **字符串比较日期的隐含假设**：`exit_date` 用字符串比较，ISO 格式会错位（`track/migrate.py:247-254`）。Go 需统一 `YYYYMMDD`。
6. **`meta_json` 的 None 剔除**：`pack_meta` 丢 None（`factors.py:141`）。Go 用 `map[string]any` + 自定义序列化或 `omitempty` 复刻。
7. **ST 判定**：`"ST" in name.upper()`（`factors.py:23-25`），含 `*ST`。
8. **凯利与胜率映射**、**成本常量**、**封板率/周期阈值**都是硬编码数值，必须原样保留并集中为常量。
9. **玄学模块**依赖外部历法引擎与硬编码 2026 水逆表（`xuanxue_wuxing.py:39-52`），需评估 Go 端是否有等价历法库（待确认）。
10. **SQLite 并发写**：迁移.py 的注释记录了另开连接导致 UPDATE 静默丢失（`track/migrate.py:20-22`）。Go 端需明确事务边界。

### 8.2 必须保留的数值口径（回归基线）
- 交易成本：买 0.125%、卖 0.176%（`execution.py:31-32`），往返 0.302%。
- `limit_pct`：20% 仅 300/301/688/689，ST 不降档（`factors.py:62-82`）。
- `classify_cycle` 全部阈值（`factors.py:151-165`）。
- AQS v2 维度权重与风险封顶（`auction_logic.py:581-590, 716-724`）。
- 回测逐日等权净值算法（`backtest/engine.py:336-350`）。
- 跟踪常量：`MAX_TRACK_DAYS=7`、`VOL_SHRINK=0.65`、`MAX_PULL_PCT=-15`、止损 -5%、盈亏比 2、移动止损 8%/3%（`track/engine.py:33-52`）。
- 凯利上限 0.30、胜率映射 0.30~0.65（`track/support.py:147-155`）。

### 8.3 建议的包划分（Go）
```
internal/strategy/            // 每策略一文件 + 统一 Strategy 接口
  registry.go                 // name/别名 -> Strategy 实现（替代 if/elif）
  factors/                    // limit_pct, classify_cycle, seal_time, pack_meta
  execution/                  // 成交假设与成本
  negative/                   // negative_check
internal/backtest/            // engine + metrics
internal/track/               // engine 状态机, support, migrate
internal/auction/             // capture(IO) 与 logic(纯函数) 分离
internal/review/              // daily_overview, emotion, ladder, sector
internal/picker/              // signals_for_date, build_picks
internal/pickperf/            // run_date, 窗口与 pending 处理
```
建议接口：
```go
type Strategy interface {
    Name() string
    Modes() []string
    Run(from, to string, params map[string]any) ([]Signal, error)
}
type Signal struct {
    Date, Code, Name, Strategy, Mode string
    Price *float64
    Score float64
    Tradeable *bool
    Meta  map[string]any // 序列化时剔除 nil，复刻 pack_meta
}
```
- `auction` 必须**纯逻辑与 IO 分离**（对应 `auction_logic` vs `auction`），逻辑层零 DB/网络，便于单测。
- `classify_cycle`、`negative_check`、`execution` 放在被多模块依赖的底层包，避免 `strategy ↔ review` 循环依赖（原项目用延迟导入规避，`money_flow.py:89-90`）。

### 8.3.1 数据访问
每策略不直接依赖 Echo；Repository 接口注入。原项目每策略大量直接调用 `store.get_pool` / `get_kline_series_many`，Go 端应抽出：

```go
type MarketRepo interface {
    Pool(kind PoolKind, from, to string) ([]PoolRow, error)
    Snapshot(date string) ([]SnapshotRow, error)
    KlineSeries(codes []string, from, to string, cols []string) (map[string][]Bar, error)
    TradingDates() ([]string, error)
    MarketAmount(from, to string) (map[string]MarketAmount, error)
}
```

这样策略成为纯计算函数，可用内存 fake 做黄金样本对比。

### 8.4 测试策略
1. **黄金样本对拍（最高优先）**：对同一批交易日分别跑 Python 与 Go，逐信号比对 `(date, code, mode, score)` 与 `meta_json` 关键字段。覆盖每个策略、回测 trades、AQS 评分。
2. **纯函数单测**：`factors`、`execution`、`auction_logic`（AQS、`_band`、`filter_kept`、`price_features`、`validation_summary`）、`track/support`（支撑位、凯利）。
3. **状态机测试**：track 的 watching→pulling_back→ready→entered→exited/expired 全路径及边界（一字板坍缩、断板反包只认最新一根）。
4. **数值快照**：成本常量、`classify_cycle` 阈值、AQS 权重做成表驱动用例，防止「优化时改了常数」。
5. **边界/脏数据**：NaN/inf、None 字段、停牌缺日线、`consecutive` 为空、非沪深代码。
6. **并发/竞态**：`go test -race`，尤其是批量日线加载与跟踪刷新。
7. **对拍工具**：建议导出 Python 端固定输入的 JSON fixture，Go 测试直接读，避免每次连库。

### 8.5 待确认
- 玄学历法（干支/建除/节气/月相）在 Go 端的数据来源与等价实现。
- `store` 各查询的确切 SQL 与排序（影响 `top_n` 切分边界，如 `limit_up_pullback.py:110-114` 记录的插入顺序问题）。
- `market_snapshot` 快照中 `name`/`industry` 的填充时机与完整性。
