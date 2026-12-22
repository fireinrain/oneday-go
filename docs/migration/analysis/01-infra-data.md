# 基础设施与数据访问层分析（Python → Go / Echo v5）

> 分析对象（只读）：`/Users/sunrise/CodeGround/WebstormProjects/fight-for-stock/backend/app`
> 精读文件：`config.py`、`main.py`、`responses.py`、`schemas.py`、`health.py`、`security.py`、
> `cache.py`、`data/db.py`、`data/tables.py`、`data/store.py`、`scheduler.py`、`routers/auth.py`，
> 参考 `backend/config.toml`、`requirements.txt`、`docker-compose.yml`、`Dockerfile`。
> 结论均基于代码，行号引用格式 `文件:行号`。不确定处标注「待确认」。

---

## 1. 应用启动 / 关闭流程

入口 `main.py` 是 FastAPI 应用（`main.py:72-78`），无自定义 lifespan 之外的关闭钩子——**没有 shutdown handler**，后台线程全部是 daemon 线程，进程退出即被杀死。

启动顺序（`@app.on_event("startup")`，`main.py:216-252`）：

1. `_verify_tz()`（`main.py:128-161`）：用 `naive now()` 与东八区 `now(_CN)` 的差值判断容器时区，>0.5h 记 ERROR，否则 INFO。仅告警，不阻断。
2. `store.init_db()`（`main.py:219` → `store.py:34-42`）：`create_all` → `db.migrate()` → `db.ensure_indexes()`，顺序强绑定（列必须先于索引存在）。
3. `security.init_super_admin()` + `security.purge_expired_sessions()`（`main.py:222-226`）：失败只记 error，不阻断。
4. `_startup_purge()`（`main.py:164-213`）：硬删除废票，失败只 warning。刻意排在调度器启动前，避免与日更线程并发。
5. `data.purge_backup_dir()`（`main.py:230`）：清空一次性备份产物。
6. `nationaltm.fetch.cleanup_mock_if_needed()`（`main.py:232-238`）。
7. **依次启动 7 个调度线程**（`main.py:239-245`）：`start_scheduler`、`start_hot_rank_scheduler`、`start_proxy_scheduler`、`start_backfill_scheduler`、`start_nt_sync_scheduler`、`start_auction_scheduler`、`start_cb_rescan_scheduler`。
8. `proxy_pool.try_load()`（`main.py:246-251`）。

后台线程清单（均 `daemon=True`）：`daily-scheduler`（`scheduler.py:567-570`）、`hot-rank-scheduler`（`:635`）、`proxy-scheduler`（`:665`）、`backfill-scheduler`（`:748`）、`nt-sync-scheduler`（`:843`）、`auction-scheduler`（`:891`）、`cb-rescan-scheduler`（`:803`）。

> Go 迁移提示：Python 版本「线程随进程死」；Go 必须显式设计 `context` 取消与 `WaitGroup` 优雅关闭，且要决定长任务是否允许被中断（当前无此语义）。

---

## 2. 配置来源与优先级

`config.py` 统一从 `backend/config.toml` 读取（`tomllib`），**环境变量优先于文件**（`config.py:1-5`）。

- 配置文件路径：`FFS_CONFIG` 环境变量 > `<repo>/backend/config.toml`（`config.py:17-18`）。
- 加载失败静默返回 `{}`（`config.py:21-28`）。
- 取值辅助：`_get(section,key,default)`（`:34-35`）与 `_env(name,fallback)`（空串视为未设置，`:38-40`）。

配置项（含义）：

| 键 | 来源 | 默认 | 含义 |
|---|---|---|---|
| `DATA_DIR` | `STOCK_DATA_DIR` > `[data].dir` | `data` | 数据目录；相对路径按 config.toml 目录解析，启动即 `mkdir`（`config.py:44-49`） |
| `DB_PATH` / `CACHE_DIR` | 派生 | `DATA_DIR/stock.db`、`DATA_DIR/cache` | 默认 SQLite 与缓存目录（`:51-53`） |
| `DATABASE_URL` | `STOCK_DATABASE_URL` > `[database].url` > 默认 | `sqlite:///DB_PATH` | SQLAlchemy 方言串，支持 sqlite/mysql/postgresql（`:56-63`） |
| `DEFAULT_ROLLING_DAYS` | `[review].rolling_days` | 120 | 复盘/回测默认交易日区间（`:66`） |
| `HOT_RANK_KEEP_DAYS` | `STOCK_HOT_RANK_KEEP_DAYS` > `[hot_rank].keep_days` | 90 | 热榜快照保留天数，`<=0` 永不清理（`:68`） |
| `FETCH_RETRY` | `STOCK_FETCH_RETRY` > `[network].fetch_retry` | 2 | 抓取重试；**硬上限 3**（`:78-85`） |
| `FETCH_TIMEOUT` | `[network].fetch_timeout` | 20 | 抓取超时秒（`:86`） |
| `FF_FETCH_BUDGET` | `STOCK_FF_BUDGET` > `[network].ff_budget` | 25 | 单次资金流抓取总预算秒（`:91`） |
| `FF_BREAKER_FAILS` / `FF_BREAKER_COOLDOWN` | 同上 | 3 / 300 | 资金流熔断阈值与冷却（`:93-95`） |
| `ADMIN_EMAIL` / `ADMIN_PASSWORD` | `ADMIN_EMAIL`/`ADMIN_PASSWORD` > `[admin]` | 占位值 | 内置 super_admin 种子（`:107-108`） |
| `THS_SESSION_DIR/USERNAME/PASSWORD/LIMIT_CODES` | 环境 > `[ths]` | 空 | 同花顺 SDK；会**回写环境变量**供 thsdk 读取（`:111-124`） |

副作用：`config.py:98-104` 强制设置 `NO_PROXY=*` 并**删除** `http_proxy/https_proxy/...` 等代理环境变量（注释称本机 Clash 对东财域名不稳定），同时设置 `TQDM_DISABLE=1`。这一「改全局环境」的行为在 Go 里应改为显式传给 HTTP client 的 transport，而不是污染进程环境。

---

## 3. 数据库访问模式

### 3.1 引擎与连接池（`data/db.py`）

- 引擎为**懒加载单例** `_engine`（`db.py:37,190-195`），首次 `get_engine()` 时按 `DATABASE_URL` 构建。
- 统一使用 `QueuePool`（即使 SQLite 也不用 NullPool），理由写在 `db.py:129-137`：长任务数千次 `store.*` 调用，若每条新建连接，在 bind mount 上会偶发 `SQLITE_CANTOPEN`。
- 池参数（`db.py:138-144`）：`pool_size=10`、`max_overflow=20`、`pool_pre_ping=True`、`pool_recycle=3600`；SQLite 额外 `connect_args={"check_same_thread": False, "timeout": 30}`。
- 小内存自适应 `sqlite_budget()`（`db.py:108-122`）：读 `/proc/meminfo` 的 `MemAvailable`，<2048MB 时 page cache 16MB、池 5+10、mmap 64MB；否则 64MB、10+20、mmap 256MB。防止多连接页缓存叠加 OOM。

### 3.2 SQLite PRAGMA（`db.py:158-185`）

连接事件钩子里设置：`journal_mode=WAL`（仅设一次，持久化属性）、`synchronous=NORMAL`、`busy_timeout=30000`、`cache_size=-64000/-16000`、`mmap_size`（失败忽略）。非 SQLite 方言不设。

### 3.3 事务 scope

`conn_scope(commit=False)`（`db.py:202-225`）是唯一推荐的写事务上下文：正常 `commit`（可选），异常 `rollback` 后重抛，`finally` 关闭连接。注释（`:206-211`）记录了旧代码 42 个写函数里 34 个手写 `get_conn/commit/close`，遇脏行时 `close` 不执行 → 连接泄漏 + 持写锁 → 全站 `database is locked` 雪崩。

读路径多为 `conn = db.get_conn()` + `try/finally conn.close()`（如 `store.py:50-58,238-250`）。

### 3.4 Upsert 与语句缓存

`upsert` / `upsert_many`（`db.py:360-395`）对标 `INSERT OR REPLACE`，跨方言：

- SQLite/PostgreSQL：`ON CONFLICT(keys) DO UPDATE`；MySQL：`ON DUPLICATE KEY UPDATE`（`db.py:334-353`）。
- 冲突键默认取主键，可显式传 `conflict`（如 `game_step` 用唯一键）。
- 语句按 `(方言, 表, 冲突键, 列名元组)` 缓存，上限 1024 后整体清空（`db.py:317-357`）。**列名元组必须进 key**，否则列集不同的两行会共用语句写错列。
- `upsert_many` 先按「过滤后的列名集合」分组再 `executemany`，`chunk=800`；返回最后一批 Result，**不可读单行主键/rowcount**（`db.py:373-395`）。

### 3.5 方言兼容与迁移

- 方言差异集中在 `db.py`：建索引用 inspector 预检而非 `IF NOT EXISTS`（MySQL 不支持，`db.py:522-559`）；删索引/表/列都先 `has_*` 再执行。
- **没有版本化迁移（无 Alembic）**。迁移是「启动时幂等对齐」：`create_all` 建缺失表 → `migrate()` 补列（`_MIGRATE_ADD`，`db.py:398-436`）→ 删废弃索引/表/列（`:450-482,609-611`）→ `ensure_indexes()` 建热点索引（`:486-559`）→ `ANALYZE`（`:562-569`）。
- `meta` 表无 schema 版本号；数据库结构由代码「幂等收敛」，不可逆操作会先把行数打进日志（`db.py:641-672`）。

---

## 4. 数据表按业务域分组（`data/tables.py`）

所有主键列用 `String`（避免 MySQL TEXT 不能作主键），长文本用 `Text`。以下为实际存在的表；括号内为生产库实测行数（`backend/data/stock.db`，1.8GB）。

**行情核心 / 大表**
- `daily_kline`（**10,240,091 行**）：PK `(code,date)`，OHLCV+turnover+amount（`tables.py:159-170`）。索引 `idx_daily_kline_date`、`idx_daily_kline_date_amount`（`:174,486-490`）。
- `kline_year_stat`（`:183-190`）、`kline_year_code_cnt`（47,951 行，`:192-197`）：日线按年/票年的**物化汇总**，用于覆盖度与健康检查，避免全表 `GROUP BY substr(date,1,4)`。
- `market_amount`（`:210-216`）、`market_snapshot`（18,747 行，`:218-231`）、`stock_list`（5,574 行，`:233-239`）、`trade_calendar`（4,383 行，`:591-595`，PK `cal_date`，`is_open`）。

**涨停/情绪池**
- `limit_up_pool`（22,340 行，`:13-32`）、`break_pool`（`:104-120`）、`limit_down_pool`（`:142-157`）、`cb_volume_pool`（`:122-140`）、`yesterday_zt_perf`（`:34-50`）。

**板块资金流**
- `sector_fund_flow`（11,233 行，`:241-262`）、`sector_fund_flow_cls`（`:267-288`，财联社降级源，独立主键因 code 体系不同）、`ff_cyb_weight`（`:646-655`）、`ff_amount_top`（`:657-669`）、`stock_industry`（`:675-680`）。

**策略 / 回测**
- `strategy_pick_perf`（6,826 行，`:52-86`）：PK `(signal_date,strategy,code)`，含毛/净收益、T+1/T+2 四价、`untradable`、`pending_reason`、`status`。三个复合索引见 `:495-503`。
- `pick_perf_snapshot`（`:91-102`，跑批留痕，区分「跑过但空仓」与「没跑」）、`backtest_runs`（`:199-208`）。

**游戏 / 组合**
- `game_session`/`game_step`/`game_trade`/`game_bar`（`:290-360`）、`portfolio`/`portfolio_position`/`portfolio_trade`/`portfolio_nav`（`:493-545`）。

**涨停跟踪**
- `track_pool`（2,105 行，`:547-586`，唯一键 `(code,zt_date)`，单列 `status` 索引）、`track_daily`（4,195 行，`:597-618`，复合主键 `(track_id,date)`，**无外键**）。

**其他**
- `hot_rank_snapshot`（83,298 行，`:362-378`，PK `(snap_ts,source,code)`）、`call_auction_snapshot`（37,055 行，`:382-401`）、`call_auction_daily_stat`（`:406-415`）、`watchlist`/`watchlist_group`/`watchlist_group_item`（`:453-491`）、`diary`（`:620-638`）、国家队 `nt_*` 系列（`:686-817`）。

**用户/认证/meta（重点）**
- `users`（2 行，`tables.py:426-441`）：PK `id`，`username`/`email` 各有唯一约束，`role`、`status`、`password_hash`、`is_builtin`。
- `auth_session`（7 行，`:444-451`）：PK `token_hash`（只存 sha256），`user_id`、`expires_at`、`created_at`，索引 `idx_auth_session_user`。
- `meta`（443 行，`:418-422`）：KV 表，承载 **fetch 幂等标记**（`fetch:{kind}:{date}`）、回补开关等，是调度器幂等的核心依赖。

> 差异（待确认）：生产库中存在 `cls_industry_board_snapshot`，`tables.py` 未定义；`ALL_TABLES`（`tables.py:819-836`）也未列出 `call_auction_daily_stat`（但 `create_all` 用的是 `meta`，不受 `ALL_TABLES` 影响）。迁移 Go 时应以「实际库结构」为准做一次核对。

---

## 5. store.py 关键查询能力（按函数簇）

`store.py` 共 3372 行、约 170 个函数，是数据访问门面。按簇归纳：

- **初始化 / meta**：`init_db`（`:34-42`）、`get_meta/set_meta`（`:45-62`）、`set_fetch_meta/get_fetch_meta`（`:1833-1838`，键 `fetch:{kind}:{date}`）。幂等标记全靠这一簇。
- **池数据**：`save_*_pool`、`pool_exists`（`:205-218`，表名从白名单字典取，防注入）、`get_pool`（`:221-235`）。
- **日线**：`get_kline`（`:238-250`）、`get_kline_last_date/before`（`:253-275`）、`delete_kline_year`（`:278-292`，删后失效统计并重算汇总）、`get_kline_dates`（`:295-314`）、`refresh_kline_year_stat`（`:317-364`）、`kline_year_code_counts`（`:367-402`，空表时自动重算兜底）、`_recent_closes`/`kline_recent_ma`/`kline_recent_pct`（`:432-` 避免全历史 `SELECT *`）。
- **快照 / 板块流**：`save/get_snapshot`、`latest_snapshot_by_codes`（`:605`）、`save_sector_flow`/`get_sector_flow_window`/`get_sector_history`（`:636-748`，按 `source` 选表 `em`/`cls`）。
- **股票列表**：`save_stock_list`（`:749`，一次 5000+ 行 upsert）、`get_stock_list`、`stock_name_map`、`search_stock_list`（`:766-820`）。
- **游戏**（`:823-990`）、**组合**（`:992-1162`）：会话/步骤/成交/净值 CRUD。
- **交易日历**：`trading_dates`（`:1191-1204`，**来自 limit_up_pool**，不是日历）、`is_trading_day`（`:1207-1217`，未收录返回 None）、`trading_days_between`（`:1220-1240`，半开区间）、`prev_trading_day`、`recent_trading_days`（`:1243-1276`）。两套「交易日」语义必须区分。
- **选股绩效**：`upsert_pick_perf`、`list/count/summary/overlap`、`pending_*`（`:1281-1700`）。
- **节假日 / 日历年**：`holiday_length_within`、`get_calendar_year`、`next_open_days`、`save_trade_calendar`、`calendar_year_exists`（`:1702-1829`）。
- **涨停跟踪**：`add_track_pool`、`get_track_pool`、`update_track_pool`、`purge_track_dead`（`:2053-2130`，三类互斥判据：终态 / 超期 / 空头排列且 `days>=4`，先删明细再删主表）、`save_track_daily`、`track_summary`。
- **日记**（`:2236-2384`）、**热榜**（`:2386-2540`，含 `prune_hot_rank_snapshot`）、**自选与分组**（`:2542-2992`，含批量导入）。
- **资金趋势榜单**：`save_ff_cyb_weight`/`save_ff_amount_top` 配合 `_prune_ff_rank`（`:2995-3009`）——只 upsert 不删会残留掉榜行，导致名次变化/新进判断错误。
- **竞价快照**：`save_call_auction_snapshot`（`:3197-3209`，5500 行必须 `upsert_many`）、按日汇总 `call_auction_daily_stat`（`:3273-`）、`prune_call_auction_snapshot`（`:3356`）。

---

## 6. 缓存设计（`cache.py`）

- **客户端**：硬编码 `127.0.0.1:6379 db0`，`decode_responses=True`，连接/读超时均 2s（`cache.py:60-67`）。无连接串配置项（待确认是否需要）。
- **熔断 / 冷却**：探活或读写失败即 `_trip_breaker`，丢弃客户端并进入 `_RETRY_AFTER=30s` 冷却，期间直接查库，不再 ping（`cache.py:26-41,44-74`）。这是为了避免 Redis 挂掉时每个请求赔上 2s 超时。
- **single-flight**：按 key 的锁表 `_key_locks`，带引用计数，归零即删，防止 key 空间无限增长与「释放时删掉别人正在等的锁」（`cache.py:30-33,91-120`）。未命中时只放一个线程执行 `factory()`，其余等待后复用（`:139-152`）。
- **Key 规则**：`{prefix}:{module}/{func}:{md5(json(kwargs))[:12]}`（`cache.py:77-88`）。模块名放在前缀段以便按模块失效；用 `/` 而非 `.` 以配合 `SCAN`。
- **关键缺陷**：key 只含 `kwargs`，**位置参数不入 key**（`cache.py:155-164` 注释已明确警告）——调用方式一变就 miss，甚至不同语义调用撞同一 key 返回错数据。Go 迁移应改为对完整参数签名做规范化哈希。
- **TTL**：从 5s（实时行情/自选）到 86400s（交易日历），共 18 处 `@cached`，300s 最常见（见全仓 grep 统计）。
- **失效**：`invalidate_prefix(prefix)` 用 `SCAN prefix*` + 边界字符过滤（`/` 或 `:`），每 500 个批量 `DELETE`（`cache.py:177-206`）。调用点如 `api:cb_volume`（`scheduler.py:789`）、`api:review`、`bf`（`backfill_admin.py:101,163,262`）。无 TTL 以外的主动写穿策略。

---

## 7. 鉴权 / 会话 / 权限模型（`security.py` + `routers/auth.py`）

- **角色**：内置 `super_admin/admin/viewer`，权限用代码常量 `ROLE_PERMISSIONS` 映射，**不建 roles/permissions 表**（`security.py:64-68`）。`viewer` 仅 `data:read`、`reports:read`；`admin` 除 `user:manage` 外全有；`super_admin` 全有。
- **权限点**（9 个，`security.py:34-44`）：`user:manage,data:read,data:write,pick:run,game:play,portfolio:write,watchlist:write,diary:write,reports:read`。
- **密码**：标准库 `pbkdf2_hmac("sha256")`，20 万次，格式 `pbkdf2_sha256${iters}${salt_hex}${hash_hex}`，校验用 `hmac.compare_digest`（`security.py:101-117`）。刻意不引入 bcrypt/passlib。
- **会话**：`secrets.token_urlsafe(32)` 下发，库中只存 sha256，7 天过期（`security.py:31,120-125,289-298`）。登出/删用户即删会话（`:257-260,301-305`）。
- **遗留令牌**：`LEGACY_TOKEN = sha256("ffs::admin::{ADMIN_EMAIL}::{ADMIN_PASSWORD}")`，识别为虚拟 super_admin，**不可吊销**（`security.py:70-74,170-183`）。这是为旧 localStorage 平滑过渡的明确取舍。
- **主体解析**：`resolve_token` 先比 legacy，再查 `auth_session`（校验过期）→ `users`（校验 `status=active`）→ `_principal_of`（未知角色降级 viewer，`security.py:155-194`）。
- **请求门禁**：`Authorization: Bearer <token>`（亦接受裸 token），`require_perm(perm)` 401（未登录）/403（无权限）（`auth.py:20-42`）。`require_super_admin = require_perm("user:manage")`（`auth.py:53`）。
- **登录**：`POST /api/auth/login` 用 username 或 email 查找，成功建会话并更新 `last_login_at`（`auth.py:78-91`）；`/me` 无 token 返回 guest（`:100-106`）。
- **种子**：`init_super_admin` 仅在 `users` 为空时用 config 管理员建内置 super_admin（`security.py:129-146`），`is_builtin=1` 的行被保护不可删/降权。

---

## 8. 后台调度器（`scheduler.py`，7 组）

所有时间均按东八区 `_CN` 计算；幂等依赖 `meta` 表的 `fetch:{kind}:{date}` 标记。

| 线程 | 触发时间 | 职责 | 幂等 / 并发风险 |
|---|---|---|---|
| **daily** (`:522-564`, 任务 `:260-451`) | 交易日 15:25 起，每 300s 检查 | 日更：`ensure_pool_date` 门禁 → 秒级组（补池 10 天、成交额+回补、快照、板块资金、资金榜、跟踪入池、支撑位修复、昨涨停表现）→ 相关票日线 → 组合净值 → 全市场日线增量 → `track.refresh_all` → `purge_track_dead` → `pick_perf.run_recent` → 孤儿 pending 兜底 → 重算按年汇总 → WAL checkpoint → 健康检查 → 写 `daily` 标记 | 门禁失败当天重试（`_RETRY_SEC=900`，最多 3 次，只补秒级组，`:34-36,541-553`）；`force` 跳过已完成门禁。ThreadPoolExecutor(4)，日线每批 50（`:25-31,77-87`）。失败不写标记以允许重进 |
| **hot_rank** (`:579-632`) | 9:55–22:30，每 25 分钟（`minute%25<3`） | 三平台热榜快照；顺带按自然日清理热榜快照与竞价快照（meta 门禁） | 该 25 分钟档已存在则跳过（`:619-623`）；清理与抓取成功与否解耦 |
| **proxy** (`:647-668`) | 每 30 分钟检查 | 超过 6h 未刷新则重拉 socks5 cn 节点 | 刷新时间戳判据 |
| **backfill** (`:690-752`) | 每 5s 轮询 | `meta history_backfill=="1"` 时按年正序回补，完成后置 `0` | 开关 + 每年完成标记；`bf.pending_years` |
| **nt_sync** (`:817-854`) | 02:00–02:05 | 国家队日线增量 + 基本面刷新 + 引擎重算 | `nt_daily_sync` 当日标记 |
| **auction** (`:865-895`) | 交易日 09:26–09:29，每 20s | 集合竞价快照（免费源只在瞬间有效） | `call_auction:<date>` 成功才写；覆盖率/失败批进日志 |
| **cb_rescan** (`:765-807`) | 01:00 后，每 300s | 对最近已收盘交易日重扫可转债放量（45 日窗口） | 按被扫交易日写 `cb_volume_rescan`，最多 3 次；成功后 `invalidate_prefix("api:cb_volume")` |

**主要风险**：① 全部依赖进程内线程与 `meta` 标记，多实例部署会重复执行（SQLite 单写者只串行化写入，不阻止重复抓取）；② 日更耗时 20 分钟以上，与 API 读写共用连接池；③ 重试只针对秒级组，重活失败靠次日增量，需保留该语义；④ 无关闭信号，Go 需自行处理正在运行的批任务。

---

## 9. 迁移到 Go 的风险、必须保留的行为、建议包划分

### 9.1 必须保留的行为
1. **响应信封** `{code,message,data}`，分页 `data.items + data.pagination{page,page_size,total,pages}`（`responses.py:16-34`）；错误映射：带 `status_code/detail` 的异常原样透出，校验错 422，其余 500 且不回传堆栈（`responses.py:37-71`）。
2. **SQLite 运行参数**：WAL、`busy_timeout=30000`、`synchronous=NORMAL`、按可用内存收敛 page cache/mmap/池（`db.py:108-185`）。否则大库+并发会 OOM 或锁雪崩。
3. **跨方言 upsert 语义**与「冲突键默认取主键」的约定（`db.py:360-370`）。
4. **meta 幂等键格式** `fetch:{kind}:{date}` 及已有标记（换系统后旧标记仍需被识别，否则会重复跑一天）(待确认是否要兼容)。
5. **交易日两套语义**：`trading_dates()`（有池数据）与 `trade_calendar`（真实开市）不可混用（`store.py:1191-1240`）。
6. 金额/价格为浮点（Python `Float`/`REAL`），迁移时不要擅自改为 decimal 而不对齐前端与历史数据（`tables.py` 全表如此）。
7. **认证兼容**：PBKDF2 格式、sha256 存 token、7 天过期、`LEGACY_TOKEN` 虚拟超管（`security.py`）。
8. **Redis key 规则与 TTL**（若要与旧实例共享缓存）；至少 `invalidate_prefix` 的前缀语义要一致（`cache.py:77-206`）。
9. **调度时间窗与重试节奏**（`scheduler.py` 各常量）。
10. **时区**：所有时间戳字符串按东八区，`YYYYMMDD`/`YYYY-MM-DD HH:MM:SS` 格式（`store.py:16-18`、`main.py:260`）。

### 9.2 风险
- **无版本化迁移**：新库靠 `create_all`，旧库靠幂等对齐（`db.py:596-678`）。Go 若引入版本化迁移，必须先对现有生产库（1.8GB、含未登记的 `cls_industry_board_snapshot`）做基线核对，否则会重复建表或漏迁移。
- **大表性能**：`daily_kline` 实测 1,024 万行（`db.py:44` 注释仍写 700 万，已过时）。全表 `GROUP BY substr(date,1,4)` 只在物化汇总时跑（约 7s），高频查询必须走索引。
- **SQLite 单写者 + 多 daemon 线程**：Go 的 goroutine 并发更高，必须沿用连接池上限与 `busy_timeout`，并避免在事务内做网络调用。
- **动态 SQL 表名**：`store.py` 有多处以白名单字典拼表名（`:29-31,205-235,2995-3009`），Go 必须同样白名单，禁止拼接外部输入。
- **全局副作用**：`config.py:98-104` 改进程代理环境变量，Go 应改为按 client 配置。
- **位置参数不进缓存 key**（`cache.py:155-164`）是现存隐患，Go 重建缓存层时应修复，但要接受一次缓存全失效。
- **浮点与 NULL 语义**：`None`/NULL 在聚合（如 `AVG(n_*)`、`COALESCE(untradable,0)`）里有业务含义（`health.py:143-191`），Go 需用 `sql.Null*` 或指针谨慎映射。
- **主键全为 String**：MySQL 下长度与排序规则敏感；若目标仍以 SQLite 为主则风险较低。
- **并发一致性**：`upsert_many` 返回 Result 不可读行数，任何依赖 `rowcount` 的 Go 实现都要与调用方语义对齐。

### 9.3 建议的 Go 包划分（Echo v5 项目）
```
cmd/onedaygo/              # 入口：加载配置、起 HTTP、起调度、优雅关闭
internal/config/           # TOML + 环境变量优先级，显式校验；不污染进程环境
internal/platform/db/      # 打开 sqlite/mysql/pg、PRAGMA、连接池、事务 scope
internal/platform/db/migrate/  # 版本化迁移 + 对现有库的基线核对
internal/platform/cache/   # Redis 客户端、熔断、single-flight、按前缀失效
internal/store/            # 按业务域拆的仓储（market、pool、pickperf、track、user、diary、watchlist、auction、ff）
internal/auth/             # 密码、会话、Principal、权限点与中间件
internal/scheduler/        # cron/定时循环 + meta 幂等锁 + 优雅取消
internal/http/             # Echo handler、router、middleware（requestid/recover/cors/auth）
internal/http/response/    # 统一信封与错误映射
internal/metrics/          # 健康检查与可观测性
```
领域服务（`pick_perf`、`track`、`fundflow` 等）单独放 `internal/<domain>/`，依赖 `internal/store` 接口而不是直接拼 SQL；`daily_kline` 等大表的所有扫描型统计继续走物化汇总表，不在热路径上做全表聚合。

---

### 附：待确认清单
1. `cls_industry_board_snapshot` 由谁创建、是否仍需保留。
2. 是否要求 Go 与 Python 实例共享 Redis 缓存和 `meta` 标记（决定兼容成本）。
3. 目标生产库仍是 SQLite 还是要真正切换 MySQL/PostgreSQL（决定方言兼容的实现深度）。
4. `_DRIVER`（`db.py:39`）是否还有实际使用点。
5. 是否需要保留 `LEGACY_TOKEN` 兼容窗口及其期限。
