# 05 · 同花顺两端点的替代方案评估

> 对象：`/api/live/ths/changes`、`/api/live/ths/popularity`
> 背景：它们依赖 `thsdk` 原生库（`hq.so`，glibc），Go 无法直接加载。
> 结论基于原代码与 `injoyai/tdx` v1.0.0 源码核对。

## 1. 原端点的契约

### `/api/live/ths/changes`（`thsdsource.py:359-382`）

```json
{ "source": "ths", "total": 123,
  "items": [ { "time": "09:35", "published_at": "2026-01-05 09:35:00",
               "title": "...", "main_title": "...", "type": "...",
               "codes": [{"code": "600000", "name": "浦发银行"}],
               "news_title": "..." } ] }
```

数据来自 `list_market_change_events`：同花顺人工/算法整理的**盘面事件流**
（龙虎榜、大单、板块异动），带标题、类型与关联证券列表。

### `/api/live/ths/popularity`（`thsdsource.py:385-408`）

```json
{ "source": "ths", "total": 100,
  "items": [ { "rank": 1, "rank_change": 3, "code": "600000", "name": "浦发银行" } ] }
```

数据来自 `rank_securities_by_popularity`：同花顺个股人气榜。

## 2. `injoyai/tdx` 能提供什么

核对 v1.0.0 的 `Client` 方法与协议模型：

| 需求 | tdx 能力 | 结论 |
|---|---|---|
| 盘面事件流（标题/类型/关联证券） | 无对应接口。`GetTdxStat` / `GetTdxStat2` 读取通达信统计文件，是按个股的统计值，不是全市场事件流；`GetHistoryTrade` 是逐笔成交，不含人工整理的事件语义 | **不可替代** |
| 个股人气榜 | 无 popularity / hot 相关接口 | **不可替代** |
| 行情与成交明细（作为自建指标的原料） | `GetQuote`、`GetMinute`、`GetTrade`、`GetKline*` 等 | 可作**自建近似**的原料，但需要重新定义算法 |

结论：tdx 不能直接替代这两个端点。

## 3. 可选 Go 方案

### 3.1 `/ths/popularity` → 东方财富人气榜（推荐）

- 东财 `emappdata.eastmoney.com/stockrank/getAllCurrentList`（POST）返回
  `data[{sc, rk, rc, hisRc}]`。
- 映射：`code = sc[-6:]`、`rank = rk`、`rank_change = rc or hisRc`；
  `name` 用本地 `stock_list` 补全（与原实现一致）。
- 我们已在 `hotrank.DFCF` 中实现过同一接口，可直接复用。
- **差异**：来源从同花顺变为东财，排名口径不同；响应中的 `source` 应标为
  `"dfcf"`，前端需按来源展示。
- 成本：低。风险：低（接口非官方，需解析测试）。

### 3.2 `/ths/changes` → 东财盘口异动（降级近似）

- 我们已迁移 `/api/live/changes`（东财 `getAllStockChanges`），返回
  `{code, name, time, pct, times}` 与类型名。
- 可组装成同花顺的形状：
  - `title` / `main_title` = 类型名（如「火箭发射」）；
  - `type` = 类型名；
  - `codes` = `[{code, name}]`；
  - `news_title` = 空；
  - `published_at` = 当日 + `time`（仅时分秒，无原始秒级时间）。
- **差异**：丢失新闻标题、关联多只证券、同花顺的事件分类；时间精度较低。
  这是「形状兼容、语义降级」，不是等价迁移。
- 成本：低。风险：中（用户可能把降级数据误当同花顺数据）。

### 3.3 保留 503

- 明确返回 `503 {"code":503,"message":"同花顺数据源在 Go 版不可用"}`。
- 前端已有 503 分支（原路由在上游不可用时也返回 503）。
- 成本：零。风险：功能缺失，但不误导。

### 3.4 旁挂 Python thsdk 进程

- 保留一个小 Python sidecar，Go 通过 HTTP 调用，取得**完全一致**的数据。
- 成本：高（仍需 Python 运行时、glibc 镜像、进程管理）。
- 与「尽可能用 Go 重构」的目标冲突，只在数据必须完全一致时考虑。

## 4. 建议

| 端点 | 建议 | 理由 |
|---|---|---|
| `/ths/popularity` | 用东财人气榜替代，`source` 明确标为 `dfcf` | 结构几乎同构，且已有实现 |
| `/ths/changes` | 先保留 503，或提供**独立路径** `/api/live/changes-events` 的降级视图 | 东财数据语义差异大，放回 `/ths/*` 会误导 |
| 长期 | 若必须完全一致，再评估 Python sidecar | 成本最高 |

需要产品确认：是否可以接受「来源改为东财、`source` 字段变化」。
