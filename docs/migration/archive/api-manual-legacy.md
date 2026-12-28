# 历史资料：手工 API 清单（已归档）

> 状态：**历史快照，不再维护**。该文件由早期从 Python 项目迁移时的手工清单整理而来，
> 不包含 wencai、auction、复权因子等后续新增接口，也可能保留已停用/调整的端点。
> 当前权威 API 契约是 [`docs/api/openapi.yaml`](../../api/openapi.yaml)，接口索引见
> [`docs/api/api-inventory.md`](../../api/api-inventory.md)，响应规范见
> [`docs/api/response-standard.md`](../../api/response-standard.md)。
> 归档日期：2026-12-28（原文保留如下，不做内容修订）。

---

# 日盈一个点 API 文档

> Base URL（本地）：`http://127.0.0.1:8080`（Go 后端 Echo）/ `http://localhost:5173`（Vite 代理 `/api`）
> Base URL（Docker）：`http://localhost:9988`（宿主 9988 → 容器内 Go 服务 8080）
> Swagger UI：`/api/docs`　OpenAPI JSON：`/api/openapi.json`
> 路由权威清单以 `backend/internal/transport/http/handlers/*/routes.go` 为准，本文档与之保持一致。
> （`/api/docs`、`/api/openapi.json` 这两个自动文档路由不出现在 schema 里，故不计入操作数）

---

## 通用规范

### 响应信封

所有接口统一返回：

```json
{
  "code": 0,
  "message": "ok",
  "data": <payload>
}
```

| 字段 | 类型 | 说明 |
|------|------|------|
| `code` | int | `0` = 成功，其他 = 错误码（同 HTTP 状态码） |
| `message` | string | 可读消息，错误时为具体原因 |
| `data` | any | 业务数据，分页列表时为 `{ items, pagination }` |

### 分页格式

列表接口统一返回 `data` 结构：

```json
{
  "items": [...],
  "pagination": {
    "page": 1,
    "page_size": 10,
    "total": 100,
    "pages": 10
  }
}
```

### 认证

浏览器使用 `POST /api/auth/login` 登录：服务端把会话 token 写入 `HttpOnly`、`SameSite=Lax` 的 `ffs_session` Cookie（HTTPS/代理头或 `cookie_secure` 时加 `Secure`），前端不再在 `localStorage` 存储 token；登录响应 JSON 不包含 token。携带 Cookie 的写请求必须带同源 `Origin`/`Referer`（跨站会被 `403` 拒绝）。

API 客户端仍可使用请求头：

```
Authorization: Bearer <token>
```

服务端兼容从 `Authorization` 头读取 token（优先于 Cookie）；该方式不依赖 Cookie，因此不受 CSRF 写请求校验限制。

**权限口径**（与 Go 版 `NewRouter` 的全站 `RequireUser` 中间件 + 各 `routes.go` 的 `RequirePermission` 一致）：

全站默认**需要登录**：只有下列路径匿名可访问，其余所有 `/api/*` 未带有效 token 一律 `401`。

| 匿名可访问 | 路径 |
|-----------|------|
| 探活 | `/api/health`、`/api/ready` |
| 文档 | `/api/docs`、`/api/openapi.json` |
| 登录流程 | `/api/auth/login`、`/api/auth/logout`、`/api/auth/me` |

登录后（任意角色）即可读的模块：`review`、`fundflow`（读接口）、`indices`、`hot-rank`（读接口）、`live`、`xuanxue`、`sentiment`、日历、`stock` 日 K、`crypto`、`us-market`。

需要额外权限点的模块：

| 权限点 | 路径 |
|--------|------|
| `user:manage`（仅超级管理员） | `/api/users*`、`/api/data/backup*` |
| `pick:run` | `/api/strategies`、`/api/pick*`、`/api/pick-perf*`、`/api/backtest*` |
| `data:read` / `data:write` | `/api/data`（读 / 写）、`/api/auction`（读 / 采集）、`/api/track*`、`/api/admin/backfill*` |
| `game:play` | `/api/game*` |
| `portfolio:write` | `/api/portfolio*` |
| 自选观察 | `/api/watchlist*`、`/api/zengzt/pool`、`/api/cb-volume/pool` |
| `reports:read` | `/api/reports*` |

> 未登录访问受限接口返回 `401`，已登录但缺权限点返回 `403`。

### 错误处理

错误时 HTTP 状态码 `>= 400`，响应体：

```json
{ "code": 400, "message": "错误描述", "data": null }
```

### 缓存

服务端对热点查询做 Redis 缓存（Go 版缓存层，Redis 不可用时自动降级为直接查库），带 TTL；写操作会按前缀失效。完整 TTL 表以 `AGENTS.md`「Redis 缓存」为准（随代码同步），这里只列自选观察相关项：

| 接口 | TTL |
|------|-----|
| `/api/watchlist/quote` | 5s |
| `/api/zengzt/pool` | 5min |
| `/api/cb-volume/pool` | 5min |
| `/api/auction/snapshot` | 60s |
| `/api/auction/dates` | 5min |
| `/api/us-market/snapshot` | 15s |
| `/api/crypto/snapshot` | 15s |

美股/数字另有 `usmarket:last_good` / `crypto:last_good`（TTL 7d）兜底：源抓空时回退上次成功快照并标 `stale`，前端提示数据截至时间。

---

## 接口列表

### 1. 认证

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `POST` | `/api/auth/login` | 匿名 | 登录，返回 token 与权限点 |
| `GET` | `/api/auth/me` | 匿名 | 获取当前主体（游客返回 guest） |

<details>
<summary>POST /api/auth/login</summary>

**Request Body:**
```json
{ "email": "string", "password": "string" }
```

**Response `data`:**
```json
{ "token": "abc123...", "role": "admin", "email": "admin@admin.com" }
```

**Errors:** `401` 邮箱或密码错误
</details>

<details>
<summary>GET /api/auth/me</summary>

**Response `data`:**
```json
{ "role": "admin|guest", "email": "admin@admin.com|null" }
```
</details>

---

### 2. 复盘

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/review/dates` | 登录 | 获取所有交易日 |
| `GET` | `/api/review/overview` | 登录 | 每日市场概览 |
| `GET` | `/api/review/emotion` | 登录 | 情绪时间序列 |
| `GET` | `/api/review/ladder` | 登录 | 连板阶梯 |
| `GET` | `/api/review/sector` | 登录 | 板块热度 |

<details>
<summary>GET /api/review/overview</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `date` | string | 最新交易日 | YYYYMMDD |

**Response `data`:** `{ date, zt_count, dt_count, seal_rate, ... }`
</details>

<details>
<summary>GET /api/review/emotion</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `start` | string | 45 天前 | YYYYMMDD |
| `end` | string | 最新交易日 | YYYYMMDD |

**Response `data`:** `{ series: [{ date, zt, dt, seal_rate, ... }] }`
</details>

<details>
<summary>GET /api/review/sector</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `date` | string | — | 单日查询 YYYYMMDD |
| `start` | string | 最近 5 日 | 区间起点 |
| `end` | string | 最新 | 区间终点 |

> `date` 和 `start/end` 二选一。
</details>

---

### 3. 选股策略

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/strategies` | 管理员 | 获取策略列表 |
| `POST` | `/api/pick` | 管理员 | 选股（异步，返回 `task_id`） |
| `GET` | `/api/pick/task/{tid}` | 管理员 | 查询选股任务进度 |
| `POST` | `/api/backtest` | 管理员 | 策略回测（异步，返回 `task_id`） |
| `GET` | `/api/backtest/task/{tid}` | 管理员 | 查询回测任务进度 |
| `GET` | `/api/backtest/runs` | 管理员 | 回测运行记录 |
| `GET` | `/api/pick-perf/summary` | 管理员 | 选股次日收益分策略汇总（4 种买卖组合） |
| `GET` | `/api/pick-perf/rows` | 管理员 | 选股次日收益明细 |
| `POST` | `/api/pick-perf/run` | 管理员 | 手动触发滚动补算（异步，返回 `task_id`） |
| `GET` | `/api/pick-perf/task/{tid}` | 管理员 | 查询补算任务进度 |
| `GET` | `/api/pick-perf/signals` | 管理员 | 读 15:25 自动跑批快照，还原当日选股（不重跑策略） |
| `GET` | `/api/pick-perf/reconcile` | 管理员 | 手动兜底孤儿 pending（不重跑策略，只回填收益） |
| `GET` | `/api/stock/{code}/kline` | 登录 | 股票日线 |

#### 策略选股次日收益（T+1 口径）

信号日 `T` 收盘后跑策略出信号 → `T+1` 买入 → `T+2` 卖出（A 股 T+1 制度），共 4 种买卖组合：

| 字段 | 含义 |
|------|------|
| `r_oo` | 竞价买（T+1 开盘）→ 竞价卖（T+2 开盘） |
| `r_oc` | 竞价买（T+1 开盘）→ 尾盘卖（T+2 收盘） |
| `r_co` | 尾盘买（T+1 收盘）→ 竞价卖（T+2 开盘） |
| `r_cc` | 尾盘买（T+1 收盘）→ 尾盘卖（T+2 收盘） |

- 收益为**毛收益**（不计佣金/印花税/滑点）。
- `tradeable=0` 为『回避』类信号（不可买入），汇总默认排除，`include_avoid=true` 才计入。
- `status`：`pending`=尚未到卖出日 / `done`=已结算。
- 数据来源：每日 15:25 日更完成后自动滚动重算最近 12 个交易日；已有快照的日子只回填收益，不重跑策略。

<details>
<summary>GET /api/pick-perf/summary</summary>

**Query:** `start` `end`（信号日区间，`YYYYMMDD`）· `include_avoid`（默认 `false`）

`total_rows` 是**该策略在区间内的信号条数**（已结算、非回避），与各组合的 `n` 同源；
未出现在区间内的策略也会补一条全 0 记录，避免「当天无信号」与「策略没配」混淆。

```json
{
  "code": 0, "message": "ok",
  "data": {
    "start": "20260901", "end": "20260924", "include_avoid": false,
    "strategies": [{
      "strategy": "stock-skill", "total_rows": 96,
      "r_oo": { "n": 96, "avg": 1.234, "win_rate": 52.1, "best": 21.0, "worst": -10.5 },
      "r_oc": { "n": 96, "avg": 1.801, "win_rate": 55.2, "best": 20.0, "worst": -9.8 },
      "r_co": { "n": 96, "avg": 0.977, "win_rate": 49.0, "best": 18.4, "worst": -10.1 },
      "r_cc": { "n": 96, "avg": 1.544, "win_rate": 51.0, "best": 20.0, "worst": -9.5 },
      "combo_labels": {
        "r_oo": "竞价买→竞价卖", "r_oc": "竞价买→尾盘卖",
        "r_co": "尾盘买→竞价卖", "r_cc": "尾盘买→尾盘卖"
      }
    }],
    "dates": ["20260901", "20260902"],
    "counts": { "rows": 96, "done": 90, "pending": 6 }
  }
}
```

0 样本策略也会返回（`n=0`），用于区分「当天无信号」与「未配置」。

`counts` 是**区间级**计数（同样受 `include_avoid` 影响），供页头展示总条数/待结算；
明细是分页的，别用当前页条数代替它。
</details>

<details>
<summary>GET /api/pick-perf/rows</summary>

**Query:** `start` `end` `strategy` `signal_date` `include_avoid`（默认 `true`，明细看全貌）`page`（默认 1）`page_size`（默认 200，上限 200）

前端「收益明细」默认按 **15 条/页** 请求（可选 15/30/50/100），页头总数取 `summary.counts`。

```json
{
  "code": 0, "message": "ok",
  "data": {
    "items": [{
      "signal_date": "20260917", "strategy": "stock-skill", "code": "688137", "name": "近岸蛋白",
      "mode": "弱转强", "score": 88.0, "tradeable": 1, "cycle": "发酵",
      "buy_date": "20260918", "sell_date": "20260921",
      "open_1": 100.86, "close_1": 99.03, "open_2": 103.98, "close_2": 118.84,
      "r_oo": 3.1, "r_oc": 20.0, "r_co": 19.99, "r_cc": 20.0, "status": "done"
    }],
    "pagination": { "page": 1, "page_size": 200, "total": 1, "pages": 1 }
  }
}
```
</details>

<details>
<summary>GET /api/pick-perf/signals</summary>

**Query:** `date`（必填）`strategy`（必填）`buy_timing`（默认 `auction`）`include_avoid`（默认 `true`）

读 15:25 自动跑批写下的快照来还原当日选股：**不重跑策略**，故与事后统计严格同源。
返回体在 `PickResult`（`/api/pick` 那套字段）基础上多两个字段：

- `source`：`snapshot` = 有快照；`none` = 当天没跑过（前端据此回落到手动「运行策略」）
- `snapshot_at`：快照写入时间
- `ran_strategies`：当天已跑批的策略列表

```json
{
  "code": 0, "message": "ok",
  "data": {
    "date": "20260924", "strategy": "stock-skill", "source": "snapshot",
    "snapshot_at": "2026-09-24T15:31:12", "cycle": "主升", "count": 28,
    "empty_reason": "", "ran_strategies": ["stock-skill", "trend-resonance"],
    "picks": [{ "code": "000560", "name": "我爱我家", "mode": "弱转强(烂板涨停)", "score": 100.0 }]
  }
}
```

策略当天 0 信号也会留痕，此时 `count=0` 且 `empty_reason` 给出空仓原因（如龙空龙的退潮强制空仓），
这与 `source=none`（还没跑）是两回事。
</details>

<details>
<summary>POST /api/pick-perf/run</summary>

**Query:** `days`（默认 12，1~60）· `end`（默认最新交易日）· `force`（默认 `false`；`true` 时忽略存量快照重跑全部策略）

返回 `task_id`，用 `GET /api/pick-perf/task/{tid}` 轮询。
</details>

<details>
<summary>GET /api/pick-perf/reconcile</summary>

手动触发**孤儿 pending 兜底**：不重跑策略，只按已入库的日线给够条件的 pending 行回填收益。
供「数据异常时重算」用；日更任务每天也会自动跑一次，故正常无需手工调。

**Query Parameters:**
| 参数 | 类型 | 必填 | 默认 | 说明 |
|------|------|------|------|------|
| `max_age` | int | 否 | `5` | 扫描 `signal_date < 今天减 max_age 个**自然日**` 的孤儿 pending；`0~365` |

两个易踩的点：

- **是自然日，不是交易日**（`timedelta(days=max_age)`）。默认 5 用来跨过 T+2 结算
  与周末/长假；调到 0 会把刚出的信号也扫进来。
- **在等未来 T+2 的行会被 SQL 层排除**（`pending_reason <> 'awaiting_date'`）。
  那些不是缺陷，天天重扫只是白跑策略——所以本接口只处理两种「永久黑洞」：
  `calendar_gap`（交易日推不出 T+1/T+2）与 `no_kline`（日线始终取不到）。
  前者由 `run_date` 就地补日期，后者保持 pending 下轮再试。

**Response `data`:**
```json
{
  "ok": true,
  "dates": ["20260910", "20260911"],
  "detail": [{ "date": "20260910", "n": 12 }],
  "pending": { "awaiting_date": 276, "no_kline": 1, "suspended": 2 }
}
```

- `dates`：本次实际重算的孤儿信号日列表。
- `detail`：逐日结果；某日抛异常时该项为 `{ "date": ..., "error": "..." }`，
  异常被 `log.exception` 记下并**继续处理其余日期**，不整体中断。
- `pending`：**非 done 行**按原因的构成。注意它的 key 是**动态的**——
  直接来自库里 `pending_reason` 列出现过的取值（`store.pending_pick_perf_reason_counts()`
  按 `status != 'done'` 分组，`reason` 为空则归到 `unknown`），不是固定枚举。
  当前实际取值：

  | reason | status | 含义 |
  |--------|--------|------|
  | `awaiting_date` | `pending` | 在等未来的 T+2，**正常等待**，不算缺陷 |
  | `no_kline` | `pending` | 日线始终取不到，本接口下轮再试 |
  | `suspended` | `skipped` | 停牌无成交，不可交易，不计入统计 |
  | `calendar_gap` | `pending` | 交易日推不出 T+1/T+2（已按 `trade_calendar` 解析，一般不再出现） |

与 `POST /api/pick-perf/run` 的分工：那个是**重跑策略**（滚动补算，`force` 可忽略快照），
这个**只回填收益**、复用已有信号行，所以单日约 0.7s，适合反复调。
</details>

<details>
<summary>POST /api/backtest</summary>

**Request Body:**
```json
{
  "strategy": "limit-up-pullback",
  "start": "20260101",
  "end": "20260924",
  "params": {},
  "buy_rule": "confirm",
  "hold_days": 1
}
```

**Response `data`** 包含 `trades`、`metrics`（含 `cum_curve`）、`skipped`。
</details>

<details>
<summary>GET /api/stock/{code}/kline</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `start` | string | 400 天前 | YYYYMMDD |
| `end` | string | 今天 | YYYYMMDD |

登录后可读：**具备 `data:write` 权限点**的账号（管理员）请求时，本地库缺数（或未到 `end`）会触发按需抓取并缓存；**普通登录用户**只读本地库，缺数时返回空 `kline` 与 `error` 说明，不触发服务端抓取（避免读请求放大成对外抓取）。
</details>

---

### 4. 数据管理

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/data/status` | 管理员 | 数据状态概览（含数据库占用） |
| `GET` | `/api/data/health` | 管理员 | 数据新鲜度/覆盖度体检 |
| `POST` | `/api/data/today` | 管理员 | 自动抓取今日数据 |
| `POST` | `/api/data/fetch` | 管理员 | 异步抓取区间数据 |
| `GET` | `/api/data/fetch/job/{job_id}` | 管理员 | 查询抓取进度 |
| `POST` | `/api/data/fetch/job/{job_id}/cancel` | 管理员 | 取消抓取任务 |
| `GET` | `/api/data/pool` | 管理员 | 涨跌停池查询 |
| `POST` | `/api/data/kline/backfill` | 管理员 | 全量日K补全 |

<details>
<summary>GET /api/data/status</summary>

**Response `data`:**
```json
{
  "pool_dates": ["20260922", "20260923"],
  "kline_dates": ["20260901", "20260902"],
  "kline_count": 7720,
  "kline_codes": 4636,
  "db_size": {
    "dialect": "sqlite",
    "source": "exact",
    "bytes": 100564992,
    "file": "stock.db"
  }
}
```

`db_size` 为数据库占用大小（字节），后端缓存 30s，三种方言各用其官方口径，不做推算：

- `dialect=sqlite`：直接读库文件大小（连带未 checkpoint 的 `-wal`/`-shm`），`source=exact`，附 `file` 库文件名
- `dialect=mysql`：`INFORMATION_SCHEMA.TABLES` 的 `SUM(data_length + index_length)`（InnoDB 下 `DATA_LENGTH` 即聚簇索引字节、`INDEX_LENGTH` 为非聚簇索引），`source=exact`
- `dialect=postgresql`：`pg_database_size(current_database())`（含所有 fork 与索引，调用方只需默认具备的 CONNECT 权限），`source=exact`
- 服务端拒绝或函数不可用时返回 `source=unavailable`、`bytes=null` 与 `error`，前端显示「—」，不用估算值顶替
</details>

<details>
<summary>GET /api/data/health</summary>

数据新鲜度/覆盖度体检。**滞后按交易日算**（走 `trade_calendar`），不按自然日——
周末与法定节假日天然滞后 1~3 天，按自然日会天天误报，检查就没人看了。
日线按年覆盖走 `db.kline_stats()` 缓存（写入即失效），不裸扫 700 万行。
日更任务（`scheduler._job()`）末尾会自动记一次。

**Response `data`:**
```json
{
  "checked_at": "2026-09-27T18:20:56+08:00",
  "ref_trading_day": "20260924",
  "tables": [
    { "table": "daily_kline", "latest": "20260924", "lag_trading_days": 0, "stale": false }
  ],
  "stale_tables": [],
  "kline": {
    "dates": 7720, "codes": 4640, "latest": "20260924", "lag_trading_days": 0,
    "by_year": [{ "year": "1994", "dates": 251, "codes": 3 }],
    "empty_years": ["2016"]
  },
  "calendar": { "has_today": true, "is_today_trading": false, "pool_latest": "20260924" },
  "stock_list": { "total": 5222, "688": 617, "non_sh_sz": 0 },
  "pick_perf": {
    "done": 2262, "awaiting_date": 276, "no_kline": 1, "suspended": 2,
    "cost_backfill_pending": 0, "cost_backfill_done": 2262,
    "cost_backfill_total": 2541, "untradable_flag_missing": 0
  }
}
```

判读要点：

- `tables` / `stale_tables`：8 张关键表逐张的 `MAX(date)` 新鲜度，滞后以**交易日**计。
- `cost_backfill_pending` 正常恒为 0；>0 说明旧库升级后没回填成本后净收益。
  其 WHERE 为 `status='done' AND n_oo IS NULL AND COALESCE(untradable,0)=0`——
  三个条件缺一不可：少第一个会把「还没到 T+2 的正常等待」（`awaiting_date`）算进去，
  少第三个会把**按设计净收益为 NULL 的封死票**算进去，指标会被永久顶住不归零。
- `awaiting_date` / `no_kline` / `suspended` 是**非 done 行**按原因的计数（key 随库中
  `pending_reason` 实际取值动态生成，非固定枚举）：
  `awaiting_date`=在等未来 T+2（**正常，不是缺陷**）、`no_kline`=日线取不到、
  `suspended`=停牌跳过（`status=skipped`，不可交易故不计入统计）。
- `untradable_flag_missing` 正常恒为 0；>0 说明该列刚被迁移加进来。
- `kline.empty_years` 报出 `daily_kline` 的年份空洞（当前已知 **2016 年为 0 只**）：
  近 12 日策略统计不受影响，但**全历史回测/统计前必须先补拉或明确排除**。
- `stock_list.non_sh_sz` 恒为 0 —— 本项目只支持沪深 A 股，非沪深标的会进股票池
  但没有可用日线源，只会产生永远结算不了的 pending。
- 补救只需跑一次不带 `force` 的 `POST /api/pick-perf/run`（复用存量行、不重跑策略）。
</details>

<details>
<summary>GET /api/data/pool</summary>

**Query Parameters:**
| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `kind` | string | 是 | `limit_up` / `break` / `limit_down` |
| `start` | string | 否 | YYYYMMDD |
| `end` | string | 否 | YYYYMMDD |
</details>

<details>
<summary>POST /api/data/kline/backfill</summary>

**Request Body:**
```json
{ "start": "20200101", "end": "20260921" }
```
启动异步任务，遍历全部股票仓库逐只补全日K线（已有覆盖则跳过）。通过 `GET /api/data/fetch/job/{job_id}` 轮询进度（字段 `done`/`total`/`fetched`/`cached`/`failed_count`）。

> 按年回补请用下一节的 `/api/admin/backfill`（支持「先检测未补全年份再依次补」），本接口为旧的全量区间任务，页面已不再调用。
</details>

---

### 4.1 K线按年回补

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/admin/backfill` | 管理员 | 开关/进度/待补年份/各年覆盖度 |
| `POST` | `/api/admin/backfill` | 管理员 | 开启（`auto`）或停止回补 |
| `POST` | `/api/admin/backfill/delete` | 管理员 | 删除某年全部日K并清除其完成标记 |

<details>
<summary>POST /api/admin/backfill</summary>

**Request Body:**
```json
{ "action": "start", "auto": true, "force": false }
```

| 字段 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `action` | string | `start` | `start` / `stop` |
| `auto` | bool | `false` | `true` = 忽略年份参数，先检测 `2008~今年` 内哪些年份没补全，再把待补年份按正序依次补完 |
| `year_from` | int | `2008` | `auto=false` 时的起始年（与后端 `backfill.BF_YEAR_FROM` 一致） |
| `year_to` | int/null | 今年 | `auto=false` 时的结束年 |
| `force` | bool | `false` | 已完成标记的年份也重拉一遍 |

**行为要点**
- 「完成」判定只认 `fetch:backfill:<year>` 标记（走完整股票池后写入），**刻意不用覆盖度**：停牌股天然少于交易日数、新股天然没有早年数据，阈值误判成「已补全」会静默留下数据空洞
- `auto=true` 且全部年份都已补全 → **不开开关**，直接返回提示，不空跑一轮
- `auto=false` 且该年已有完成标记且未勾 `force` → 拒绝启动，提示勾选「强制重拉」
- 开关存 meta `history_backfill`，由 `scheduler.py` 的常驻线程每 5s 轮询执行；每只股票只拉已有末日之后的增量段，中断后重跑幂等

**Response `data`:** `{ on, pending: [2016, 2017], message }`
</details>

<details>
<summary>GET /api/admin/backfill</summary>

**Response `data`:**
```json
{
  "on": true,
  "force": false,
  "range": { "from": 2008, "to": 2026 },
  "running": { "on": true, "year": 2015, "done": 424, "total": 4947, "code": "001213", "cancelled": false },
  "pending": [2015, 2016],
  "pending_count": 2,
  "coverage": [
    { "year": 2015, "trading_days": 244, "present": 447, "covered": 121, "total_codes": 4947, "done": false }
  ]
}
```

> `pending` 为**实时检测**结果（非开关写入的快照），避免回补早就开着时界面误报「全部已补全」。`coverage` 聚合较重，缓存 5 分钟。
</details>

<details>
<summary>POST /api/admin/backfill/delete</summary>

**Request Body:** `{ "year": 2016, "confirm": true }`

删除该年全部 `daily_kline` 并把完成标记置空（之后可重新按年补全）。该年正在补全中会拒绝。
</details>

---

### 5. 资金流向

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/ff/dates` | 登录 | 板块资金日期列表 |
| `GET` | `/api/ff/board` | 登录 | 板块资金排行 |
| `GET` | `/api/ff/history` | 登录 | 板块资金历史 |
| `GET` | `/api/ff/realtime-flow` | 登录 | 实时资金流（个股主力净流入） |
| `POST` | `/api/ff/fetch` | 管理员 | 抓取最新板块资金 |
| `POST` | `/api/ff/import` | 管理员 | 导入历史资金数据 |

<details>
<summary>GET /api/ff/board</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `date` | string | 最新 | YYYYMMDD |
| `biz` | string | `industry` | `industry` / `concept` |
| `win` | int | `1` | 窗口期（天）1–120 |
</details>

<details>
<summary>GET /api/ff/realtime-flow</summary>

无查询参数。**上游不可用时自动回退到上次成功的缓存**（`stale` 标记），不会长时间挂起。

抓取链的韧性由 `config.toml` `[network]` 控制（也可用环境变量覆盖）：

| 参数 | 默认 | 环境变量 | 作用 |
|------|------|----------|------|
| `ff_budget` | `25` | `STOCK_FF_BUDGET` | 单次抓取总预算（秒）。东财预算 60%、财联社 25%，硬时限内不返回就放弃 |
| `ff_breaker_fails` | `3` | `STOCK_FF_BREAKER_FAILS` | 连续失败多少次后打开熔断 |
| `ff_breaker_cooldown` | `300` | `STOCK_FF_BREAKER_COOLDOWN` | 熔断冷却秒数，期满允许一次半开探测 |

> 东财被风控时**返回空列表而非报错**，空响应同样计为失败，否则熔断永不触发。
> 熔断只闸东财源，期间仍走财联社降级；两者都失败时 `POST /api/ff/fetch` 返回 `status: "empty"` 并附 `breaker` / `inflight` 状态。
</details>

---

### 6. 涨停跟踪

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/track/pool` | 管理员 | 跟踪池列表 |
| `GET` | `/api/track/pool/{tid}` | 管理员 | 跟踪详情 + 每日数据 |
| `POST` | `/api/track/refresh` | 管理员 | 刷新所有跟踪 |
| `POST` | `/api/track/add` | 管理员 | 手动添加跟踪 |
| `DELETE` | `/api/track/pool/{tid}` | 管理员 | 删除跟踪 |
| `POST` | `/api/track/pool/{tid}/confirm` | 管理员 | 确认入场 |
| `POST` | `/api/track/pool/{tid}/exit` | 管理员 | 手动退出 |
| `GET` | `/api/track/ready` | 管理员 | 就绪列表 |
| `GET` | `/api/track/summary` | 管理员 | 跟踪统计 |
| `POST` | `/api/track/pool-from/{date}` | 管理员 | 从指定日涨停池导入 |
| `GET` | `/api/track/backtest-stats` | 管理员 | 回测统计 |
| `GET` | `/api/track/task/{tid}` | 管理员 | 查询刷新任务进度 |
| `DELETE` | `/api/track/pool` | 管理员 | 批量删除（body 传 `tids`） |

<details>
<summary>GET /api/track/pool</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `status` | string | — | `watching` / `pulling_back` / `ready` / `entered` / `exited` / `expired` |
| `min_days` | int | — | 最小距涨停天数 |
| `max_days` | int | — | 最大距涨停天数 |
| `industry` | string | — | 行业筛选 |
| `sort_by` | string | — | 排序字段 |
| `sort_dir` | string | `desc` | `asc` / `desc` |

**Response `data`:** `{ pool: TrackRow[] }`
</details>

---

### 7. 模拟游戏

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `POST` | `/api/game/new` | 管理员 | 新建训练 |
| `POST` | `/api/game/{sid}/action` | 管理员 | 执行操作（预测/交易/结束） |
| `GET` | `/api/game/{sid}` | 管理员 | 训练详情 |
| `GET` | `/api/game/task/{tid}` | 管理员 | 查询准备任务进度 |
| `GET` | `/api/game/history` | 管理员 | 历史记录（分页） |
| `DELETE` | `/api/game/{sid}` | 管理员 | 删除训练 |

<details>
<summary>POST /api/game/new</summary>

**Request Body:**
```json
{
  "mode": "daily",
  "style": "verdict",
  "code": "600519",
  "blind": true,
  "capital": 100000,
  "days": 120,
  "warm_start": 10
}
```

| 字段 | 说明 | 默认值 |
|------|------|--------|
| `mode` | `daily`（日线）/ `intraday`（分时） | `daily` |
| `style` | `verdict`（纯判断）/ `trade`（模拟交易） | `verdict` |
| `code` | 指定股票，空 = 随机 | 空 |
| `blind` | 双盲模式（隐藏名称与日期） | `true` |
| `capital` | 初始资金 | `100000` |
| `days` | K 线根数 5–500 | `120` |
| `warm_start` | 预热 K 线数 | `10` |

**Response `data`:** `GameState`（含 session、bars、steps、trades、stats）
</details>

<details>
<summary>POST /api/game/{sid}/action</summary>

**纯判断 (style=verdict):**
```json
{ "action": "predict", "predict": "up|down" }
```

**模拟交易 (style=trade):**
```json
{ "action": "trade", "trade": "buy|sell|hold" }
```

**结束:**
```json
{ "action": "finish" }
```

**Response `data`:** 更新后的 `GameState`
</details>

<details>
<summary>GET /api/game/history</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `page` | int | `1` | 页码 |
| `page_size` | int | `10` | 每页数量 1–100 |

**Response `data`:** `{ items: GameHistoryItem[], pagination: {...} }`
</details>

---

### 8. 组合模拟

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `POST` | `/api/portfolio/new` | 管理员 | 创建组合 |
| `GET` | `/api/portfolio/list` | 管理员 | 组合列表（分页） |
| `GET` | `/api/portfolio/search` | 管理员 | 股票/基金搜索 |
| `GET` | `/api/portfolio/{pid}` | 管理员 | 组合详情 |
| `PUT` | `/api/portfolio/{pid}` | 管理员 | 修改组合名称 |
| `POST` | `/api/portfolio/{pid}/trade` | 管理员 | 买入/卖出 |
| `POST` | `/api/portfolio/{pid}/refresh` | 管理员 | 刷新持仓价格 |
| `DELETE` | `/api/portfolio/{pid}` | 管理员 | 删除组合 |

<details>
<summary>GET /api/portfolio/search</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `q` | string | — | 搜索关键词（代码 / 名称 / 拼音） |
| `limit` | int | `12` | 最大返回数 |

**Response `data`:** `{ items: [{ code, name, kind }] }`
</details>

<details>
<summary>POST /api/portfolio/{pid}/trade</summary>

**Request Body:**
```json
{
  "code": "600519",
  "side": "buy",
  "amount": 50000,
  "shares": null,
  "date": null,
  "price": null
}
```

| 字段 | 说明 |
|------|------|
| `code` | 6 位股票/基金代码 |
| `side` | `buy` / `sell` |
| `amount` | 买入金额（与 `shares` 二选一） |
| `shares` | 股/份数（卖出时必填，须为 100 的整数倍） |
| `date` | 成交日 YYYYMMDD，空 = 最新交易日 |
| `price` | 成交价，空 = 当日收盘价 |

> 费率：佣金万 2.5 双向，卖出印花税 0.05%（仅股票，基金免印花税）。

**Response `data`:** `PortfolioDetail`（含 portfolio、positions、trades、nav_curve）
</details>

---

### 9. 复盘日记

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `POST` | `/api/diary` | 管理员 | 保存日记 |
| `GET` | `/api/diary/entry/{date}` | 管理员 | 按日期获取 |
| `GET` | `/api/diary/list` | 管理员 | 日记列表（分页） |
| `DELETE` | `/api/diary/entry/{date}` | 管理员 | 删除日记 |
| `GET` | `/api/diary/moods` | 管理员 | 情绪选项 |
| `GET` | `/api/diary/profit-series` | 管理员 | 盈亏曲线 |
| `POST` | `/api/diary/auto-fill` | 管理员 | 自动填充市场数据 |
| `GET` | `/api/diary/export` | 管理员 | 导出日记 |
| `POST` | `/api/diary/import` | 管理员 | 导入日记 |
| `DELETE` | `/api/diary` | 管理员 | 清空所有日记 |

<details>
<summary>POST /api/diary</summary>

**Request Body:**
```json
{
  "date": "20240920",
  "mood": "calm",
  "rating": 3,
  "market_note": "市场整体震荡",
  "trade_note": "今日无操作",
  "reflect": "需要改进仓位管理",
  "plan": "明日关注回调机会",
  "tags": "观望,仓位管理",
  "profit_pct": 0.5
}
```

| 字段 | 说明 |
|------|------|
| `mood` | `climax`（高潮）/ `ebb`（退潮）/ `ice`（冰点）/ `calm`（平静）/ `warm`（回暖）/ `rally`（主升） |
| `rating` | 1–5 星评级 |
| `tags` | 逗号分隔标签 |
</details>

<details>
<summary>GET /api/diary/list</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `page` | int | `1` | 页码 |
| `page_size` | int | `20` | 每页数量 1–200 |
| `start` | string | — | 起始日期 YYYYMMDD |
| `end` | string | — | 结束日期 YYYYMMDD |
| `mood` | string | — | 情绪筛选 |
| `tag` | string | — | 标签筛选 |
</details>

<details>
<summary>GET /api/diary/export</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `fmt` | string | `json` | `json` / `md` / `txt` |

> 返回文件下载流（非 JSON 信封）。
</details>

---

### 10. 自选观察

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/watchlist` | 管理员 | 自选列表（默认附实时行情与区间涨幅） |
| `POST` | `/api/watchlist` | 管理员 | 添加自选 |
| `DELETE` | `/api/watchlist/{wid}` | 管理员 | 删除自选 |
| `PUT` | `/api/watchlist/{wid}/alerts` | 管理员 | 设置提醒条件（历史遗留，见下方说明） |
| `GET` | `/api/watchlist/quote` | 管理员 | 批量拉取实时行情（缓存 5s） |
| `GET` | `/api/zengzt/pool` | 管理员 | 曾涨停观察池（炸板池 15 交易日滚动分档，缓存 5min） |
| `GET` | `/api/cb-volume/pool` | 管理员 | 可转债放量观察池（15 交易日滚动分档，缓存 5min） |
| `POST` | `/api/cb-volume/backfill` | 管理员 | 手动重扫全市场转债放量日（`force=true` 忽略当日 meta，写后失效缓存） |
| `GET` | `/api/auction/snapshot` | 管理员 | 集合竞价快照（含环比/量比，缓存 60s） |
| `GET` | `/api/auction/dates` | 管理员 | 已有竞价快照的交易日列表（缓存 5min） |
| `POST` | `/api/auction/capture` | 管理员 | 手动采集竞价快照（`force=true` 强制重抓，免费源仅当天 9:25~9:30 有效） |
| `GET` | `/api/us-market/snapshot` | 管理员 | 美股 4 大指数 + 312 只代表股（腾讯源，缓存 15s，不落库） |
| `GET` | `/api/crypto/snapshot` | 管理员 | 市值前 60 加密货币 + 全市场概览（CoinLore，缓存 15s，不落库） |

<details>
<summary>PUT /api/watchlist/{wid}/alerts</summary>

**Request Body**（全部可空，传 `null` 清除该项）：
```json
{ "alert_pct_up": 5.0, "alert_pct_down": 3.0, "alert_price": 1800.0, "alert_price_down": 1500.0, "alert_ma": 20, "alert_ma_dir": "both" }
```

| 字段 | 说明 |
|------|------|
| `alert_pct_up` | 涨幅 ≥ 该值（%）提醒 |
| `alert_pct_down` | 跌幅 ≤ -该值（%）提醒，**存正数** |
| `alert_price` | 现价 ≥ 该值 |
| `alert_price_down` | 现价 ≤ 该值 |
| `alert_ma` | 均线周期 5/10/20/60 |
| `alert_ma_dir` | `up` 上穿 / `down` 下穿 / `both` 双向（默认） |

> 实时行情走腾讯 `qt.gtimg.cn`（字段 [31] 涨跌额、[32] 涨跌幅）。
> **`PUT /{wid}/alerts` 是历史遗留**：`alert_*` 列保留但不再被读写，接口只为兼容旧调用方存在。
> 现行 13 类预警的规则、触发记录与开关全部存浏览器 `localStorage`，判定在 `localAlerts.ts`（页面打开时每 6s，后台标签页会被浏览器降频）；详见 `AGENTS.md`。
</details>

<details>
<summary>GET /api/auction/snapshot</summary>

**Query Parameters:**
| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `date` | string | 最近快照日 | `YYYYMMDD` |
| `sort` | string | `gap_pct` | 排序字段，后端仅兼容旧调用方 |
| `limit` | int | `300` | 最大 `6000`；前端固定传 `6000` 后本地排序/筛选，点表头 0 请求 |
| `order` | string | `desc` | `desc` / `asc` |

**Response `data`:** `{ date, quality, ts_min, ts_max, prev_date, avg5_dates, captured_at, items, total, source, stats }`（`items` 含环比 `gap_pct` 与过去 5 日均量对比）。

`items` 里与 AQS 相关的字段：`amount_mv_pct`（竞价额 ÷ 流通市值 %）、`amount_ffmv_pct`（竞价额 ÷ **自由流通市值** %，自由流通股本取自东财 F10 `FREELIQCI_SHARES` × 竞价价，缺股本时为 `null`）、`aqs_score`（0~100 集合竞价质量评分）、`aqs_max`（本次实际计入的权重基数，缺维度时 < 100，前端按 `aqs_score/aqs_max` 归一化展示）。评分规则见 `docs/早盘集合竞价评分设计.md`。

> 9:26 落库后 `capture` 会主动失效本接口缓存，不必等 60s 过期。
</details>

<details>
<summary>GET /api/zengzt/pool</summary>

**Response `data`:** `{ items, slots, as_of, trading_days }`。交易日差以 `trade_calendar` 为准，`as_of` 是观察窗内最新交易日（周末/节假日打开时「今日档」= 最近交易日）。「曾涨停」指盘中触及涨停但未封死，即炸板池口径，不是 `limit_up_pool.break_count`。
</details>

<details>
<summary>GET /api/cb-volume/pool</summary>

**Response `data`:** `{ items, slots, as_of, trading_days }`。`items` 每项含 `code/name/market`、`slot/slot_label/vol_date/days_ago/times`、放量日快照 `price/pct/amount/ratio`，以及正股映射 `stock_code/stock_name/stock_market`。按最近一次放量日分 9 档，`as_of` 是观察窗内最新交易日。空库首次请求会同步懒补一次。
</details>

<details>
<summary>POST /api/cb-volume/backfill</summary>

Query：`force=false`（忽略当日 meta）、`days=45`（限时 10~90）。**Response `data`:** `{ status, date, detected?, saved? }`；`status=ok` 才带命中/写入行数，`cached` 表示当日已跑过。
</details>

<details>
<summary>GET /api/us-market/snapshot</summary>

**Response `data`:** `{ indices, stocks, hot, pool_size, breadth, source, updated_at, error, stale }`。
312 只固定股票 = 250 市值梯度 + 30 中概 + 32 海外热门；`updated_at` 是**美东时间**，盘后为收盘定格值。只缓存不落库，源抓空回退 `last_good` 并标 `stale`。
</details>

<details>
<summary>GET /api/crypto/snapshot</summary>

**Response `data`:** `{ coins, global, pool_size, breadth, source, updated_at, error, stale }`。
`coins` 为 CoinLore 市值前 60，`global` 为全市场概览；`updated_at` 是服务端抓取时刻（北京时间）。同样只缓存不落库、抓空回退并标 `stale`。
</details>

---

### 11. 盘面动态

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/live/changes` | 登录 | 东财实时异动 |
| `GET` | `/api/live/telegraph` | 登录 | 财联社电报 |
| `GET` | `/api/live/ths/changes` | 登录 | 同花顺异动 |
| `GET` | `/api/live/ths/popularity` | 登录 | 同花顺人气榜 |
| `GET` | `/api/live/yesterday-zt` | 登录 | 昨日涨停表现 |
| `GET` | `/api/live/yesterday-zt/detail` | 登录 | 昨日涨停个股明细 |
| `GET` | `/api/live/yesterday-zt/stats` | 登录 | 昨日涨停统计（默认 60 日） |

<details>
<summary>GET /api/live/changes</summary>

**Query Parameters:** `type`（默认 `8201`）、`filter_st`（默认 `true` 过滤 ST）、`limit`（默认 200）
</details>

---

### 12. 全网热榜

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/hot-rank/live` | 登录 | 实时热榜（默认 12 条） |
| `GET` | `/api/hot-rank/trend` | 登录 | 个股上榜趋势（默认 7 日） |
| `GET` | `/api/hot-rank/evolution` | 登录 | 榜单演变（默认 `ths` / 24 小时） |
| `GET` | `/api/hot-rank/intraday` | 登录 | 个股分时热度 |
| `GET` | `/api/hot-rank/snapshots` | 登录 | 历史快照列表 |
| `GET` | `/api/hot-rank/history` | 登录 | 快照明细 |
| `POST` | `/api/hot-rank/capture` | `data:write` | 立即抓取一次三平台榜单 |

> 三平台：同花顺 / 东方财富 / 淘股吧。淘股吧为服务端渲染 HTML，无需 cookie。后台调度器 9:55~22:30 每 25 分钟自动抓一次（周末与节假日也抓）。
>
> **快照只保留最近 90 天（滚动窗口）**：每个自然日清理一次，更早的档位直接删除，因此 `snapshots` 不会返回 90 天以前的档位，`history` / `trend` / `evolution` 同理。库空时会用固定 seed 生成 5 天拟合数据兜底，此时返回的是合成数据。

---

### 13. 指数

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/indices/kline` | 登录 | 指数日线（`code` 默认 `000001`，`days` 默认 240） |
| `GET` | `/api/indices/minute` | 登录 | 指数当日分时 |

---

### 14. 玄学预测

日干支 × 建除宜忌 × 涨停池五行占比。所有接口公开。

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/xuanxue/daily` | 当日盘局（`date` 必填） |
| `GET` | `/api/xuanxue/daily/{date}` | 指定日盘局 |
| `GET` | `/api/xuanxue/predict` | 五行占比预测（`date` 可空 = 最新交易日） |
| `GET` | `/api/xuanxue/settle` | 上一交易日结算 |
| `GET` | `/api/xuanxue/backtest` | 命中率回测（`days` 默认 60） |
| `GET` | `/api/xuanxue/calendar` | 指定日农历（`date` 必填） |
| `GET` | `/api/xuanxue/calendar/month` | 月度农历（`month` 必填，格式 `YYYYMM`） |
| `GET` | `/api/xuanxue/industries` | 行业五行分布（`wx` 可选） |
| `GET` | `/api/xuanxue/stock/{date}` | 个股当日判定（`wx` 可选） |

<details>
<summary>GET /api/xuanxue/stock/{date}</summary>

当日涨停池按行业→五行分组。**Query Parameters：** `wx`（`金木水火土` 之一，需 URL 编码；传入则只回该五行并附 `wx` 数组）。

**Response `data`：** `{ date, total, groups: {金:[],木:[],水:[],火:[],土:[]}, wx?: [...] }`，每只：

| 字段 | 说明 |
|------|------|
| `code` / `name` / `industry` | 代码 / 名称 / 行业 |
| `pct` | 当日涨幅（涨停池口径） |
| `consecutive` | 连板数 |
| `vol_ratio` | 量比 = 涨停当日成交量 ÷ 当日前 5 个交易日均量（与 `/api/xuanxue/predict` 同口径） |
| `chg5` | 5 日涨幅 = (当日收盘 ÷ 5 个交易日前收盘 − 1) × 100 |

`vol_ratio` / `chg5` 取自本地 `daily_kline`，无当日日K（未入库/次新）或缺 5 日前收盘时为 `null`（前端显示「—」），不触发任何外部抓取。
</details>

---

### 15. 日历

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/trading-day` | 登录 | 交易日判断 |
| `GET` | `/api/trade-calendar` | 登录 | 年度交易日历 |

<details>
<summary>GET /api/trading-day</summary>

**Query Parameters:** `date_` (YYYYMMDD，默认今天)

**Response `data`:** `{ date, is_trading_day: true|null }`（`null` = 日历未收录）

> 若未缓存当年日历，自动从交易所拉取并缓存。
</details>

---

### 16. 系统

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/health` | 匿名 | 存活探针（进程已启动） |
| `GET` | `/api/ready` | 匿名 | 就绪探针（数据库等依赖可用） |
| `GET` | `/api/docs` | 匿名 | Swagger UI |
| `GET` | `/api/openapi.json` | 匿名 | OpenAPI schema |

<details>
<summary>GET /api/health</summary>

**Response `data`:** `{ status: "ok", pool_dates: number }`
</details>

---

### 17. 每日报告

| 方法 | 路径 | 权限 | 说明 |
|------|------|------|------|
| `GET` | `/api/reports/days` | `reports:read` | 日期树（`days`）+ 总数 + 最近 7 个交易日缺报列表（`missing`） |
| `GET` | `/api/reports/days/{date}` | `reports:read` | 指定日期 `YYYY-MM-DD` 的报告列表 |
| `GET` | `/api/reports/content` | `reports:read` | 单份 Markdown：`date` + 纯文件名 `name` |
| `GET` | `/api/reports/search` | `reports:read` | 全文检索：`q` + `limit`；返回 `items` 与不受 `limit` 截断的 `date_hits` |

> 数据源优先级：先读本地 `stock-report/` 目录（即**本仓库根目录下的 `stock-report/`**，按 `年/月/日` 归档复盘 Markdown）。后端按以下顺序探测目录，命中第一个存在的目录即使用：
>
> 1. 配置 `[reports] dir`（`backend/configs/config.toml`，留空则跳过）；
> 2. `../stock-report`（后端工作目录为 `backend/` 时，正好指向仓库根的 `stock-report/`）；
> 3. `../../stock-report`；
> 4. `/app/stock-report`（容器内挂载路径）。
>
> 本地目录不存在或为空时，才回落 GitHub API——默认指向**本仓库** `fireinrain/oneday-go` 的 `main` 分支（由 `[reports] github_repo` / `github_branch` 指定；私有仓库需设置 `GITHUB_TOKEN` 或 `[reports] github_token`）。**不加 Redis 缓存**，新增/修改 md 后无需重启或重建镜像。`name` 只接受纯文件名，并校验解析后仍在根目录内，带 `..` / 斜杠会被拒绝。