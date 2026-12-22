# 04 · HTTP 路由与业务功能模块分析

> 对象：原 Python 项目 `backend/app/routers/*.py`（24 个路由文件）、`app/xuanxue/*.py`、`app/nationaltm/*.py`，参考 `api.md` / `api.http` / `README.md`。
> 方法：逐文件精读源码。行号引用格式 `文件:行`，相对 `backend/app/`。
> 状态：结构性盘点与业务规则分析完成；少量返回体字段细节标注「待确认」。

---

## 1. 应用装配与权限模型

### 1.1 路由挂载（`main.py`）

FastAPI 应用统一前缀 `/api`，文档 `/api/docs`、OpenAPI `/api/openapi.json`（`main.py:72-78`）。CORS 全开（`main.py:80-85`）——迁移时必须重新评估，生产不应无脑放开。

| 路由 | 挂载权限依赖 | 位置 |
|---|---|---|
| auth / review | 无（公开） | `main.py:92-93` |
| strategy.public_router | 无（公开只读日 K） | `main.py:95` |
| strategy | `pick:run` | `main.py:97` |
| data | `data:read` | `main.py:98` |
| track / backfill_admin | `data:write` | `main.py:99-100` |
| fundflow / indices / sentiment / hot_rank / live / nationaltm / xuanxue | 无（公开） | `main.py:101-110,125` |
| game | `game:play` | `main.py:106` |
| portfolio | `portfolio:write` | `main.py:107` |
| watchlist / zengzt / cb_volume / usmarket / crypto | `watchlist:write` | `main.py:112-116` |
| diary | `diary:write` | `main.py:117` |
| report | `reports:read` | `main.py:119` |
| auction（只读） / auction.write_router | `data:read` / `data:write` | `main.py:121-122` |
| users | `user:manage`（super_admin） | `main.py:124` |

全局端点：`GET /api/health`（缓存 30s）、`/api/trading-day`（3600s）、`/api/trade-calendar`（86400s），见 `main.py:254-298`。

> **重要**：路由级与端点级依赖叠加。例如 `data` 整体要 `data:read`，`POST /api/data/fetch` 又要 `data:write`（`data.py:390-391`）；`backup` 还叠加 `require_super_admin`（`data.py:278-279`）。

### 1.2 角色 → 权限（`security.py:34-68`）

9 个权限点：`user:manage, data:read, data:write, pick:run, game:play, portfolio:write, watchlist:write, diary:write, reports:read`。

| 角色 | 权限 |
|---|---|
| super_admin | 全部 9 个 |
| admin | 除 `user:manage` 外 8 个 |
| viewer | `data:read`, `reports:read` |

- 密码：`pbkdf2_hmac(sha256, 200000 轮, 16 字节盐)`，格式 `pbkdf2_sha256$iters$salt$hash`（`security.py:101-117`）。
- 会话：`auth_session` 只存 token 的 sha256，7 天过期（`security.py:31,289-305`）。
- 旧版固定 token 仍被识别为虚拟 super_admin，不可吊销（`security.py:70-74,170-183`）。

### 1.3 认证端点（`routers/auth.py`，3 个）

- `POST /api/auth/login`（公开）：body `{email,password,username}`，`username or email` 作账号；成功写 session、更新 last_login，返回 principal + `token`（`auth.py:78-91`）。错号/错密 `401`，停用 `403`。
- `POST /api/auth/logout`：删除当前 token 会话（`auth.py:94-97`）。
- `GET /api/auth/me`（公开）：无 token 返回 guest 结构，有 token 返回 principal（`auth.py:100-106`）。

---

## 2. 通用约定

### 2.1 响应信封（`responses.py:16-34`）

- 成功：`{"code":0,"message":"ok","data":<payload>}`。
- 分页：`data = {"items":[...],"pagination":{"page","page_size","total","pages"}}`，`pages=max(1,ceil(total/page_size))`。
- 错误：HTTP 状态码 + `{"code":<status>,"message":<detail>,"data":null}`（`responses.py:37-48`）。
- Pydantic 失败：`422`，message 形如 `字段: 原因`，去掉 `body/query/path` 前缀（`responses.py:49-58`）。
- 未处理异常：`500 "服务器内部错误"`，traceback 只进服务端日志（`responses.py:59-71`）。

### 2.2 错误码

实际使用 `400`（参数/业务）、`401`（未登录）、`403`（权限/停用）、`404`（资源/任务）、`409`（唯一约束）、`422`（校验）、`500`、`502`（上游抓取失败）、`503`（外部源不可用）。没有独立业务错误码枚举，直接复用 HTTP 状态码，message 为中文 detail。

### 2.3 后台任务模型（`tasks.py:28-70`）

耗时任务（选股、回测、跟踪刷新、补算、日更补跑）统一 `tasks.submit(fn,...) -> task_id`，前端轮询 `GET .../task/{id}`。任务池在进程内存 dict，TTL 2 小时（`tasks.py:17`），**单 worker 假设**（`tasks.py:4-5`）。Go 若要多副本，需换 Redis/DB，但 HTTP 契约可不变。

---

## 3. 端点清单（按模块分组）

> `权限` 只写端点/路由级增量；`副作用`：读库 / 写库 / 抓取 / 文件。

### 3.1 users（`users.py`，6 个，全部 `user:manage`）

`GET /api/users`（page,page_size≤200，分页 `_safe` 用户）、`GET /api/users/options/roles`（角色与权限点清单）、`POST /api/users`（body dict）、`PUT /api/users/{uid}`（email/role/status/display_name）、`DELETE /api/users/{uid}`、`PUT /api/users/{uid}/password`。全部写端点皆写库；改密还会吊销该用户全部会话。

关键规则（`users.py:81-156`）：内置 super_admin 不可降权/停用/删除；至少保留一名启用 super_admin；不能删自己；邮箱冲突 `409`；密码 <6 位 `400`。

### 3.2 diary（`diary.py`，10 个，`diary:write`）

| 方法 | 路径 | 关键参数 | 响应 data | 副作用 |
|---|---|---|---|---|
| POST | `/api/diary` | `DiarySaveRequest` | `{id,date}` | 写库 + 自动填充 |
| GET | `/api/diary/entry/{date}` | date | `{diary:row|null}` | 读库 |
| GET | `/api/diary/list` | start,end,mood,tag,page,page_size≤200 | 分页 | 读库 |
| DELETE | `/api/diary/entry/{date}` | date | `{deleted:true}` / 404 | 写库 |
| GET | `/api/diary/moods` | — | `{moods}` | 无 |
| GET | `/api/diary/profit-series` | — | `{series}` | 读库 |
| POST | `/api/diary/auto-fill` | `{date}` | 市场指标 | 读库 + 可能抓取 |
| GET | `/api/diary/export` | `fmt=json|md|txt` | 文件流 | 读库 + 文件 |
| POST | `/api/diary/import` | `{rows}` | `{imported}` | 写库 |
| DELETE | `/api/diary` | — | `{deleted}` | 写库（清空） |

规则：情绪固定 6 种 `climax/ebb/ice/calm/warm/rally`（`diary.py:19-27`），非法返回 400；保存时从复盘概览静默补 `zt_count/dt_count/seal_rate/total_amount`（`diary.py:58-74,86-89`）；`rating` 1..5；`profit_pct` 空串归 None（`diary.py:41-47`）；导出需至少一条；导入支持结构化行或 `_raw`+`_fmt` 文本解析（`diary.py:228-296`）。

### 3.3 portfolio（`portfolio.py`，8 个，`portfolio:write`）

`POST /new`（`{name,capital}` → 快照）、`GET /list`（分页摘要）、`GET /search`（`q`,`limit=12`，腾讯补全）、`GET /{pid}`（快照，可能抓取并写净值）、`PUT /{pid}`（改名）、`POST /{pid}/trade`（`PortfolioTradeRequest`）、`POST /{pid}/refresh`（抓取最新价并写库）、`DELETE /{pid}`。

规则：
- 佣金万 2.5 双向；印花税 0.05% 仅股票卖出（`portfolio.py:28-30,212-216`）。
- 100 股整数倍；买入可按金额折算整手，卖出只允许股数（`portfolio.py:194-209`）。
- 成交价优先级：price+date → 指定日收盘 → 最新收盘（`portfolio.py:174-191`）。
- 场内基金：沪 5 开头、深 15/16/18 开头（`portfolio.py:43-47`）。
- 买入更新加权成本，卖出算已实现盈亏、清仓删行（`portfolio.py:409-439`）；每次交易/快照写净值曲线，按成交日收盘估值（`portfolio.py:441-446`）。

### 3.4 game（`game.py`，6 个，`game:play`）

`POST /new`（`GameNewRequest`，后台任务 → `{task_id}`）、`GET /task/{tid}`、`POST /{sid}/action`（`GameActionRequest`）、`GET /history`（分页）、`GET /{sid}`（快照）、`DELETE /{sid}`。

规则：双玩法 `verdict`（猜涨跌）/`trade`（模拟交易），双模式 `daily`/`intraday`（`game.py:1-8,25-26`）；可选标的白名单 600/601/603/605/000/001/002/003/300/301，排除 ST 与「退」（`game.py:36-53`）；进行中盲 K 隐藏代码/名称/日期/成交额（`game.py:283-313`）；费用同组合，并与同期买入持有基准比较（`game.py:151-172`）。

### 3.5 watchlist（`watchlist.py`，13 个，`watchlist:write`）

自选 CRUD：`GET ""`（with_quote/with_pct）、`POST ""`（`{code,name,kind}`，幂等）、`POST /import`（groups/rows/group_id，≤500）、`DELETE ""`（`{ids}`，≤500）、`DELETE /{wid}`、`PUT /{wid}/alerts`（涨幅/跌幅/到价/MA 阈值）。
行情：`GET /quote`（codes 逗号分隔，缓存 5s）。
分组：`GET/POST /groups`、`PUT/DELETE /groups/{gid}`、`POST /groups/{gid}/items`、`DELETE /groups/{gid}/items/{wid}`。

- `_market_status()`：交易日 9:15-11:30、13:00-15:00 = open，午休 lunch，其余 closed（`watchlist.py:247-257`）。
- `_range_data`：本地日 K 算 5/10/30/60 日涨幅与 MA；本地无数据补 180 天日 K；Redis 缓存 1 小时（`watchlist.py:214-244`）。
- 代码须 6 位数字，否则 400（`watchlist.py:62-64`）。

### 3.6 zengzt / cb_volume / usmarket / crypto

- `GET /api/zengzt/pool`（缓存 300s）：炸板池近 15 交易日滚动观察，每票归入最近一次档位，`times` 记次数（`zengzt.py:42-118`）。
- `GET /api/cb-volume/pool`（缓存 300s）：可转债显著放量（≥前 10 日中位数×3 且≥1 亿），空库懒补一次（`cb_volume.py:49-121`）；`POST /api/cb-volume/backfill`（days 10..90、force，上游全空 502，成功后失效 `api:cb_volume`，`cb_volume.py:124-134`）。
- `GET /api/us-market/snapshot`（腾讯源，不落库，缓存 15s，`usmarket.py:13-21`）。
- `GET /api/crypto/snapshot`（CoinLore，缓存 15s，失败回退旧快照标 stale，`crypto.py:13-20`）。

### 3.7 track（`track.py`，15 个，`data:write`）

| 方法 | 路径 | 关键参数 | 副作用 |
|---|---|---|---|
| GET | `/pool` | `TrackFilter` | 读库（附 kelly/pnl） |
| GET | `/pool/{tid}` | tid | 读库 `{track,daily}` |
| POST | `/refresh` | — | 后台抓取+写库 |
| GET | `/task/{tid}` | tid | 无 |
| POST | `/add` | `{code,zt_date}` | 抓取+写库 |
| DELETE | `/pool/{tid}` / `/pool` | tid / `{ids}` | 写库 |
| POST | `/pool/{tid}/confirm` / `/exit` | tid（ready / entered） | 写库（meta/状态） |
| GET | `/ready` / `/summary` / `/backtest-stats` | 排序/汇总 | 读库 |
| POST | `/pool-from/{date}` | date | 抓取+写库 |
| POST | `/catch-up` | start,end,lookback | 后台 |
| POST | `/purge` | `dry_run=true`,days | 写库（false 才真删） |

状态机 `watching → pulling_back → ready → entered → exited/expired`（`track.py:24-34`）；Kelly 按 `score_to_win_rate(entry_score)` 算（`track.py:50-80`）；`purge` 默认只预览（`track.py:219-238`）；卖出日显式东八区（`track.py:19-21`）。

### 3.8 data（`data.py`，12 个，路由级 `data:read`）

- `POST /api/data/today`（+data:write）：工作日 15:20 后抓取，已缓存则只补快照（`data.py:88-114`）。
- `GET /api/data/status`：`{pool_dates,kline_dates,kline_count,kline_codes,db_size}`；`GET /api/data/health`：数据体检。
- 备份（+super_admin）：`POST /backup`、`GET /backup/{id}`、`POST /backup/{id}/cancel`、`GET /backup/{id}/download`。SQLite 快照 + zip，异步轮询，固定目录 `/tmp/ffs-db-backup`，启动清空，下载完即删（`data.py:154-176,196-275,278-312,354-376`）；非 SQLite 400。
- `POST /api/data/fetch`（+data:write）：`FetchRequest{start,end,codes?}` → 后台 `job_id`；`GET /fetch/job/{id}`、`POST /fetch/job/{id}/cancel`（`data.py:390-447`）。
- `POST /api/data/kline/backfill`（+data:write）：全市场日 K 增量补全（`data.py:522-558`）。
- `GET /api/data/pool`：`kind=limit_up|break|limit_down`，start,end（`data.py:561-569`）。

抓取任务在进程内 `_jobs`，最多 20 个，完成后保留 60 分钟（`data.py:32-63`）。

### 3.9 backfill_admin（`backfill_admin.py`，7 个，`data:write`）

`POST /api/admin/backfill`（`{year_from,year_to,force,auto,action}`）、`POST /delete`、`GET ""`（`coverage=false`）、`POST /rebuild-coverage`、`POST /daily-run`（`light_only`）、`GET /daily-task/{tid}`、`POST /market-amount`。

- 回补开关存 `meta`；`auto=true` 只补未完成年份（`backfill_admin.py:33-74`）。
- 覆盖度默认不返回：底层 `GROUP BY substr(date,1,4),code` 全表扫描，5s 轮询会打满 CPU（`backfill_admin.py:106-122`）。
- 删年 K 线后失效 `bf` 与 `api:review`（`backfill_admin.py:87-103`）。
- `market-amount`：日期 8 位数字；数值 `(0,100000]`；缺总额时沪深求和；按 date 幂等 upsert（`backfill_admin.py:217-263`）。

### 3.10 report（`report.py`，4 个，`reports:read`）

`GET /api/reports/days`（`{days,total_days,total_reports,latest,source,missing}`）、`GET /days/{date}`（`{date,reports}`）、`GET /content`（date + 纯文件名 → 含 `content` 的完整对象）、`GET /search`（q 1..50、limit 1..100 → `{q,items,total,date_hits}`）。

- 本地 `stock-report/` 优先，目录不存在或为空回退 GitHub API（`report.py:52-61,197-210`）。
- 分类 `stock-skill` / `closing-5pct` / `long-kong-long` / `other`，带顺序权重（`report.py:27-43`）。
- 路径安全：name 必须 `.md`，禁止 `/ \ .. \x00`，解析后须仍在基目录内（`report.py:335-345`）。
- `missing`：近 7 个交易日应有却缺失，15:30 前不算当天（`report.py:217-281`）。
- GitHub 树进程内缓存 300s（`report.py:47-49,130-182`）。

### 3.11 xuanxue（`xuanxue.py`，9 个，公开）

`GET /daily?date=`（必填 8 位）、`/daily/{date}`、`/industries?wx=`、`/calendar?date=`、`/calendar/month?month=YYYYMM`、`/stock/{date}?wx=`、`/backtest?days=1..250&end=`、`/predict?date=`、`/settle?date=`。

- `daily`：无涨停池或行业映射缺口 404；涨停池读取异常 502（`xuanxue.py:41-53`）。
- `stock/{date}`：量比=当日量/前 5 日均量；5 日涨幅=当日收盘/5 日前收盘-1；全本地，不抓网（`xuanxue.py:100-146`）。
- `backtest` 的 `days` 必须夹在 1..250：`days=0` 会退化成全历史窗口（`xuanxue.py:208-221`）。

### 3.12 nationaltm（`nationaltm.py`，20 个，前缀 `/api/nt`）

**公开 GET**：`/overview`（group/status/confidence/holder）、`/positions`（page,page_size≤200,sort_by,sort_dir,search,confidence,holder → items+pagination，`store.py:226`）、`/rank`（limit 1..30，`total_profit|avg_profit_pct`）、`/holder-portfolio`（holder 必填）、`/detail/{ts_code}`、`/history`（ts_code,holder）、`/groups`、`/statuses`、`/confidence-levels`、`/latest-date`、`/sync-status/{job_id}`、`/repair-status`、`/detail/{ts_code}/history-costs`、`/report-monitor`。

**写任务（data:write）**：`POST /sync`、`/sync-incremental`、`/sync-test-data`、`/history-trace`（mode=full|incremental）、`/repair`、`/reanalyze`。均返回 `{job_id,status}`。

- 所有写任务共用进程内 `_sync_jobs` 与全局互斥：同一时间只允许一个 nt 后台任务（`nationaltm.py:31-50,191-245`）。
- 同步抓取走 akshare / 东财 datacenter（`nationaltm/fetch.py:3,68-70`），涉及 `nt_stock_basic`、`nt_shareholders`、`nt_market_data`、`nt_stock_fundamentals`、`nt_positions_analysis`、`nt_history_cost`、`nt_corporate_actions`（`data/tables.py:686-801`）。
- `reanalyze` 会 DELETE 后全量重写 `nt_positions_analysis`（`nationaltm.py:440-446`）。

### 3.13 strategy（`strategy.py`，13 个）

| 方法 | 路径 | 权限 | 关键参数 | 副作用 |
|---|---|---|---|---|
| GET | `/api/strategies` | pick:run | — | 无 |
| POST | `/api/pick` | pick:run | `PickRequest` | 后台抓取+写库 |
| GET | `/api/pick-perf/summary` | pick:run | start,end,include_avoid | 读库 |
| GET | `/api/pick-perf/reconcile` | pick:run | max_age 0..365 | 写库 |
| GET | `/api/pick-perf/rows` | pick:run | start,end,strategy,signal_date,include_avoid,page,page_size≤200 | 读库 |
| GET | `/api/pick-perf/signals` | pick:run | date,strategy,buy_timing,include_avoid | 读库 |
| POST | `/api/pick-perf/run` | pick:run | days≤60,end,force,dates | 后台写库 |
| GET | `/api/pick-perf/task/{tid}`、`/api/pick/task/{tid}`、`/api/backtest/task/{tid}` | pick:run | tid | 无 |
| POST | `/api/backtest` | pick:run | `BacktestRequest` | 后台写库 |
| GET | `/api/backtest/runs` | pick:run | limit=20 | 读库 |
| GET | `/api/stock/{code}/kline` | 公开 | code,start,end | 读库；管理员可抓取 |

- 公开日 K：游客只读本地，管理员 token 才补抓（`strategy.py:245-275`）。此处用 `_read_token(authorization) == AUTH_TOKEN`，只认旧固定 token（`strategy.py:251`），新会话 token 未必命中——**待确认**。
- `pick`/`backtest`/`pick-perf/run` 均为后台任务，避免 120s 代理超时（`strategy.py:26-38,175-187,207-215`）。

### 3.14 review（`review.py`，5 个，公开）

`GET /api/review/dates`（缓存 180s）、`/overview?date=`（300s）、`/emotion?start=&end=`（300s）、`/ladder?date=`（300s）、`/sector?date=|start=&end=`（无缓存）。

`emotion` 会先对窗口内每个交易日 `ensure_market_amount`（外部抓取，失败忽略，`review.py:45-59`）。无数据 400。

### 3.15 fundflow（`fundflow.py`，10 个，公开；写端点 `data:write`）

`GET /api/ff/realtime-flow`、`/dates`、`/board`（date,biz=industry|concept,win 1..120）、`/history`（code,biz,days 10..250）、`/cyb-weight-top`（limit 1..20,asof）、`/market-amount-top`（limit 1..50）、`/rank-days`、`/rank-history`（board,code,date,days 1..500）；`POST /api/ff/fetch`、`/import`（`{rows|data}`，≤150 万行）。

- `_cached_by_status`：按市场状态取 TTL，并做 stale-while-error（上游失败回退旧缓存标 `error`，否则 502），`fundflow.py:23-65`。
- TTL：实时资金流 open 5 / lunch 30 / closed 600；创业板权重 30/60/300；成交额榜 10/30/300（`fundflow.py:75-81,140-157`）。
- `biz` 仅 `industry|concept`，否则 400（`fundflow.py:95-96,110-111`）。

### 3.16 indices（`indices.py`，2 个，公开）

`GET /api/indices/minute`（缓存 5s → `{date,market_status,items}`）、`GET /api/indices/kline`（`code=000001`, `days 30..750`，缓存 3600s → `{code,kline}`）。固定 4 个指数：上证、深成、创业板、科创 50（`indices.py:33-38`）。腾讯源，失败重试后 502（`indices.py:61-72,122-123,142-143`）。

### 3.17 sentiment（`sentiment.py`，1 个，公开）

`GET /api/sentiment/index`：抓 AShareHub 公开页内嵌 `sent_idx`，手工 Redis 缓存 600s，失败回退旧缓存标 `stale`，否则 502（`sentiment.py:69-102`）。

### 3.18 hot_rank（`hot_rank.py`，7 个，公开）

`GET /api/hot-rank/live`（limit 1..50，缓存 60s）、`POST /capture`（limit，**无鉴权**）、`GET /intraday`（code 必填，缓存 60s）、`/snapshots`、`/history?ts=`、`/trend`（code,source,days 1..30）、`/evolution`（source,hours 2..240）。

三平台：同花顺 `ths`、东财 `dfcf`、淘股吧 `tgb`（`hot_rank.py:19`）。`live` 优先读当前小时快照，没有才抓。`capture` 是写操作却无权限依赖（`hot_rank.py:139-142`）——迁移时应补权限，属**安全风险**。

### 3.19 live（`live.py`，7 个，公开）

`GET /api/live/telegraph`（category=all|important|company,before,pages 1..6，30s）、`/changes`（type=8201,filter_st,limit 1..2000，15s）、`/yesterday-zt`（date?，60s）、`/yesterday-zt/stats`（days 3..500，600s）、`/yesterday-zt/detail`（date 必填，300s）、`/ths/changes`（limit 1..200，60s）、`/ths/popularity`（limit 1..200，300s）。

前三个与 ths 两个抓外部源，失败 502；同花顺不可用 503（`live.py:34-130`）。stats/detail 读落库数据。

### 3.20 auction（`auction.py`，5 个）

`GET /api/auction/snapshot`（data:read；date,sort=gap_pct,limit=300,order=desc，60s）、`/dates`（300s）、`/history`（limit=120，300s）、`/validation`（max_dates=120，300s）；`POST /api/auction/capture`（data:write；date,force；免费源只支持当天 9:25-9:30，`auction.py:51-54`）。

---

## 4. 模块业务职责与关键规则

- **diary**：每日复盘日记（情绪、评级、四段文本、标签、盈利点），保存时自动补市场指标，支持导入导出与清空。表 `diary`（`tables.py:620`）。
- **portfolio**：一篮子（股票+场内基金）模拟持仓，按真实收盘价成交，含费用、浮盈/已实现盈亏、净值曲线、最大回撤、仓位权重。表 `portfolio/portfolio_position/portfolio_trade/portfolio_nav`（`tables.py:493-546`）。
- **game**：盲 K 训练，两种玩法、两种 K 线模式，历史战绩回看。表 `game_session/game_step/game_trade/game_bar`（`tables.py:290-360`）。
- **watchlist**：自选 CRUD + 分组 + 行情 + 区间涨幅/MA + 提醒；六个观察页签共用 `watchlist:write`。表 `watchlist/watchlist_group/watchlist_group_item`（`tables.py:453-491`）。
- **track**：涨停后缩量回调跟踪池，状态机 + Kelly + 回测统计 + 废票清理。表 `track_pool/track_daily`（`tables.py:547-618`）。
- **data**：数据状态、历史抓取、全量日 K 补全、SQLite 备份下载、体检。
- **backfill_admin**：按年 K 线回补开关、覆盖度、删年、手动日更、外部成交额导入。
- **report**：每日复盘 Markdown 归档检索，本地优先、GitHub 兜底，含缺报检查与全文检索。
- **users**：用户/角色/状态/密码管理，保护最后一个 super_admin。
- **xuanxue**：用农历干支、建除、月令旺相与涨停池行业五行生成当日盘局、月度日历、五行分组、历史回测、事前候选/结算。核心：`xuanxue/calendar.py`（确定性、只读 vendored `lunar_python`）、`industry_wx.py`（115 行业→五行）、`engine.py`（合成盘局，含节前降仓：≤3 天 1/2、4-6 天 0.4、≥7 天 1/3）。
- **nationaltm**：汇金/证金/社保等「国家队」持股 ETL + 分析透视：股东、日 K、基本面 → VWAP 成本估算 → 持仓盈亏/置信度，提供概览、明细、机构榜、历史成本、修复与财报期监控。

---

## 5. 请求参数校验方式

| 方式 | 使用位置 | 说明 |
|---|---|---|
| Pydantic 模型 | `schemas.py`；diary、watchlist、fundflow import、backfill、users login 等路由内定义的 BaseModel | 类型、范围 `ge/le`、`min_length`、`pattern`、`field_validator` |
| Query 约束 | 大量 GET 的 `ge/le`、`pattern`、`alias`（如 live 的 `type`） | 失败统一 422 |
| 手写 dict + 显式校验 | users 的 create/update/password；fundflow import 行；nationaltm 的 group/status 拆分；report 的正则 | 自行抛 `HTTPException`（400/404/409） |
| 业务层夹取/兜底 | game 的 days/warm_start/capital；portfolio 的 code/price/shares；xuanxue 的 days；track 的 purge | 先夹到合法区间或明确 400 |

> 迁移注意：Pydantic 的隐式转换（`"123" → int`）、默认值、`| None` 语义须逐字段对照；Go `encoding/json` 对未知字段与空串的处理不同。

---

## 6. 分页、排序、筛选约定

- **分页**：`page` 从 1 起，`page_size` 上限因端点而异（diary 200、portfolio 100、game 100、users 200、pick-perf rows 200、nationaltm positions 200）。多数端点把 page 夹到 `[1,pages]`、page_size 夹到上限后返回真实值；`pages=max(1,ceil(total/page_size))`。
- **排序**：track `sort_by=entry_score`/`sort_dir=desc`、`view=todo|all`（传 status 时忽略 view，`schemas.py:52-61`）；nationaltm `sort_by=profit_rate`、rank 限 `total_profit|avg_profit_pct`；report 日期倒序再按 kind 权重/文件名；hot_rank 按 rank。分页 SQL 须稳定排序。
- **筛选**：diary（start/end/mood/tag）、track（status/min_days/max_days/industry/view）、nationaltm（group/status/confidence/holder/search）、pick-perf（start/end/strategy/signal_date）、fundflow（biz/win）、report（date/关键词）。
- **日期格式不统一**：多为 `YYYYMMDD`；report 与 xuanxue calendar 为 `YYYY-MM-DD`；month 为 `YYYYMM`。迁移时逐接口写进契约。

---

## 7. 文件、备份、报告等 I/O 行为

| 端点 | I/O |
|---|---|
| `GET /api/diary/export` | 生成 json/md/txt，带 `Content-Disposition` 附件头 |
| `POST /api/diary/import` | 接收 rows 或原文，写库 |
| `POST /api/data/backup` + `GET .../download` | SQLite 快照 + zip；固定目录；下载完删除；可取消；60 分钟过期 |
| `GET /api/reports/content` | 读本地 md 或 GitHub contents API；校验路径穿越 |
| `GET /api/reports/search` | 逐份读取后全文匹配，返回片段与 `date_hits` |
| `POST /api/watchlist/import` | 一次 ≤500 只，逐条校验，不因脏行中断整批 |
| `POST /api/ff/import` | 最多 150 万行板块资金快照 |
| `POST /api/admin/backfill/market-amount` | 成交额结构化导入，按日期 upsert |
| 各种 `capture/backfill/sync/fetch` | 后台或同步抓取外部数据并落库 |

没有 multipart 上传端点；「导入」都是 JSON 请求体。备份下载是唯一的二进制文件下载。

---

## 8. 缓存使用（Redis；按模块前缀，`cache.py`）

| 端点 | TTL | 位置 |
|---|---|---|
| `/api/health` / `/api/trading-day` / `/api/trade-calendar` | 30s / 3600s / 86400s | `main.py:255,275,291` |
| `/api/review/dates` / `overview` / `emotion` / `ladder` | 180s / 300s×3 | `review.py:32,38,46,63` |
| `/api/watchlist/quote`；区间涨幅/MA（`watchlist:rangedata:{code}`） | 5s；3600s | `watchlist.py:138,214-244` |
| `/api/zengzt/pool` / `/api/cb-volume/pool` | 300s / 300s | `zengzt.py:43`, `cb_volume.py:50` |
| `/api/auction/snapshot` / `dates` / `history` / `validation` | 60s / 300s×3 | `auction.py:20,27,34,45` |
| `/api/us-market/snapshot` / `/api/crypto/snapshot` | 15s / 15s | `usmarket.py:14`, `crypto.py:14` |
| `/api/hot-rank/live` / `intraday` | 60s / 60s | `hot_rank.py:89,146` |
| `/api/indices/minute` / `kline` | 5s / 3600s | `indices.py:83,132` |
| `/api/live/telegraph` / `changes` / `yesterday-zt` / `stats` / `detail` / `ths/changes` / `ths/popularity` | 30/15/60/600/300/60/300s | `live.py:35,51,69,81,90,100,118` |
| `/api/ff/realtime-flow` / `cyb-weight-top` / `market-amount-top` | 5/30/600；30/60/300；10/30/300 | `fundflow.py:75-81,140-157` |
| `/api/sentiment/index`（手工 key） | 600s | `sentiment.py:34-35` |
| `/api/reports/*`（GitHub 树，进程内） | 300s | `report.py:47-49` |

缓存策略（`cache.py`）：Redis 不可用熔断 30s 直接查库（`cache.py:26,36-74`）；同 key 未命中 single-flight 锁（`cache.py:91-152`）；写操作按模块前缀失效（`cache.py:177-206`）。Go 迁移应把缓存集中成装饰器/中间件，而非散落在 handler。

---

## 9. 数据源与副作用分类

**依赖外部网络**：
- 腾讯：portfolio（search/detail/trade/refresh）、watchlist（list/quote/rangedata）、game/new、indices、hot_rank/intraday。
- 东财/同花顺/财联社/淘股吧：hot_rank、live 抓取类。
- akshare/东财：nationaltm 同步类；data、track、backfill、strategy（间接）、review/emotion、cb_volume、auction/capture、fundflow 抓取类、sentiment、usmarket、crypto。
- GitHub/本地文件：report。

**纯只读数据库（无外部网络、无写）**：review（除 emotion）、track 的 pool/detail/ready/summary/backtest-stats、data 的 status/health/pool、report（本地源）、xuanxue 大部分、nationaltm 的 GET、hot_rank 的 snapshots/history/trend/evolution、live 的 stats/detail、fundflow 的 dates/board/history/rank、portfolio 的 list、game 的 history/detail、diary 读取、users 的 list/roles。

**有写副作用**：
- 业务表：diary、portfolio、game、watchlist、track、users、auth 的 login/logout。
- 行情/元数据：data 的 fetch/today/kline-backfill、backfill、nationaltm 写任务、auction/capture、fundflow/fetch|import、hot_rank/capture、cb_volume/backfill。
- 缓存失效：backfill delete/market-amount、cb_volume backfill、auction capture 及各写操作对应前缀。
- 文件：data backup/download、diary export。

---

## 10. 迁移到 Go (Echo v5) 的优先级建议

### P0 · 基线
1. 统一响应信封、错误处理、分页 helper（`responses.py`）。
2. 认证/会话/权限中间件（`auth.py` + `security.py`），保留 9 权限点与三角色语义。
3. 后台任务接口 + 轮询契约（`tasks.py`）：Go 先用 goroutine + 进程内池，多副本换 Redis。
4. 集中式缓存装饰器（`cache.py`），保留 TTL 表与前缀失效。

### P1 · 可独立迁移的只读/低耦合模块
1. **xuanxue**：公开、全本地、确定性。先迁 calendar/industry_wx/engine 再迁路由。`lunar_python` 无等价 Go 库，必须自实现并逐日对照锚点（`xuanxue/calendar.py:3-7`）。
2. **report**：只读文件/GitHub，重点路径安全与 missing 算法。
3. **review**：公开读库，5 个端点。
4. **indices / sentiment / usmarket / crypto / live / hot_rank 的 GET**：外部源 + 缓存，保留 stale 回退与 market_status。
5. **fundflow 只读端点**：外部源 + 分级 TTL。

### P2 · 强依赖数据层的读写模块
1. **watchlist / zengzt / cb_volume**。
2. **diary**：纯 CRUD，适合验证 Repository/Service/Handler 分层。
3. **portfolio / game**：复杂计算（费用、成本、净值、回撤），先写 Python↔Go 行为对照测试。
4. **track / backfill_admin / data**：依赖抓取、后台任务、文件备份，放后。
5. **strategy**：依赖策略引擎、回测、K 线与抓取，最重。
6. **nationaltm**：独立性强但体量大（store/engine/fetch 约 2300 行），建议单列一条迁移线。

### 必须保留的 API 契约
- 所有路径与方法（含 `/api/nt`、`/api/ff`、`/api/cb-volume`、`/api/us-market`、`/api/hot-rank` 等前缀）。
- `{code,message,data}` 信封与 `{items,pagination}`。
- HTTP 状态码 + 中文错误语义。
- 布尔/空值语义：`market_status`、`stale`、`cached`、`from_db`、`blind`、`source`。
- 日期格式（`YYYYMMDD` / `YYYY-MM-DD` / `YYYYMM`）。
- 权限点字符串（与前端 `PAGE_PERMISSIONS` 对应）。

### 主要风险
1. **外部数据源与解析**：akshare/东财/同花顺/腾讯的字段与限流；Go 需等价客户端 + 重试/熔断。
2. **计算精度与语义**：费用、四舍五入、浮点、成本价、净值、回撤，必须同数据集对照。
3. **SQLite 单写者与并发**：备份、日更、请求写库并发；连接池与事务边界要明确。
4. **时区**：依赖东八区且存在 naive `now()`（`main.py:128-161`）；Go 必须显式统一。
5. **后台任务单 worker 假设**：多副本需共享任务存储。
6. **安全缺口**：CORS 全开、`hot_rank/capture` 无鉴权、公开日 K 只认旧 token（`strategy.py:251`）。
7. **玄学库等价性**：`lunar_python` 无一一对应实现，需自带算法并逐日回归。

---

## 11. 待确认事项

- `nationaltm/store.py` 各 GET 的完整返回字段（仅确认 positions 用 items+pagination，其余为自定义 dict）。
- `xuanxue/predictor.py` 的候选评分/结算字段细节（本次只读前 80 行）。
- `portfolio _snapshot` / `game _snapshot` 的全部字段是否被前端强依赖。
- `strategy.py:251` 的旧 token 判断是否导致新会话管理员无法自动补抓。
- `hot_rank/capture` 无鉴权是否为有意设计。
- `api.md` 与实际代码的差异（文档部分章节可能滞后），迁移应以代码为准。
