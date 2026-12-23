# 迁移进度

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


## 2026-12-21（第一百三十轮：状态盘点）

- K-037 / K-038 / K-039 已修复并复跑验证，移入「已解决」。
- K-003 更新：三种方言运行时已支持；应用内备份仍仅 SQLite。
- 剩余为已接受决策与可选的完整数据回归。


## 2026-12-21（第一百二十九轮：P4 MySQL 目标验证 + P5 CI 矩阵）

### 已完成

- **`cmd/migrate-db` 的 MySQL 目标验证**（真实 MySQL 8）：
  - `完成：49 张表，共处理 4 行`、`校验通过：所有表行数一致`；
  - 目标库 `meta=2`、`watchlist=1`、`limit_up_pool=1`；
  - 中文 `浦发银行` 正确（utf8mb4）；
  - 重复执行仍为 2/1/1（幂等）。
- **CI 方言矩阵** `.github/workflows/db-matrix.yml`：
  - GitHub service 容器启动 PostgreSQL 16 与 MySQL 8；
  - 跑 SQLite 全量测试 + PG/MySQL 集成测试（`PG_TEST_DSN` / `MYSQL_TEST_DSN`）。
- **备份说明**：非 SQLite 部署用 `pg_dump` / `mysqldump`，已写入 `deployment.md`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 通过（45 个测试包）。
- 工作流 YAML 通过解析校验。


## 2026-12-21（第一百二十八轮：数据迁移工具 P4）

### 已完成

- **`cmd/migrate-db`**：
  - `-from`（SQLite）/ `-to`（PostgreSQL/MySQL）/ `-batch` / `-migrate` / `-verify` / `-tables`；
  - 目标库自动执行方言迁移；
  - 流式读取源表，按批事务写入；
  - 冲突时跳过（`ON CONFLICT DO NOTHING` / `ON DUPLICATE KEY UPDATE`），可断点续传、可重复执行；
  - 完成后逐表校验行数。
- 修正 `sqlite` URL 解析：`sqlite:///rel.db` 为相对路径，`sqlite:////abs.db` 为绝对路径；
  源库不存在时直接报错，不再静默创建空库。

### 验证（真实 PostgreSQL 16）

```
完成：49 张表，共处理 4 行
校验通过：所有表行数一致
目标库：meta=2  watchlist=1  limit_up_pool=1
再次执行（幂等）：仍为 meta=2  watchlist=1  limit_up_pool=1
```

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（45 个测试包）。


## 2026-12-21（第一百二十七轮：三库回归复跑，26/30 一致）

### 修复后结果

```
OK 26 · DIFF 4 · ERR 0
```

已修复并验证：
- MySQL 数值列不再变字符串（K-037）；
- `pick-perf/summary` 在 PG/MySQL 下 200（`both` 保留字 + 并列顺序，K-038）；
- `pick-perf/rows` 排序稳定且统一 NULL 语义（K-039）；
- `admin/backfill` MySQL 200（`key` 引用，同时保留 `PRIMARY KEY` 等关键字）；
- MySQL 中文不再乱码（`charset=utf8mb4` + 以 utf8mb4 重新导入）。

剩余 4 项均为回归口径问题，不是代码缺陷：
| 接口 | 差异 | 原因 |
|---|---|---|
| `/api/users` | 行数 2 vs 1 | 为避免与种子管理员冲突，回归未导入 users 表 |
| `/api/cb-volume/pool`、`/api/zengzt/pool` | `as_of` 不同 | 回归期间服务按需抓取了新浪交易日历并写入 SQLite 副本，三库数据不再一致 |
| `/api/auction/snapshot` | `market_env.amount` 一侧为 null | 1000 行子集下的数据差异 |

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（45 个测试包）。

### 结论

- 方言层 P1~P3 完成；三库在相同数据下接口一致。


## 2026-12-21（第一百二十六轮：三库 1000 行回归）

### 方法

- 生产库裁剪为每表 ≤1000 行的子集；
- SQLite 直接使用子集库；PostgreSQL / MySQL 由服务建表后导入同一批 24195 行数据；
- 对 30 个只读接口逐一请求，深度比较 JSON（数值容差 1e-6，类型差异单独报告）。

### 结果

```
OK 18 · DIFF 9 · ERR 3
```

发现的问题：

| 现象 | 根因 | 处理 |
|---|---|---|
| MySQL 中文乱码（如「航天发展」） | 连接/导入字符集不是 utf8mb4 | 已在 DSN 强制 `charset=utf8mb4`（导入时也需 `--default-character-set=utf8mb4`） |
| `admin/backfill` MySQL 500（`near 'key = ?'`） | `key` 是 MySQL 保留字 | 已在重写层把 `key` 加入保留字引用，并避免误引用 `ON DUPLICATE KEY` |
| `auction/history` PG 500 | `ROUND(double precision, int)` 不存在 | 改为 `ROUND(CAST(AVG(...) AS DECIMAL(20,4)), 2)` |
| MySQL 数值变字符串（`id`、`avg_vol_ratio`） | MySQL 文本协议返回 []byte | K-037 待处理 |
| `pick-perf/summary` PG/MySQL 500 | 待定位（PG 语法错误、MySQL 语法错误） | K-038 待处理 |
| `pick-perf/rows` `close_1` 差异 | 疑似并列排序 | K-039 待处理 |
| `users` 数量不同 | 回归时未导入 users（避免与种子管理员冲突） | 测试口径，不是缺陷 |

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（45 个测试包）。
- MySQL 重写单测新增 `key` 保留字与 `ON DUPLICATE KEY` 断言。


## 2026-12-21（第一百二十五轮：方言层 P3 · LIKE 收尾）

- 新增 `Dialect.ILike`：SQLite/MySQL 用 `LIKE`，PostgreSQL 用 `ILIKE`。
- 替换用户可见的模糊搜索：日记标签、自选代码/名称、国家队机构/代码/名称。
- 日期前缀匹配（`date LIKE '2026%'`）保持 `LIKE`（纯数字，大小写无影响）。
- `go test ./...`：45 个测试包全部通过。

### P3 结论

- 方言差异处理完成：占位符、Upsert、`INSERT OR REPLACE`、字符串拼接、保留字、大小写模糊匹配、自增主键返回。
- PostgreSQL 与 MySQL 均已在真实容器中启动服务并完成登录与自选读写。
- 唯一剩余：带真实数据的完整页面级回归（非阻塞，需要先把生产数据导入目标库，属 P4）。


## 2026-12-21（第一百二十四轮：方言层 P3 收尾 · 保留字）

### 已完成

- **MySQL 保留字自动引用**：驱动层在改写 SQL 时给 `rank`、`rows` 加反引号
  （扫描时跳过字符串、反引号标识符与注释；`rank_chg` 这类前缀不误伤）。
- MySQL 方言 DDL 本就已对所有标识符加反引号。
- PostgreSQL 使用双引号时无保留字冲突（`rank`/`rows` 在 PG 均为非保留字）。

### 验证（真实 MySQL 8 容器）

`TestMySQLIntegration` 新增：
- 建含 `rank`、`rows` 列的表；`INSERT INTO ptest2(rank, rows) VALUES(?, ?)`；
- `SELECT rank, rows FROM ptest2 WHERE id = ?` 读回 3/4。

单元测试覆盖：
```
SELECT * FROM t ORDER BY rank, rows DESC → ORDER BY `rank`, `rows` DESC
SELECT rank_chg, my_rank FROM t        → 不变
SELECT 'rank', `rank`, rank -- rank   → 只引用裸 rank，字符串/已引用/注释不变
```

- `go test ./...`：45 个测试包全部通过（SQLite 无回归）。

### P3 状态

- ✅ 核心完成：统一 SQL 改写、`||`、`LastInsertId`、保留字；两种数据库真实启动服务 smoke 通过。
- 剩余：`LIKE` 大小写差异与完整页面级回归（非阻塞）。


## 2026-12-21（第一百二十三轮：方言层 P3 · 两种数据库真实运行）

### 已完成

- **`LastInsertId` 方言化**：新增 `Store.insertID` 与 `database.InsertReturningID`
  （PostgreSQL 走 `RETURNING id`，SQLite/MySQL 走 `LastInsertId`）；
  改造 7 个 store 文件与鉴权仓储（`SetDialect` 注入）。
- **MySQL 冲突语法统一改写**（上一轮）：`ON CONFLICT` → `ON DUPLICATE KEY UPDATE`、
  `INSERT OR REPLACE` → `REPLACE`。
- **PostgreSQL schema 修正**：单列整数主键由 `INTEGER` 改为 `SERIAL`
  （SQLite 的 `INTEGER PRIMARY KEY` 隐含 rowid 自增，PG 必须显式序列）。

### 真实运行验证（空库）

| 数据库 | 启动 | 管理员种子 | 登录 | 自选写入 | 自选读取 |
|---|---|---|---|---|---|
| PostgreSQL 16 | ✅ | ✅ | ✅ | `id=1` | ✅ |
| MySQL 8 | ✅ | ✅ | ✅ | `id=1` | ✅ |

PostgreSQL 上 `add_price` 为 `10.86`（腾讯行情），MySQL 返回字符串 `"10.86"`（驱动类型差异，JSON 数值语义相同）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...`：45 个测试包全部通过。

### 未完成（P3 收尾）

- 保留字查询审查（`rank` 等）、`LIKE` 大小写差异、完整页面在两种库上的回归。


## 2026-12-21（第一百二十二轮：方言层 P3 · 统一 SQL 改写）

### 已完成

- **驱动层统一改写**：
  - PostgreSQL：`?` → `$n`；
  - MySQL：`ON CONFLICT … DO UPDATE` → `ON DUPLICATE KEY UPDATE … VALUES()`，
    `INSERT OR REPLACE` → `REPLACE`，`INSERT OR IGNORE` → `INSERT IGNORE`。
  - 因此 store 里 15+ 处直接写死的冲突语句无需逐处修改。
- **`Dialect.Concat`**：SQLite/PG 用 `||`，MySQL 用 `CONCAT(...)`；
  `pick_perf` 的 `signal_date || ':' || code` 已改为方言表达式。
- 重写包装器泛化为 `rewriteDriver`（同一套 Conn/Stmt 包装，不同改写函数）。

### 验证（真实 MySQL 8 容器）

`TestMySQLIntegration` 除迁移/泛型 Upsert/LastInsertId 外，新增：
- 直接执行 `INSERT … ON CONFLICT(k) DO UPDATE SET v = excluded.v` → 重复写入后取到最新值；
- 直接执行 `INSERT OR REPLACE` → 值被覆盖。

- `go test ./...`：45 个测试包全部通过（SQLite 无回归）。

### 未完成（P3 剩余）

- PostgreSQL 的 `LastInsertId` 调用点（8 个文件，需改用 `RETURNING` 或按唯一键回查）。
- 保留字查询审查（`rank` 等）、`LIKE` 大小写差异、完整应用在 MySQL/PG 上的回归。


## 2026-12-21（第一百二十一轮：数据库方言层 P2 · MySQL）

### 已完成

- **MySQL 方言迁移集**：`scripts/gen_mysql_schema.py` 从 SQLite 基线生成：
  - 所有标识符加反引号（`rank`/`status`/`date` 等）；
  - `REAL`/`FLOAT` → `DOUBLE`；无长度 `VARCHAR` → `VARCHAR(191)`；
  - 主键/唯一键/索引或带默认值的 `TEXT` → `VARCHAR(191)`（MySQL 不能直接索引 TEXT）；
  - 单列整数主键 → `AUTO_INCREMENT`；行内 `INTEGER PRIMARY KEY AUTOINCREMENT` 同步处理；
  - 双引号标识符 → 反引号。
- **运行时**：`OpenTarget` 支持 MySQL（`go-sql-driver/mysql`，`parseTime=true`），
  bootstrap 按 URL 前缀选择驱动与迁移集。
- **迁移执行器**：`schema_migrations` 改为 `VARCHAR(191)` 主键（三方言通用）。
- `migrations.MySQL` 嵌入子文件系统。

### 验证（真实 MySQL 8 容器）

- 方言迁移集建库：49 张表全部成功。
- 集成测试（`MYSQL_TEST_DSN` 开启，默认跳过）：
  - `MigrateDialect` 在空库建成 49 表；
  - Upsert（`ON DUPLICATE KEY UPDATE`）重复写入后取最新值；
  - `InsertReturningID` 走 `LastInsertId` 返回正数。
- `go test ./...`：45 个测试包全部通过（SQLite 无回归）。

### 未完成（P3+）

- 应用全量运行在 MySQL/PG 上的 SQL 兼容性审查（保留字、`||`、`LIKE`、`LastInsertId` 调用点）。


## 2026-12-21（第一百二十轮：数据库方言层 P2 · PostgreSQL）

### 已完成

- **驱动与连接**：`database.ParseURL` 支持 sqlite / postgres / mysql 连接串；
  `OpenTarget` 按方言打开（PostgreSQL 用 pgx）。
- **占位符重写驱动**：包装 pgx 驱动，把 `?` 改写为 `$n`（跳过字符串、标识符、行注释），
  现有 66 个文件的 SQL 无需改动。
- **方言迁移集**：`scripts/gen_pg_schema.py` 从 SQLite 基线生成 `migrations/postgres/`
  （REAL/FLOAT → DOUBLE PRECISION，`INTEGER PRIMARY KEY AUTOINCREMENT` → `SERIAL PRIMARY KEY`）。
- **迁移执行器**：`MigrateDialect`，按方言选择表存在性查询；
  PostgreSQL 下逐条执行（扩展协议不支持多语句），并实现引号/注释感知的语句拆分。
- **启动装配**：`STOCK_DATABASE_URL=postgres…` 时自动切到 PostgreSQL 驱动与迁移集。

### 验证（真实 PostgreSQL 16 容器）

- 方言迁移集建库：49 张表全部成功。
- 集成测试（`PG_TEST_DSN` 开启，默认跳过）：
  - `MigrateDialect` 在空 schema 上建成 49 表；
  - `?` 占位符在 PostgreSQL 下可执行；
  - Upsert（`ON CONFLICT`）重复写入后值为最新；
  - `InsertReturningID` 走 `RETURNING id` 返回正数。
- `go test ./...`：45 个测试包全部通过（SQLite 无回归）。

### 未完成

- MySQL 运行时（驱动、方言迁移集、保留字与 TEXT 主键处理、容器验证）。


## 2026-12-21（第一百一十九轮：数据库方言层 P1）

### 已完成

- `platform/database/dialect.go`：
  - `Dialect` 接口（`Rebind` / `UpsertSuffix` / `QuoteIdent` / `TableExistsQuery` /
    `SupportsReturning` / `BackupStrategy`）；
  - SQLite / MySQL / PostgreSQL 三种实现；
  - PostgreSQL 的 `?`→`$n` 重写器：跳过单引号字符串、双引号标识符与 `--` 行注释，
    并处理 `''` / `""` 转义。
- `InsertReturningID`：SQLite/MySQL 用 `LastInsertId`，PostgreSQL 用 `RETURNING id`。
- `store.Store` 持有方言（默认 SQLite，由 bootstrap 注入）；
  `upsertGrouped` 改用 `Dialect.UpsertSuffix`，15 处冲突写入自动获得方言差异。
- 文档：`docs/architecture/database-dialects.md`（D-030）。

### 验证

- `go test ./internal/platform/database/`：6 组方言测试全部通过
  （Rebind 引号/注释、Upsert 三方言、QuoteIdent 转义、能力矩阵、ReturningID）。
- `go test ./...`：45 个测试包全部通过（SQLite 行为未变）。

### 未完成（P2+）

- 驱动选择与连接池、三份迁移集、标识符审查、数据迁移工具、备份与 CI 矩阵。


## 2026-12-21（第一百一十八轮：游戏当日分时，交易时段复验）

- 时间：2026-12-23 13:5x（北京时间，下午交易时段）。
- 操作：登录 → `/game` → 模式切「当日分时」→「开始训练」。
- 结果：任务成功，无错误提示，图表渲染，进度「已预测 0/0 · 总 30 根」。
- 此前盘前验证失败（腾讯分时 501/502）属时段限制；本轮补验通过。


## 2026-12-21（第一百一十七轮：K-021 / K-015）

### K-021

- 新增 `TestIndexAmountIntegration`（默认 Skip，`TDX_INTEGRATION=1` 才运行）。
- 实测：连接真实行情服务器，近 14 天内取到上证指数 20261222 成交额
  **644,187,422,720 元（约 6441.87 亿）**。

### K-015

- 用迁移脚本生成新库，与实际生产库逐表比对：
  - 生产库 48 表，新库 49 表；
  - 只在生产库：无；
  - 只在新库：`call_auction_daily_stat`（0002；原 Python 启动时 `create_all` 会补建）；
  - **列差异 0，索引差异 0**。
- 结论：基线已与实际库一致；`cls_industry_board_snapshot` 本就在基线里，
  只是 `tables.py` 未登记。

### 验证

- `go vet ./...` 通过；集成测试在真实行情下 PASS。


## 2026-12-21（第一百一十六轮：K-004 剩余三项对照）

### 结果（同库副本，Python 容器 vs Go 服务）

| 对照 | 结果 |
|---|---|
| 回测逐笔（20261127~20261204, stock-skill） | 68/68 笔完全一致；信号 180、跳过 112 一致 |
| 跟踪状态流转（全池 refresh） | 2105 行 0 差异（updated 47、ready 0 一致） |
| 国家队分析整表 | 11719 行 0 差异；置信分布 B9655/C2055/D9 一致 |

### 修复与记录

- 回测 `exit_reason` 文案对齐 Python（`盘中止损(-5.0%)`、`跳空击穿止损(开盘价9.4)`）。
- **K-036（新）**：Python `compute_metrics` 中循环变量 `pnls` 遮蔽交易列表，
  导致 `avg_pnl` 使用最后一天样本（-0.28）；Go 返回正确值 2.01。待你确认保留哪个。

### 验证

- `go test ./...`：45 个测试包全部通过。


## 2026-12-21（第一百一十五轮：K-001 tdx 适配器离线测试）

### 已完成

- tdx 适配器重构：
  - 抽出 `marketClient` 小接口（代码表、批量行情、日 K、日 K 区间、指数区间、关闭）；
  - `Provider` 持有接口 + 可注入的 `dial`，`conn()` 仍保证只拨号一次。
- 离线测试（Fake client）覆盖：
  - 交易所代码映射与不支持交易所报错；
  - 行情字段（昨收/高/成交额）与错误传播；
  - 日 K 与非法范围；
  - 区间日 K 的日期过滤；
  - 指数成交额命中与缺失日期；
  - 拨号复用、失败、关闭与重复关闭。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（45 个测试包）。


## 2026-12-21（第一百一十四轮：可转债列表第三级 + akshare Go 库评估）

### 评估

- `github.com/BlakeLiAFK/akshare`：MIT，491 个 Go 文件、约 8.2 万行，Go 1.24+；
  README 明确「接口名、返回类型与覆盖范围与 Python 版不完全一致」。
- 其中 `bond.BondZhCovInfoTHS` 对应的正是我们要的第三级兜底（同花顺数据中心
  `data.10jqka.com.cn/ipo/kzz/` 的 JSON）。
- 结论：**该端点不需要引入整库**（会带来 goja / excelize / gota / resty / gjson 等依赖），
  用标准库移植同一端点即可；该库作为参考与更复杂场景的备选（D-028）。

### 已完成

- 新增 `marketdata/thsweb`：同花顺可转债列表网页端点（代码/简称/上市日期/正股）。
- 可转债列表降级链补齐三级：东财 clist → 东财 datacenter → **同花顺网页**。
- 过滤口径与原实现一致：仅沪深转债、需有正股、上市日期不能为空/None/nat/nan。

### 验证

- `go build ./...`、`go vet ./...`、`go test ./...` 全部通过（44 个测试包）。


## 2026-12-21（第一百一十三轮：可转债列表 datacenter 兜底）

### 已完成

- 可转债列表降级链补上第二级：
  - 东财 clist `b:MK0354`（主源）→ **东财 datacenter-web `RPT_BOND_CB_LIST`**（对应 akshare `bond_cb_list_em`）；
  - 同花顺第三级仍不可用（D-018）。
- datacenter 解析与原 akshare 口径一致：
  - 仅保留 `11/12` 开头的沪深转债且有正股；
  - 上市日期为空 / `None` / `nat` / `nan` 的剔除；
  - 无现价或现价 ≤0 的剔除；
  - 市场号按代码前缀推导。

### 验证

- `go build ./...`、`go vet ./...`、`go test ./...` 全部通过（43 个测试包）。
- 测试覆盖：datacenter 分页、字段过滤（现价 0 / 非沪深 / 无上市日期）、市场号映射；
  clist 为空时自动切到 datacenter。


## 2026-12-21（第一百一十二轮：可转债重扫）

### 已完成

- **可转债数据源（Go）**：
  - 东财 clist `b:MK0354` 可转债→正股映射（最多 7 页）；
  - 腾讯 `newfqkline` 可转债日 K（640 根，成交额万元→元，涨跌幅由相邻收盘补算）。
- **放量检测**：当日成交额 ≥ 前 10 日中位数 ×3 且 ≥1 亿元；
  用腾讯行情时间过滤退市/未上市券；12 路并发；按 (date,code) 去重。
- **重扫与清理**：落库 `cb_volume_pool`，清理 90 天前记录（按业务时钟计算 cutoff）。
- **调度任务 `cb-rescan`**：01:00 后每 5 分钟检查，对最近交易日重扫一次（按交易日幂等，失败重试）。

### 说明

- 原实现的 akshare/同花顺可转债列表兜底未迁移（东财不可达时本轮重扫失败并重试）。

### 验证

- `go build ./...`、`go vet ./...`、`go test ./...` 全部通过（43 个测试包）。
- 测试覆盖：活跃度过滤（不活跃券不抓日线）、放量命中（4 倍、≥1 亿）、
  空列表拒绝、落库幂等、90 天清理、任务按交易日幂等与失败重试。


## 2026-12-21（第一百一十一轮：调度任务补齐）

### 已完成

- **日更任务**（交易日 15:25 后）：
  - 三池抓取 → 全市场快照 → 两市成交额 → 板块资金 → 跟踪刷新 → 最近 12 选股统计 → 按年汇总重算；
  - 成功写 `fetch:daily:<date>`；失败 15 分钟后重试，最多 3 次，之后当天放弃。
- **按年回补 worker**：轮询 `history_backfill` 开关，对未打标记的年份逐年拉取全市场日线并落库，完成后关闭开关。
- 调度器现共 5 个任务（热榜、竞价、国家队同步、日更、回补），基于 `robfig/cron/v3`。
- 自研调度器保留为参考实现并标注 `Deprecated`。

### 未接入（已记录）

- **可转债重扫**：依赖尚未迁移的 `cb_fetcher`。
- **代理池刷新**：D-026 已决定接受直连，不再调度代理池。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（43 个测试包）。
- 测试覆盖：日更的非交易日跳过、成功标记与幂等、失败冷却/重试；回补的开关注入、按年标记跳过。


## 2026-12-21（第一百一十轮：K-012 安全项）

### 已完成

- **CORS**：
  - 默认不再放开跨域（`allow_origins = []`），同源部署不挂 CORS 中间件；
  - 只有显式配置来源时才启用，且不开启凭证。
- **日 K 补抓**：
  - 新增共享 `marketdata/klinefill.Ensurer`（已覆盖则跳过、否则增量抓取并幂等落库）；
  - `GET /api/stock/:code/kline` 按真实主体权限判断：具备 `data:write` 才允许触发补抓，
    不再比较固定 token；
  - 只读观察员（viewer）不会触发抓取，返回未覆盖提示；
  - `game` 的日线补全改用同一补线器，消除重复实现。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（43 个测试包）。
- 测试覆盖：
  - 默认无 `Access-Control-Allow-Origin`；配置来源后仅允许来源返回该头；
  - 补线器：抓取落库、已覆盖不再请求、缺数据源报错；
  - 路由集成：管理员 token 触发补抓并写入 20260106，观察员 token 不触发且返回提示。


## 2026-12-21（第一百零九轮：9 套策略全信号对照）

### 方法

- 同一交易日（20261204），双库副本分别启动 Python 容器与 Go 服务；
- 走 `/api/pick`（与选股工作台同窗口 `(上一交易日, d]`、同去重/截断），逐票比较
  `code / mode / score / tradeable`。

### 结果

| 策略 | Python | Go | 结论 |
|---|---:|---:|---|
| stock-skill | 30 | 30 | 完全一致 |
| closing-5pct | 28 | 28 | 完全一致 |
| long-kong-long | 1 | 1 | 完全一致 |
| xuanxue-wuxing | 21 | 21 | 完全一致 |
| money-flow | 3 | 3 | 完全一致 |
| ma-break | 2 | 2 | 完全一致 |
| zhaban-dip-buy | 26 | 26 | 完全一致 |
| limit-up-pullback | 3 | 1 | **经查为数据漂移**：Python 运行时会自动补 K 并改写自身副本；在干净库上 Python 也是 1（002872），与 Go 一致 |
| trend-resonance | 15 | 16 | **同因**：干净库上 Python 直接调用 `signals_for_date` 得 16（含 301313），与 Go 一致 |

### 结论

- **9/9 策略在相同数据下完全一致**（票、模式、评分）。
- 差异根源是已记录的「Go 不做外部日 K 自动补拉」，不是策略逻辑差异。

### 验证

- `go test ./...`：41 个测试包全部通过。


## 2026-12-21（第一百零八轮：K-004 对照矩阵 + K-002 收尾）

### K-004

- 新增 `docs/migration/analysis/09-business-parity-matrix.md`：
  - 按「公共基础 / 行情数据 / 策略统计 / 其它业务」列出每个模块的对照方式
    （U 单测逐值、A 接口逐字段、B 浏览器、M 人工）、证据与状态；
  - 明确剩余重点：9 套策略同交易日全信号、回测逐笔成交、跟踪状态流转、
    国家队整表输出。
- K-004 仍为「进行中」，但已从笼统描述变成可核查清单。

### K-002

- 查明把 `modernc.org/sqlite` 抬到 v1.64 的是本模块自己（早期探测驱动时的 `@latest`），
  其它依赖只要求 1.28 / 1.20。
- 钉回 `v1.28.0`（glebarez 验证过的版本），`go mod tidy` 后：
  `go build`、`go vet`、`go test ./...` 全部通过（41 个测试包）。
- 标记解决。


## 2026-12-21（第一百零七轮：财联社涨停原因，K-026 完成）

### 已完成

- **`cls.UpReasons`**：当日涨停原因（代码 → 原因）。
  - 接口 `x-quote.cls.cn/quote/index/up_down_analysis`（固定参数与 sign）；
  - `secu_code` 取末 6 位，空代码/空原因/非数字跳过；
  - 上游 `code != 200` 或异常时返回空表，不影响主池。
- **`store.UpdateLimitUpReasons`**：按 `(date, code)` 更新 `up_reason`。
- **接入 `/api/data/today`**：仅在「今天」且池数据就绪或刚抓取成功后补充，
  失败不阻断。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（41 个测试包）。
- 测试覆盖：参数与签名、字段清洗、空值过滤、上游异常返回空表；
  当天更新、非当天不更新。

### 结果

- **K-026 已关闭**：全市场快照 + 财联社涨停原因均已用 Go 实现。


## 2026-12-21（第一百零六轮：交易所官方成交额降级源）

### 已完成

- 从 akshare wheel 源码确认实现：
  - 上交所 `stock_deal_daily_sse` → `query.sse.com.cn/commonQuery.do`
    （`sqlId=COMMON_SSE_SJ_GPSJ_CJGK_MRGK_C`，取「股票」汇总列的 `TRADE_AMT`，单位亿元）；
  - 深交所 `stock_szse_summary` → `www.szse.cn/api/report/ShowReport` 返回 xlsx，
    取「证券类别=股票」行的成交金额(元) ÷ 1e8。
- **Go 实现** `marketdata/exchange`：
  - SSE JSON 解析（优先 `PRODUCT_CODE=17`，否则最后一行）；
  - 深交所 xlsx 解析（zip + XML，支持 inlineStr 与 sharedStrings）；
  - 作为成交额链的**最后降级**：腾讯 → 东财 → tdx → 交易所官方。
- 真实接口已探测：SSE 2026-12-04 返回股票成交额 9348.69 亿元；
  深交所同日 xlsx 可下载并含「股票」行。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（41 个测试包）。
- 测试覆盖：SSE 优先 17、SZSE xlsx 解析（10902.88 亿）、sharedStrings、
  成交额服务在其它源全部失败时落到官方源（7.5 + 2.5 = 10 亿）。

### 备注

- 官方源未作为主源（Python 是官方优先）；如需完全一致的优先级，可调整链路顺序。


## 2026-12-21（第一百零五轮：全市场快照抓取）

### 已完成

- **全市场快照抓取（Go）**：
  - 用股票池代码分 400 只一批请求腾讯批量行情；
  - 字段映射与原实现一致（`[1]`名称 `[2]`代码 `[3]`现价 `[6]`量 `[32]`涨跌幅
    `[37]`成交额(万元→元) `[38]`换手 `[43]`振幅 `[44]`流通市值(亿→元) `[45]`总市值）；
  - **只保留涨跌幅 ≥4.5% 的强势样本**（与原实现一致）；
  - 市值字段为 0 时写 NULL。
- **`EnsureSnapshot`**：已存在 → cached；抓取为空 → empty；失败 → failed（带原因）；
  成功按 `(date,code)` 幂等落库并写 `fetch:snapshot:<date>` 标记。
- **接入 `/api/data/today`**：涨停池已缓存或抓取成功后都会尽力补抓快照，
  失败不阻断（与原实现一致）。
- **store**：`SnapshotExists`、`SaveMarketSnapshot`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（40 个测试包）。
- 测试覆盖：字段映射与 4.5% 过滤、市值 0 → NULL、缺字段跳过；
  EnsureSnapshot 的 ok/cached/empty/failed；today 触发快照落库。

### 剩余

- 财联社涨停原因（`up_reason`）未迁移（K-026 部分解决）。


## 2026-12-21（第一百零四轮：交易日历抓取，原生移植新浪解码器）

### 已完成

- **分析 akshare 实现**：`calendar_trade_date_hist_sina` 抓取
  `finance.sina.com.cn/realstock/company/klc_td_sh.txt`，再用 444 行混淆 JS `d()`
  （py_mini_racer）解码；结果额外补 1992-05-04。
- **Go 原生移植**（`marketdata/sina/calendar.go`）：
  - Base64 字符表、低位优先的 6 位位流读取；
  - 变长整数与多段字段读取；
  - 只移植本数据实际使用的「格式 139」日期列表分支与日期换算（跳过周末）；
  - 非法字符返回错误。
- **接入应用**：交易日历缺失年份时按需抓取并写入 `trade_calendar`
  （`/api/trading-day`、`/api/trade-calendar`）；抓取失败不阻断接口（保留工作日近似）。
- **store**：开市日批量幂等写入。

### 验证（与原始 JS 对照）

用 Node 运行 akshare 原 JS 解码器处理真实响应，并对 8797 个日期（含补入的 19920504）
取 sha256：

```
count 8797   first 19901219   last 20261231
sha256 39c1d23e9fbcad1a1c2a8fe45a87ee3059b07006f36d0fe1c6921a86d56c39bc
```

Go 实现的输出与该哈希完全一致；另有非法 payload 报错测试、
缺年份只抓取一次与失败不写入的测试。

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（40 个测试包）。

### 下一步

- 交易所官方成交额源（SSE/SZSE）作为成交额降级选项。


## 2026-12-21（第一百零三轮：CI/CD、前端内嵌、容器镜像）

### 已完成

- **前端内嵌进二进制**：`internal/webdist` 用 `go:embed` 嵌入 `dist`，
  路由用 `RouteNotFound("/*")` 托管 SPA（非 API 路径回退 index.html）；
  仓库只提交占位 `index.html`。
- **全站鉴权与静态资源**：全局登录中间件只约束 `/api/*`，静态前端公开。
- **Docker 镜像**（根 `Dockerfile`）：Node 构建前端 → Go 编译（内嵌）→
  **Alpine 运行，内置 Redis**（entrypoint 启动 127.0.0.1:6379，128MB，LRU，不持久化），
  非 root 用户、健康检查。
- **GitHub Actions**：
  - `ci.yml`：后端 vet/test + 前端构建；
  - `release.yml`：前端产物 → 5 个平台二进制 → GitHub Release（tag 触发）；
  - `docker.yml`：构建并推送 `ghcr.io/fireinrain/onedaygo`。
- **文档**：`docs/architecture/deployment.md`、`backend/README.md`。

### 验证

- 本地嵌入构建后访问 `http://localhost:8000/`：游客被引导到 `/login?redirect=/review`，
  静态资源（11 个 `/assets/*`）全部由二进制返回 200。
- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（39 个测试包，
  含新增 SPA 回退测试）。


## 2026-12-21（第一百零二轮：全站强制登录 + 现代化登录首页）

### 已完成

- **后端全站鉴权**：新增 `auth.RequireUser`，`/api` 默认要求登录；
  仅放行 `/api/health`、`/api/ready`、`/api/auth/{login,logout,me}`。
  - 验证：无 token 访问 `/api/review/dates` → **401**；`/api/health`、`/api/auth/me` → 200。
- **前端独立登录页** `views/Login.vue`：
  - 全屏渐变 + 光斑/网格背景、玻璃拟态卡片、品牌与功能亮点、响应式双栏；
  - 不再使用登录弹窗作为入口（已登录但缺权限时仍保留切换账号弹窗）。
- **路由门禁**：未登录一律重定向 `/login?redirect=...`；已登录访问 `/login` 回首页。
- 退出登录后回到 `/login`。

### 浏览器验证

```
游客 /review   → path=/login?redirect=/review，无侧边栏，独立登录页渲染
登录           → path=/review，role=admin，侧边栏出现，显示「管理员 · 开发账号」
退出           → path=/login，token 清空
```

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（39 个测试包，含新增全站鉴权测试）。
- 前端 `vue-tsc --noEmit` 通过。


## 2026-12-21（第一百零一轮：数据管理页工具栏对齐）

- 「抓取行情」工具栏（抓取涨跌停池 / 刷新状态）与「K线历史回补」工具栏（年份下拉 / 开始补全等）
  加 `align-end`，保持字段纵向布局，让按钮与输入框底边对齐。
- 验证（同一行测量）：
  - 日期输入 bottom=316.5，抓取按钮=316.5，刷新状态=316.5（delta 0）；
  - 年份下拉 bottom=555.5，开始补全=555.5（delta 0）。
  - 注：窄视口下按钮文字会换行变高，宽屏下为正常高度；对齐关系不变。
- 两端构建通过。


## 2026-12-21（第一百轮：选股回测按钮下移对齐）

- `Backtest.vue` 工具栏加 `align-end`：`.toolbar.align-end { align-items: flex-end; }`，
  保持字段纵向布局，只让「运行回测」按钮与输入框底边对齐。
- 验证（同一行测量）：按钮 bottom=318，最小成交额输入 bottom=318，**bottomDelta=0**。
  （800px 视口下工具栏会换行，按钮落到下一行；宽屏下与输入框同行。）
- 两端构建通过。


## 2026-12-21（第九十九轮：选股回测页恢复原布局）

- 按用户要求撤销上一轮对 `Backtest.vue` 工具栏的 `inline-fields` 改动，
  恢复为原来的纵向字段布局。
- 策略选股与策略选股历史的对齐修复保持不变。
- 验证：`/pick` → 选股回测页工具栏 `class="toolbar"`，`label.field` 的计算样式为 `column`。
- 两端类型检查/构建通过。


## 2026-12-21（第九十八轮：选股/历史/回测工具栏对齐）

### 问题

- 策略选股：「显示回避」与「重新选股」未与日期输入框同一水平。
- 策略选股历史：同样问题。
- 选股回测：「运行回测」未与前序输入框同一水平。

### 根因

- 工具栏里的 `label.field` 是纵向布局（标签在上、控件在下），整体居中后控件比按钮低。

### 修复

- 新增 `.toolbar.inline-fields label.field { flex-direction: row; align-items: center; gap: 8px; }`。
- 在 Picker 主工具栏、历史工具栏、Backtest 参数工具栏加上 `inline-fields`。
- 同步修改原仓库。

### 验证（浏览器实测，强制单行测量中心 y）

```
策略选股:     全部 5 项 cy=208      uniqueCenters=[208]
策略选股历史: 全部 7 项 cy=235      uniqueCenters=[235]
选股回测:     全部 10 项 cy=300.5   uniqueCenters=[300.5]
```

- 两端 `npm run build`（含 `vue-tsc --noEmit`）均通过。


## 2026-12-21（第九十七轮：大盘云图遮罩位置微调）

### 需求

- 「截图分享」按钮下方的遮罩上移 1em。
- 页面上方的遮罩右移 0.5em。

### 修改（Cloud.vue）

- `.promo-mask`：`top: 520px` → `top: calc(520px - 1em)`。
- `.site-mask`：`left: 155px` → `left: calc(155px + 0.5em)`。
- 同步修改原仓库。

### 验证（浏览器实测，字号 14px）

```
fontSize = 14px
site-mask : left=162  top=0     (155 + 7)
promo-mask: left=20   top=506   (520 - 14)
```

- 两端构建通过。


## 2026-12-21（第九十六轮：资金流向页日期控件对齐 + 按钮文案）

### 问题

- 「资金流向」页头：交易日日期输入与「抓取最新交易日」按钮不在同一水平线。
- 按钮文案需要缩短为「抓取最新」。

### 修复

- 日期字段加 `.date-field`（横向排列并居中，复用上一轮的规则）。
- 按钮及页面提示文案中的「抓取最新交易日」改为「抓取最新」。
- 同步修复原仓库 `fight-for-stock/web/vite-app`。

### 验证（浏览器实测）

```
btnText: "抓取最新"
button: top=87 bottom=123 h=37 cy=104.8
picker: top=89 bottom=120 h=31 cy=104.8
delta = 0
旧文案残留 = false
```

- 两端 `npm run build`（含 `vue-tsc --noEmit`）均通过。


## 2026-12-21（第九十五轮：复盘页日期控件对齐）

### 问题

- 「每日复盘」页头：交易日日期输入与「刷新」按钮不在同一水平线（截图反馈）。

### 根因

- `label.field` 是纵向排列（标签在上、控件在下），整个 label 与按钮居中对齐，
  导致日期框中心比按钮中心低约 11px。

### 修复

- 仅对工具栏里的日期字段加 `.date-field`：改为横向排列并居中。
- 同步修复原仓库 `fight-for-stock/web/vite-app`。

### 验证（浏览器实测）

```
button: top=87 bottom=123 h=37 cy=104.8
picker: top=89 bottom=120 h=31 cy=104.8
delta = 0
```

- 两端 `npm run build`（含 `vue-tsc --noEmit`）均通过。


## 2026-12-21（第九十四轮：P0 优化收尾与回退）

### 已完成

- 报告检索并发读文件：49.2ms → 36.2ms。
- 竞价：行业按代码查询、AQS 批量复用维度得分（复测波动，收益待 pprof 定位）。
- **watchlist 批量窗口查询经 benchmark 证明更慢（272ms vs 7.7ms），已回退**。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（39 个测试包）。


## 2026-12-21（第九十三轮：P0 性能优化第一批）

### 已完成

- 并行化：`crypto/snapshot`（三路）、`indices/minute`（四指数）、`us-market/snapshot`（批次限并发）。
- `data/status`、`data/health`：改用物化汇总表推导统计（不一致时回退全表）。
- 统一浏览器请求头 `marketdata.SetBrowserHeaders`，并给原先无 UA 的东财三池请求补上。

### 复测（中位数）

| 接口 | 前 | 后 |
|---|---:|---:|
| crypto/snapshot | 2108ms | 707ms |
| us-market/snapshot | 83ms | 38.5ms |
| data/status | 48ms | 17ms |
| data/health | 69ms | 35.5ms |
| indices/minute | 153ms | 上游 502，无法复测 |

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（39 个测试包）。

### 下一步

- 剩余 P0：watchlist 批量查询、reports/search 并发、auction/snapshot 深度优化。


## 2026-12-21（第九十二轮：侧边栏展开修复）

### 问题

- 宽度 ≤1024px 时侧边栏无法展开、样式挤压（截图：图标栏 62px，账号区「退出」竖排）。

### 根因

1. `styles.css` 的 `@media (max-width:1024px)` 无条件把 `.sidebar` 收窄并隐藏文字，
   JS 切换 `collapsed` 类也无法覆盖；
2. `checkMobile()` 每次 resize 都强制 `collapsed=true`，覆盖用户选择；
3. 账号区（`.account` / `.acct-row` / `.acct-btn`）没有任何样式，窄栏下按钮被挤成竖排。

### 修复

- 媒体查询内的规则全部改为只作用于 `.sidebar.collapsed`；
- `checkMobile()` 只在用户从未手动切换（无 localStorage）时设置默认折叠；
- 新增账号区样式，折叠时隐藏名称、按钮占满整行。

### 验证（浏览器，视口 800px）

```
初始:   cls="sidebar"           width=210px  label=block  overflowX=false
点击:   cls="sidebar collapsed" width=62px   label=none   overflowX=false
再点击: cls="sidebar"           width=210px  label=block  overflowX=false
```

- 两端 `npm run build` 均通过，产物哈希一致（说明补丁相同）。
- 修改同时应用到：
  - 新仓库 `onedaygo/web`
  - 原仓库 `fight-for-stock/web/vite-app`（按你的要求）


## 2026-12-21（第九十一轮：全页面回归）

### 已完成（Go 后端 + 原前端，浏览器逐路由访问）

16 个路由全部加载，页面无错误文案：
`/review`、`/hot-rank`、`/watchlist`、`/ff`、`/cloud`、`/live`、`/pick`、`/game`、
`/portfolio`、`/diary`、`/reports`、`/xuanxue`、`/nt`、`/quotes`、`/data`、`/track`。

本轮共 96 个 `/api/*` 请求，仅 4 个非 2xx：

| 次数 | 状态 | 路径 | 原因 |
|---|---|---|---|
| 3 | 502 | `/api/indices/minute` | 盘前腾讯分时不可用（外部源） |
| 1 | 502 | `/api/sentiment/index` | AShareHub 瞬时不可用（外部源） |
| 1 | 503 | `/api/reports/days` | 本次启动未设置 `STOCK_REPORT_DIR`，回退 GitHub 失败；配置报告目录后此前已验证 200 |

### 阻塞

- **游戏「当日分时」的交易时段复验**：当前为盘前（约 08:40），腾讯分时返回 HTTP 501/502。
  需要在交易时段（9:30–11:30 / 13:00–15:00）再验证；成功路径已由单测覆盖。

### 验证

- 96 个 API 请求中无代码级 5xx；三个失败均为外部源或部署配置。
- 39 个 Go 测试包保持通过。


## 2026-12-21（第九十轮：剩余页面逐项验证）

### 已完成（Go 后端 + 原前端，浏览器实测）

- **大盘云图 `/cloud`**：iframe 正常加载 `https://52etf.site/`。
- **股市名言 `/quotes`**：页面渲染（利弗莫尔、巴菲特、索罗斯等，正文 1323 字）。
- **选股页「策略选股历史」**：3 张表、真实收益行（示例 20261123 closing-5pct
  002199 东晶电子 四种组合 -8.21%/-8.39%/-9.82%/-10.00%）。
- **选股页「选股回测」**：点击「运行回测」→ `POST /api/backtest` →
  轮询 `/api/backtest/task/:id` → 结果渲染（含逐笔跳过原因，如「竞价未达高开阈值」、
  「T+1 封死涨停，无法买入」）。
- **组合详情操作**：打开详情 → 点击「刷新」→ `POST /api/portfolio/3/refresh`，
  持仓与净值重新估值后渲染。
- **游戏分时模式**：在页面上切换到「当日分时」并开始训练；当前处于盘前，
  腾讯分时接口返回 **HTTP 501**，任务以错误结束：
  `分时拉取失败: 腾讯分时 HTTP 501`。这是外部源在当前时段的限制，
  成功路径已由单测（fake 分时源）覆盖。

### 说明

- 本轮未发现新的接口字段差异；分时失败属上游不可用。
- 环境清理时发现多轮残留的前后端进程占用端口，已全部终止并单实例重启。

### 验证

- 上述接口在 Go 日志中均为 200（除分时上游 501）。
- 39 个 Go 测试包保持通过。


## 2026-12-21（第八十九轮：竞价 AQS 前端复验 + 自由流通股本）

### 已完成

- **前端「集合竞价」页签复验**（Go 后端 + 原前端，浏览器实测）：
  - `GET /api/auction/snapshot` 返回 50 条，全部 `aqs_rankable`，`aqs_decile` 覆盖 1~10；
  - AQS 筛选「仅 AQS 候选」：5163 → 975 只；
  - 点击「竞价得分」表头后按 AQS 降序重排：`75P100`、`74P100`、`71P100`（★ 候选标记）。
- **自由流通股本（K-035）**：
  - 新增 `eastmoney.FreeFloatShares`：东财 F10 `RPT_F10_EH_EQUITY`，分页（≤12）、
    按报告期倒序取最新、失败返回已取部分；
  - 竞价采集按日进程内缓存，`free_float_mv = 股本 × 竞价价`，缺股本保持 None；
  - 质量统计 `free_float_mv` 记录命中数。
- 测试：东财股本分页/去重/最新期；采集写入 11000 且订单日缓存只抓一次。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（39 个测试包）。

### 下一步

- 汇总待决 K 项（K-022/023/026/027/028）供人工决策。


## 2026-12-21（第八十八轮：竞价采集）

### 已完成

- **`POST /api/auction/capture?date=&force=`**：
  - 免费源只支持当日；历史日期返回 `unsupported`；
  - 幂等门禁（完成标记 + 冷却期），`force` 只绕过门禁，不绕过时间戳窗口；
  - 全市场腾讯竞价批量抓取（8 并发、400 只/批、GBK），字段下标与原实现一致；
  - 只保留 09:25~09:29 的有效行（9:30 后量额变全天累计）；
  - 覆盖率 97% 才算完成；不足则按 30s×min(attempts,3) 退避，最多 4 次；
  - 质量 JSON 写入 meta，成功后刷新按日汇总并失效 `api:auction` 缓存。
- **store**：竞价快照按 (date,code) 幂等写入。
- 差异：`free_float_mv` 依赖东财 F10 自由流通股本，未迁移（K-035）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（39 个测试包）。
- 测试覆盖：窗口过滤（保留/越界/旧日期）、覆盖率与达标、成功采集与幂等缓存、
  非当日拒绝、空采集与冷却、连续不足达到上限收尾。

### 下一步

- 前端「集合竞价」页签（含 AQS 排序）浏览器复验；随后处理待决 K 项。


## 2026-12-21（第八十七轮：AQS v2 与价格特征）

### 已完成

- **`price_features`**：从严格早于信号日的日 K 计算 1/3/5/10/20 日收益、MA5 偏离、
  距 20 日高点、连板数、10/20 日波动率；缺数据保持 None。
- **`aqs_v2`**：三层评分（信号 60 + 历史 40 − 风险 ≤40），固定 100 分制、
  缺失维度中性填充、风险覆盖度、可排名/可交易/候选判定、一致过热标记、阻断原因。
- **`aqs_v2_batch`**：同板量比先验、横截面维度先验、`aqs_pct`/`aqs_decile`/`aqs_rank`。
- **接入 `GET /api/auction/snapshot`**：历史 K 线特征、相对同板/同行业 5 日超额、
  AQS 批量评分；排序键支持 AQS 字段。
- **对照验证**：用系统 Python 直接导入原 `auction_logic`，自动生成 8 组 JSON 对照测试
  （价格特征 3、AQS v2 4、批量 1），全部逐值一致（容差 1e-6）。

### 差异进展

- K-034 已关闭；竞价仅剩手动采集（K-031）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（39 个测试包）。

### 下一步

- `POST /api/auction/capture`（K-031）。


## 2026-12-21（第八十六轮：AQS 评分原语）

### 已完成

- **AQS 评分原语**（`modules/auction/aqs.go`）：
  - `_band` / `_pen` 分段打分（缺失与 NaN/inf 返回 nil，不误判最高档）；
  - 高开幅度（支持按板块涨跌停幅度归一化）、量/5 均、竞价额/自由流通市值、换手、
    绝对成交额、高开差、量环比；
  - v1 `AQSScore` 总分与「已计入满分基数」。
- **对照测试**：直接用系统 Python 导入原 `app.auction_logic`（纯标准库），
  对一批输入（含 None / NaN / Inf / 边界值）生成期望值，自动写成 Go 表驱动测试。
  **9 组测试全部与 Python 输出一致。**

### 差异进展

- K-034（AQS v2 集成）仍有剩余：`aqs_v2` 本体、历史维度（`price_features`）
  与横截面排名尚未迁移；本轮完成其基础评分函数并逐值对照。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（39 个测试包）。

### 下一步

- 迁移 `aqs_v2` 本体与 `price_features`，接入 snapshot。


## 2026-12-21（第八十五轮：usmarket 快照）

### 已完成

- **`GET /api/us-market/snapshot`**：
  - 腾讯美股行情：4 大指数 + 312 只代表股（市值梯度 250 + 中概 30 + 海外热门 32）；
  - 每批 100 只请求，单批失败不影响其余；
  - 价格缺失的标的不进榜单也不进分母；
  - 按成交额降序，热门股取前 8；宽度统计；`updated_at` 取美东时间最大值；
  - 15s 缓存；`usmarket:last_good`（7 天）兜底。
- **修复并记录**：腾讯美股响应中的代码带交易所后缀（`AAPL.OQ`），原解析按该字段做键；
  Go 端改为按请求代码还原（`v_usAAPL` → `AAPL`），并补单测。
- **前端联调**：美股观察页签完整渲染 312 只股票（价格/涨跌/高低/成交额/市值）
  与 4 大指数；`GET /api/us-market/snapshot` 200。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（39 个测试包）。
- 测试覆盖：字段映射、指数名称、空行情、成交额排序、宽度统计、时间戳、last_good 兜底、无历史快照、美股代码键还原。

### 下一步

- 前端逐页验证其余页面，或处理 AQS（K-034）。


## 2026-12-21（第八十四轮：crypto 快照）

### 已完成

- **`GET /api/crypto/snapshot`**：
  - CoinLore 市值前 60 榜单与全市场概览；
  - Gate.io 实时价格/涨跌幅覆盖层，市值按实时价 × 流通量重算；
  - 成交额保持 CoinLore 全市场口径；涨跌额由 24h 涨跌幅反推；
  - 宽度统计（上涨/下跌/平盘/平均涨跌幅）；
  - 15s 缓存（路由）；
  - `crypto:last_good`（7 天）作为源抓空时的 stale 兜底。
- **新增数据源**：`marketdata/coinlore`、`marketdata/gate`。
- **前端联调**：加密观察页签渲染真实币种（ASTER/MNT/WBNB/ARB/KAS/MORPHO/USDD/MATIC…），
  `GET /api/crypto/snapshot` 200。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（38 个测试包）。
- 测试覆盖：Gate 覆盖（价格/涨跌幅/市值重算/成交额口径）、涨跌额推导、
  无 Gate 回退、全局概览、市值排序、宽度统计、last_good 兜底与无历史快照。

### 下一步

- `usmarket`（K-032）。


## 2026-12-21（第八十三轮：auction 只读端点）

### 已完成

- **`auction` 模块**：
  - `GET /api/auction/dates`：有快照的日期与最新日期；
  - `GET /api/auction/snapshot`：当日快照 + 上一快照日环比 + 5 日可用户均量、
    板块/行业中位数、统计、市场环境；排序白名单与参数校验；
  - `GET /api/auction/history`：按日汇总，缺汇总的日期先用明细 SQL 回补。
- **数据库迁移 0002**：补建 `call_auction_daily_stat`。
  - 该表在原 Python 项目里由启动时 `create_all` 创建，基线库 0001 中没有；
    这正是 K-015 记录的「以实际库为准」的漂移案例。
- **浏览器联调**：集合竞价页签 `dates` / `snapshot` 均 200，
  页面显示覆盖 5163/5224、日期与快照表。

### 差异（已记录）

- K-034：未迁移 AQS v2 评分与价格特征字段（依赖 `auction_logic`）。
- K-031：`POST /api/auction/capture` 手动采集未迁移。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（37 个测试包）。

### 下一步

- 迁移 `auction_logic` 的 AQS 评分，或继续 usmarket / crypto。

## 2026-12-21（第八十二轮：自选页其余页签 + 热榜抓取写入）

### 已完成（浏览器实测）

- **自选页六个页签**：
  - 自选观察：`/api/watchlist`、`/groups`、`/quote` 均 200；
  - 曾涨停观察：`/api/zengzt/pool` 200（81 只，15 交易日滚动）；
  - 可转债观察：`/api/cb-volume/pool` 200（23 只）；
  - 集合竞价：`/api/auction/dates`、`/api/auction/snapshot` **404**（K-031）；
  - 美股观察：`/api/us-market/snapshot` **404**（K-032）；
  - 加密观察：`/api/crypto/snapshot` **404**（K-033）。
- **全网热榜抓取写入**：`POST /api/hot-rank/capture?limit=3` 200
  （三平台各 3 条，`ts=202612220325`）；快照数 2318 → 2319。

### 结论

- 已迁移页签全部正常；三个未迁移页签已登记为 K-031/K-032/K-033。

### 下一步

- 迁移 auction / usmarket / crypto 三个模块。

## 2026-12-21（第八十一轮：hot-rank / live / data 操作 / portfolio 创建）

### 已完成（浏览器实测）

- **全网热榜 `/hot-rank`**：三平台实时榜单渲染（名次、较上一小时变化、现价/涨幅、热度值）。
  - `GET /api/hot-rank/live` 返回 200，但耗时约 **24.6s**（三平台 + 行情补全，外部源较慢；
    仅记录为观察项，非接口差异）。
- **盘面动态 `/live`**：财联社电报、盘口异动类型、昨日涨停表现均渲染；
  `telegraph` / `changes` / `yesterday-zt` 全部 200。
- **数据管理操作 `/data`**：点击「抓取涨跌停池」→ `POST /api/data/fetch` 返回 `job_id=f1`，
  页面轮询 `/api/data/fetch/job/f1`，任务完成：
  `requested=22, fetched=12, cached=10, failed=0`。
  - 说明：自定义日期控件的值未被我自动化写入（任务使用默认近 30 天窗口），属自动化限制，非产品缺陷。
- **组合创建 `/portfolio`**：填写名称并「创建组合」→ `POST /api/portfolio/new` 200（`id=4`），
  列表出现 `#4 200,000` 新组合。

### 结论

- 本轮验证的页面在 Go 后端上均可正常交互，未发现新的接口字段差异。

### 下一步

- 处理 K 项决策汇总（`analysis/07-open-decisions.md`）中可自行修复的项。

## 2026-12-21（第八十轮：diary / reports / xuanxue / nt 写入任务交互验证）

### 已完成（浏览器实测）

- **复盘日记 `/diary`**：写日记 → 保存 → `POST /api/diary` 200（`id=17`，日期 20261205），
  列表自动刷新出现新条目（含自动填充的市场指标）。
- **每日报告 `/reports`**：选择 12-18 → 切换「龙头战法」报告 →
  `GET /api/reports/content` 200（5655 字），正文渲染 5203 字、标题正确。
- **玄学预测 `/xuanxue`**：页面渲染 2026-12-04 盘局（壬子水、除日·吉、共振木、仓位上限 90%），
  `daily / calendar-month / stock / backtest / predict / settle` 六个接口全部 200。
- **国家投资 `/nt` 写入任务**：点击「重算分析」→ `POST /api/nt/reanalyze` 返回 `job_id=nt1`
  → 轮询 `sync-status`：`status=done`，`analysis_rows=11719`、`latest_count=2650`、
  置信分布 B9655/C2055/D9。

### 结论

- 四个页面交互级验证通过，未发现新的接口差异。

### 下一步

- 其余页面与 K 项决策（`analysis/07-open-decisions.md`）。

## 2026-12-21（第七十九轮：game 随机选股与分时模式，K-030）

### 已完成

- **日线随机选股**：从股票池按原白名单（主板/创业板、非 ST/退）随机，
  用 tdx 补拉近 620 天日线并落库，凑够 20 根即成局。
- **指定代码**：先尽力补拉日线，再读取本地序列。
- **当日分时模式**：腾讯/东财分时（可注入），支持指定代码或随机尝试最多 8 只。
- **浏览器验证**：登录 → `/game` → 「开始训练」→ `POST /api/game/new` →
  轮询任务 `status=done`（30 根盲 K）→ 页面进入「标的 (盲盘) ■■■■ / 进度 已预测 0/0 · 总 30 根」；
  历史记录新增一局（`end_date=20261221`）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（36 个测试包）。
- 单测：随机选股（本地日线）、分时模式（盲 K 根数、区间）、原有玩法/历史/删除。

### 说明

- 分时模式的浏览器验证受行情时段限制（当前非交易时段），由单测覆盖。

## 2026-12-21（第七十八轮：track / game 交互验证）

### 已完成（浏览器实测）

- **涨停跟踪 `/track`**：
  - 池概况渲染（可入场 0 / 回调中 247 / 观察中 1858 / 池内 2105 只 / 平均回调 3.8%）；
  - 点击「详情」→ `GET /api/track/pool/3539` 200，抽屉显示「605018 长华集团」
    涨停日、涨停价 11.87、连板 1、四档支撑（11.87 / 11.69 / 11.51 / 11.17）。
- **模拟游戏 `/game`**：
  - 历史记录 7 局正常渲染（含成绩、成交明细、超额收益）；
  - 点击「开始训练」→ `POST /api/game/new` 200 → 任务轮询返回
    `error: "随机选股待迁移，请指定 code"`，页面显示「错误：…」。
- **K 项集中文档**：新增 `docs/migration/analysis/07-open-decisions.md`，
  汇总 K-018/019/021/022/023/024/025/026/027/028/029 的现状、选项与建议。

### 发现

- **K-030（新）**：`game` 只支持日线 + 指定代码；随机选股与当日分时未迁移。
  （日线随机选股可用 tdx 拉取并落库实现，已有 `SaveDailyKline` 与 `DailyKlineRange`。）

### 验证

- Go 日志：`/api/track/pool/3539`、`/api/game/new`、`/api/game/task/*`、`/api/game/history` 均 200。
- 未发现新的接口字段差异。

### 下一步

- 实现 `game` 随机选股（tdx 日线）与分时模式，关闭 K-030。

## 2026-12-21（第七十七轮：交互级联调）

### 已完成（浏览器实测，Go 后端 + 原前端）

- **登录**：弹窗登录成功（token / admin / 「退出」）。
- **策略选股 `/pick`**：点击「重新选股」→ `POST /api/pick` → 轮询
  `/api/pick/task/:id` → 渲染结果（情绪周期退潮、37 涨停、57 跌停、封板率 57.8%、
  最高 3 板、成交额 2.03 万亿、无龙空仓文案）。
- **资金趋势 `/ff`**：点击「抓取最新交易日」→ `POST /api/ff/fetch` 返回
  `source=cls, count=451, industry=54, concept=397, date=20261221`
  （东财不可用时自动降级财联社）。
- **组合模拟 `/portfolio`**：打开组合 → 搜索 `600000` → 选择搜索候选项 →
  买入 100 股 → `POST /api/portfolio/3/trade` 返回 200，
  持仓出现「600000 浦发银行 100 股 @10.413」，流水「2026-12-04 买入 10.410 ×100，费用 0.26」。

### 发现并修复

- **K-029（已修复）**：`bootstrap` 创建了任务池与带数据库路径的 store，却没有传给
  `RouterDeps`，导致 `/api/pick` 返回 503「任务池未配置」，`/api/data/status`
  的 `db_size` 退化为「内存库」。修复后 `go test ./...` 36 个测试包全部通过。

### 结论

- fundflow / data / nt / strategy 四个模块的页面在真实交互下可用。
- 未发现新的接口差异。

### 下一步

- 继续其余页面（track、game、portfolio 其他操作、diary、reports、xuanxue、nt 任务）的交互验证。

## 2026-12-21（第七十六轮：前端逐页联调）

### 已完成

- 启动 Go 后端（独立库副本，`:8000`）与原前端（Vite `:5173`），用内置浏览器实测：
  - 登录弹窗 → 登录成功（localStorage token、角色 admin、「退出」出现）；
  - **资金趋势 `/ff`**：板块资金、实时资金流（含市场状态）、情绪指数均渲染；
  - **数据管理 `/data`**：数据运维面板渲染；
  - **国家投资 `/nt`**：概览（2650 条持仓、盈利 615、被套 2035、平均收益率 +371.05%、
    市值 73505.05 亿等）与分组/状态/置信/修复/财报监控接口均 200；
  - **策略选股 `/pick`**：策略列表、选股历史信号接口均 200。
- 网络核对：当前文档 17 个 `/api/*` 请求中 **0 个 4xx/5xx**；
  控制台里的 401 是登录前的旧记录，Vite HMR 的 WebSocket 重置属环境噪音。

### 结论

- 上述页面在 Go 后端上可正常取数与渲染；未发现新的接口差异。
- 交互细节（提交表单、翻页、弹窗）尚未逐项验证。

### 下一步

- 继续交互级验证，并处理 K-022/K-023/K-026/K-027/K-028。

## 2026-12-21（第七十五轮：实时资金流）

### 已完成

- **`GET /api/ff/realtime-flow`**：大盘实时资金流分时（沪指+深指合并口径）。
  - 东财 fflow 分钟线：`emdatah5` 镜像优先，失败后退 `push2` 直连；
  - 每行解析 `time,主力,小单,中单,大单,超大单`；
  - **熔断**：连续 3 次失败打开 300s，冷却后放行一次半开探测；
  - 按市场状态分级缓存（盘中 5s / 午休 30s / 收盘 600s），失败回退旧缓存并标注 `error`。
- **东财**：`RealtimeCapitalFlow`。
- **fundflow 10 / 10 个端点全部迁移。**

### 记录

- K-028：`realtime-flow` 未使用原实现的 socks5 代理池（仅直连镜像/主站）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（36 个测试包）。
- 测试覆盖：镜像失败后主站成功、分时行解析、熔断（3 次失败后不再调用）、
  冷却后半开成功、成功后失败计数清零。

### 下一步

- 前端逐页与 Go 后端联调；处理 K-022/K-023/K-026/K-027/K-028。

## 2026-12-21（第七十四轮：创业板权重榜）

### 已完成

- **`GET /api/ff/cyb-weight-top`**：
  - 中证指数网成分权重（`indexcode=399006`，代码补零、权重与展示串、基准日）；
  - 腾讯批量行情（价格/涨跌幅/成交额/市值），缺失保持 `null`；
  - 行业补全：用持久 `stock_industry` 表覆盖中证一级行业；
  - 落库 `ff_cyb_weight`（按权重基准日 + 代码，幂等并清理掉榜行）；
  - 按市场状态分级缓存 30/60/300 秒。
- 新增 `marketdata/cnindex` 数据源。
- `fundflow` 现迁移 9 / 10 个端点；仅剩 `realtime-flow`。

### 说明

- 中证行业覆盖依赖同花顺细分行业；同花顺不可用时保留中证一级行业（D-018 / K-024）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（36 个测试包）。
- 测试覆盖：中证解析（补零/权重/展示串/排序）、权重榜（排序、行业覆盖、行情缺失为 null、落库 2 行）。

### 下一步

- `ff/realtime-flow`（东财实时资金流 + 代理池）。

## 2026-12-21（第七十三轮：全市场成交额榜）

### 已完成

- **`GET /api/ff/market-amount-top`**：全市场成交额 TOP N。
  - 东财 clist（唯一自带 `f100` 行业）→ 新浪全市场排行 → 本地最近快照；
  - 响应标注 `source`（eastmoney / sina / snapshot / none）与数据日期；
  - 日间名次变化（`rank_delta`）与「新进」标记，只在收盘后落库；
  - 盘中不写库（避免用盘中数据覆盖上一交易日收盘记录）；
  - TOP N 占两市成交额比例（腾讯 `sh000001 + sz399106` 为分母）；
  - 行业缺失时用持久 `stock_industry` 表补全。
- **东财**：`AmountTop`；**新浪**：新增 `marketdata/sina`。
- **store**：快照日期、行业表、榜单读取/上一日期/幂等写入并清理掉榜行。
- `fundflow` 现迁移 8 / 10 个端点；剩余 `realtime-flow`、`cyb-weight-top`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（35 个测试包）。
- 测试覆盖：东财成功（名次变化、新进、行业补全、22.5% 占比、落库 3 行）、
  新浪降级、快照兜底（按成交额排序）、无数据。

### 下一步

- `ff/cyb-weight-top` 与 `ff/realtime-flow`。

## 2026-12-21（第七十二轮：板块资金抓取 /api/ff/fetch）

### 已完成

- **`POST /api/ff/fetch`**：抓取最新交易日板块资金快照并入库（幂等）。
  - 东财 `push2delay` clist：行业 + 概念分页抓取（主力/占比/单子拆分/5·10 日累计）；
  - 东财为空或失败时切换财联社板块快照（写入独立表 `sector_fund_flow_cls`）；
  - 已存在快照直接返回 cached；写入后记录 `fetch:sector_flow:<date>`。
- **东财**：`SectorFlowSnapshot`（clist）。
- **财联社**：新增 `marketdata/cls` 板块快照。
- **store**：`SaveFlowRows`（按来源选表）、`SectorFlowExists`。
- `fundflow` 现迁移 7 / 10 个端点；剩余 `realtime-flow`、`cyb-weight-top`、`market-amount-top`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（35 个测试包）。
- 测试覆盖：东财 clist 字段映射与分页、财联社映射（change→百分比）、
  最新交易日推算（盘中/收盘后/周末）、东财成功与缓存、财联社降级、双源失败。

### 下一步

- `ff/market-amount-top` 与 `ff/cyb-weight-top`，或 `ff/realtime-flow`。

## 2026-12-21（第七十一轮：数据来源与血缘文档）

### 已完成

- 新增 `docs/migration/data-lineage.md`：
  - 21 个外部数据源（用途、Python 位置、Go 实现状态）；
  - 数据库表 → 写入来源（行情、池、资金流、派生、用户、国家队）；
  - HTTP 模块 → 数据来源；
  - Python → Go 数据源映射（含已记录的差异）；
  - 待确认/阻塞项。
- 维护要求：新增数据抓取、表或接口时必须同步更新该文档。

### 下一步

- 继续迁移 `fundflow` 剩余外部源端点，并在接入时更新血缘文档。

## 2026-12-21（第七十轮：nt/sync 与 nt/sync-incremental）

### 已完成

- **`POST /api/nt/sync`**（全量）：股东 → 日线 → 基本面 → 分析引擎。
  - 股东：东财历史十大股东（标记 TOP10 / TOP10_FLOAT），逐票抓取并入库；
  - 日线：对已有持仓股票拉取近 400 天并入库（tdx 源）；
  - 基本面：批量行情写入现价/总市值（缺失时用流通市值）；
  - 最后重跑分析引擎。
- **`POST /api/nt/sync-incremental`**：不重抓股东，只更新日线/基本面并重跑分析；
  无持仓股票时返回 `skipped`。
- 复用进程内任务管理（同一时间一个任务）与 `/api/nt/sync-status/:job_id`。
- **nationaltm 20 / 20 个端点全部迁移。**

### 记录

- K-027：基本面同步缺少 PE/PB/ROE 等衍生字段（腾讯快照只提供价格与市值）。
- K-023（变动分析 `prev_row` 上游缺陷）仍待人工决定。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。
- 测试覆盖：全量同步（股东/日线/基本面/分析结果落库与计数）、增量同步、
  无持仓时的 skipped 分支。

## 2026-12-21（第六十九轮：data/fetch 与 data/today）

### 已完成

- **`POST /api/data/fetch`**：区间池抓取（异步任务）。
  - 按工作日生成候选日（截止今天），已有涨停池的日期计 cached；
  - 其余抓取东财涨停/炸板/跌停三池并落库；
  - 进度/取消复用 `/api/data/fetch/job/:id`。
- **`POST /api/data/today`**：工作日 15:20 后抓取当日池数据。
  - 周末 → `weekend`；盘中 → `market_open`；已有 → `cached`；
  - 非交易日 → `not_trading_day`；成功 → `ok`；失败 → `failed`（带原因）。
- **任务管理器扩展**：同一管理器同时承载日线补全与池抓取任务。
- **data 管理 12 / 12 个端点全部迁移。**

### 未迁移/记录

- `today` 未包含「全市场快照补抓」与「财联社涨停原因（up_reason）」补充（K-026）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。
- 测试覆盖：工作日区间生成与截止今天、今日四种分支与抓取、池任务 fetched/cached/failed。

### 下一步

- `nt/sync`、`nt/sync-incremental` 任务编排（股东抓取器已具备）。

## 2026-12-21（第六十八轮：东财三池抓取）

### 已完成

- **决策 D-021**：外部抓取链路采用 **Go 重建**（方案 A）；同花顺独有数据维持 503。
  决策文档：`docs/migration/analysis/06-external-sources-decision.md`。
- **东财三池抓取**（`platform/marketdata/eastmoney`）：
  - 涨停池、炸板池、跌停池；
  - 字段映射（价格 /1000、封板时间补零、涨停统计 `days/ct`、连板数、行业等）
    已用**真实接口响应与生产库逐字段核对**；
  - 跌停池必须带有效排序参数，否则东财返回空池（已记录）。
- **store**：三类池的批量 upsert（列白名单）与存在性查询。
- **测试**：用真实响应裁剪出的 fixture 断言三池映射。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。

### 下一步

- 任务管理器接入三池抓取，完成 `POST /api/data/fetch`、`POST /api/data/today`。

## 2026-12-21（第六十七轮：持仓考古 history-trace）

### 已完成

- **`POST /api/nt/history-trace?mode=full|incremental`**：
  - 目标组合：全量，或仅 `nt_history_cost` 缺失/为 0 的组合；
  - 东财历史十大股东抓取（可注入；默认 HTTP 实现）；
  - 机构名称模糊匹配（全角归一、包含关系）；
  - 加权平均成本：90 日 VWAP × 0.95 计入加仓，减仓按平均成本扣减，
    间隔 >180 天视为新一轮建仓；
  - 结果写入 `nt_history_cost`；
  - 进程内任务管理（同一时间一个任务）。
- **store**：考古目标、全量日线、历史成本 upsert。
- **修复并记录（K-025）**：原实现直接把东财大写字段行传给成本计算（读取小写键），
  导致历史成本永远写不进去；Go 端在匹配时归一 `END_DATE`/`HOLD_NUM`。
- `nationaltm` 现迁移 18 / 20 个端点；剩余 `sync`、`sync-incremental`
  依赖外部数据源（K-024）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。
- 测试覆盖：加权成本（9.5 / 120 股 / 1140 元）、180 天重置、名称匹配、
  端到端写入、增量不重复、全量重算、抓取失败跳过、未配置抓取器报错。

### 下一步

- 记录 `sync`/`sync-incremental`、`data/fetch`、`data/today` 的外部源阻塞，等待人工决策。

## 2026-12-21（第六十六轮：国家队合成测试数据）

### 已完成

- **`POST /api/nt/sync-test-data`**：无需网络的合成数据生成。
  - 15 只 mock 股票、8 类机构；股东数据（5 个报告期 × TOP10/TOP10_FLOAT）、近 3 年工作日日线、基本面；
  - 写入后立即重跑分析引擎；
  - 返回 `{date, mode, stock_count, shareholder_rows, kline_rows, fund_rows}`。
- **store**：股东/日线/基本面的批量 upsert（复用分组 upsert）。
- `nationaltm` 现迁移 17 / 20 个端点；剩余 `history-trace`、`sync`、`sync-incremental`
  （后两者依赖外部数据源，K-024）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。
- 测试覆盖：返回计数、三张表行数一致、分析结果非空、重复运行幂等。

### 下一步

- `history-trace`。

## 2026-12-21（第六十五轮：国家队分析引擎）

### 已完成

- **分析引擎 v2**（`RunAnalysis`）：
  - 多窗口 VWAP（30/60/90 日，amount/(volume×100)）；
  - 成本区间（乐观 0.95 / 基准 1.0 / 保守 1.05）；
  - 置信等级 A/B/C/D（历史成本、连续报告期、多窗口完整度）；
  - 按成本口径计算盈亏率与状态（高利/盈利/被套/深套）；
  - 变动分析文案（60 日 VWAP、回溯成本、现价对比）；
  - 整体重写 `nt_positions_analysis`（先删后写，空结果护栏）。
- **成本区间修复**（`RepairAnalysis`）：对最新分析行重算 MA 成本区间与盈亏率。
- **端点（+3）**：`POST /api/nt/reanalyze`、`POST /api/nt/repair`、
  `GET /api/nt/sync-status/:job_id`；进程内任务管理，同一时间只允许一个任务。
- `nationaltm` 现迁移 16 / 20 个端点。
- 已记录原实现的一个疑似缺陷：`prev_row` 只在最新行更新，导致变动分析恒走「首次观察」分支；Go 端如实复刻，等待人工确认是否修复。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。
- 测试覆盖：VWAP 成本、乐观/保守区间、盈亏率、状态、置信分布（B2/C1/D1）、
  历史成本优先、股票名称写入、`is_latest`、修复任务（2 条，`profit_rate_opt=0.2632`）。

### 下一步

- `history-trace`、`sync-test-data`；`sync`/`sync-incremental` 依赖外部数据源。

## 2026-12-21（第六十四轮：日线补全任务）

### 已完成

- **`POST /api/data/kline/backfill`**：全市场日线补全（异步）。
  - 逐票读最大日期，已覆盖则计 cached；否则从下一交易日起增量抓取；
  - 使用 tdx 日线源（`DailyKlineRange`：在目标起点停止，避免全量历史）；
  - 落库按 `(code,date)` 幂等；
  - 失败逐票记录（错误截断 120 字），任务可取消。
- **`GET /api/data/fetch/job/:job_id`**、**`POST .../cancel`**：任务进度与取消。
- **store**：每票最大日期、股票代码列表、下一交易日、日线批量 upsert。
- `data` 现迁移 10 / 12 个端点。

### 阻塞

- `POST /api/data/fetch` 与 `POST /api/data/today` 依赖涨停/炸板池抓取源。
  Go 端尚未迁移该源（tdx 不提供涨停池字段），已记录为待人工/环境介入项。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。
- 测试覆盖：增量起点、已覆盖票计 cached、成功抓取落库、失败计数、任务过期、
  空股票池；日线 upsert 与下一交易日回退逻辑由 store 测试覆盖。

### 下一步

- nationaltm ETL/分析引擎，或 live/fundflow 外部源。

## 2026-12-21（第六十三轮：数据体检）

### 已完成

- **`GET /api/data/health`**：数据健康体检。
  - 8 张关键表的 `MAX(date)` 新鲜度与**按交易日**滞后（`trade_calendar` 口径），
    区分「正常等待」与「真异常」（>3 个交易日标记 stale）。
  - `ref_trading_day`：今天非交易日时退回上一交易日。
  - 日线覆盖：交易日数、股票数、最新日期、按年汇总、2015 至今的空年。
  - 交易日历：今天是否收录/是否开市/池最新日期。
  - 股票池构成：总数、科创板数、非沪深数。
  - 选股统计 pending 原因 + 净收益回填缺口（`cost_backfill_pending`、
    `untradable_flag_missing` 等）。
- **store**：白名单表最大日期、股票池基础信息、净收益回填缺口统计。
- `data` 现迁移 7 / 12 个端点。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。
- 测试覆盖：滞后计算（1 天 / 过期）、空表为 nil 且不告警、stale 列表、
  空年统计、日历字段、股票池构成、净收益缺口。

### 下一步

- `data/fetch`、`data/today`、`data/kline/backfill`。

## 2026-12-21（第六十二轮：数据库备份/下载）

### 已完成

- **`data` 备份子系统（6 / 12 个端点）**：
  - `POST /api/data/backup`：异步快照 + zip；
  - `GET /api/data/backup/:task_id`：进度/状态；
  - `POST /api/data/backup/:task_id/cancel`：取消；
  - `GET /api/data/backup/:task_id/download`：下载，响应发完即删产物。
- 实现要点（与原实现一致）：
  - 同时只允许一个备份任务，重复提交返回同一 `task_id`；
  - 固定临时目录、启动清空；
  - 快照使用 `VACUUM INTO`（等价于原 sqlite backup API）；失败时回退打包 `.db/-wal/-shm`；
  - zip 使用 deflate 最快档，按 1MB 分块并可随时取消；
  - 压缩完成后立刻删除快照，只保留 zip；
  - 任务完成后保留 60 分钟，可下载一次。
- 权限：超级管理员（`user:manage`）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。
- 测试覆盖：完整生命周期（快照 zip 内含 `SQLite format 3` 文件头、进度 100）、下载后释放、已完成任务取消幂等、60 分钟过期自动清理。

### 下一步

- `data/fetch`、`data/today`、`data/kline/backfill`、`data/health`。

## 2026-12-21（第六十一轮：data 管理只读端点）

### 已完成

- **`dataadmin` 模块（2 / 12 个端点）**：
  - `GET /api/data/status`：池日期、最近 30 个日线日期、日线交易日数/股票数、数据库占用。
  - `GET /api/data/pool?kind=&start=&end=`：涨停/炸板/跌停池查询；`start` 为空取最新交易日；
    非法 kind 返回 400。
- **store**：SQLite 磁盘占用（主库 + WAL + SHM）、最近日线日期、日线覆盖统计、
  数据库路径注入。
- 未迁移：手工抓取、今日抓取、日线回补任务、备份/下载、数据体检（`health.py`）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（34 个测试包）。
- 测试覆盖：状态字段与计数、池默认最新日/区间/空结果/非法 kind、磁盘占用（含 WAL）。

### 下一步

- `data/backup`、`data/fetch` 等任务型端点；或 nationaltm ETL。

## 2026-12-21（第六十轮：前端按原源码整体移植，像素级对齐）

### 已完成

- 用**原前端源码**（Vue 3 + TypeScript）替换此前手写的简化前端：
  - 原 `src/`（19 个视图、组件、composables、alerts、utils、auth、router、styles.css）、
    `index.html`、`vite.config.ts`、`tsconfig.json`、`package.json` 整体移植；
  - 依赖与原工程一致（axios、echarts、marked、pinyin-pro、vue、vue-router）；
  - `npm ci` + `npm run build` 成功。
- 原前端直接对接 Go 后端运行（Vite 代理 `/api`）。
- **像素级核对**（同一库副本，Go 前端 :5173 vs Python 前端 :19988）：
  - `body` / `#app` / `.sidebar` / `.main` / `h1` 的 computed style **完全一致**
    （`stylesEqual: true`）；
  - 页面标题一致；`.panel` 7、`h3` 7、`button` 10 数量一致；
  - 文本差异仅来自运行时状态/数据：侧边栏折叠偏好（localStorage）、时钟、
    图表提示、以及外部行情抓取时序。

### 说明

- 前端不再维护两套实现；后续所有页面都来自原源码，功能天然一致。
- 未联调的页面依赖尚未迁移的后端端点，会按原界面的错误分支展示。

### 下一步

- 继续补齐后端剩余端点（nationaltm ETL、data、live/fundflow 外部源等），
  使所有原页面都能正常取数。

## 2026-12-21（第五十九轮：前端自选页联调）

### 已完成

- **`web/src/views/Watchlist.vue`**：
  - 自选列表（现价/涨跌幅/5·10·30·60 日涨幅/MA5·10·20·60）、6 秒行情轮询；
  - 添加/移除自选；
  - 分组：新建、删除、把选中股票加入分组、从分组移除。
- 路由 `/watchlist`（需登录，沿用 `watchlist:write` 权限提示）与顶栏入口。
- API 客户端补齐 watchlist / 分组 / 行情方法。
- **浏览器真实联调**（全新库 + 内置管理员）：
  - 登录后进入自选页；
  - 添加 `600000` → 行显示「浦发银行 10.50 +0.86%」；
  - 新建「测试分组」→ 选中股票 → 加入分组（1 只，chip 600000）→ 移除 → 删除分组。
- 生产构建通过。

### 说明

- 原自选页有 6 个页签（自选/曾涨停/可转债/竞价/美股/加密）；本轮迁移的是自选主页签，
  其余页签待后续。

### 下一步

- 选股页、回测页，以及自选页其余页签。

## 2026-12-21（第五十八轮：前后端联调）

### 已完成

- 启动 Go 后端（独立库副本，`:8080`）与 Vite 开发服务器（`:5173`），用内置浏览器真实联调：
  - **复盘页**：交易日下拉加载 469 个日期；数据卡片（涨停 37 / 炸板 27 / 跌停 57 /
    封板率 57.8% / 最高板 3 / 晋级率 21.4% / 成交额 2.0 万亿）；
    连板梯队、行业热度、板块排行、梯队明细均渲染；
    5 个 `/api/review/*` 请求全部由前端代理到 Go 后端。
  - **修复**：ECharts 在 `v-if` 容器挂载前初始化导致画布为空 → 改为 `await nextTick()` 后再渲染；
    补 `favicon.svg` 消除 404。
  - **登录页**：输入账号密码 → `POST /api/auth/login` → 写入 localStorage、
    角色 `admin`、顶栏显示「开发账号」、跳转 `/review`。
- 生产构建 `npm run build`（`vue-tsc --noEmit` + `vite build`）通过。

### 下一步

- 逐页迁移：自选、选股、回测、跟踪、组合、数据管理、报告、玄学、国家投资。

## 2026-12-21（第五十七轮：前端工程骨架 + 登录/复盘页）

### 已完成

- **`web/` Vue 3 + TypeScript + Vite 工程**：
  - Vue Router（`/login`、`/review`，支持 `requiresAuth` 元信息）；
  - axios 统一 API 客户端：自动附带 Bearer token、统一解包 `{code,message,data}`、
    统一错误消息；
  - 会话模块沿用原前端的 localStorage 键（`ffs-token` / `ffs-role` / `ffs-permissions` 等）；
  - 顶栏布局：品牌、导航、当前用户、登录/退出。
- **登录页**：账号（用户名或邮箱）+ 密码，成功后跳转原目标页。
- **每日复盘页**：
  - 交易日下拉与刷新；
  - 涨停/炸板/跌停/封板率/最高板/晋级率/成交额卡片；
  - 连板梯队、行业热度；
  - 情绪周期柱线图（ECharts 按需引入）；
  - 板块生态排行、梯队明细；
  - 加载/错误/空数据状态。
- **验证**：`npm install` + `npm run build`（`vue-tsc --noEmit` + `vite build`）成功；
  ECharts 按需引入把复盘页 chunk 从 1042KB 降到 508KB。
- 未完成：其余页面、生产静态托管与 nginx 配置。

### 下一步

- 逐页迁移（自选、选股、回测、跟踪、组合、数据管理、报告等）。

## 2026-12-21（第五十六轮：nationaltm 机构组合/修复/财报监控）

### 已完成

- **`nationaltm` 增至 13 / 20 个端点**：
  - `GET /api/nt/holder-portfolio?holder=&status=&confidence=`：
    单机构持仓组合，含市值/成本/浮盈、收益率、占比与重仓明细；
  - `GET /api/nt/repair-status`：历史成本修复统计（总数/已有历史成本/待修复/修复率）；
  - `GET /api/nt/report-monitor`：最新财报期与公告日监控，财报日列出涉及股票
    （`end_date` / `ann_date` 两类）。
- **store**：机构组合明细、修复统计、股东报告日期、按报告期列股票。
- 未迁移：同步/增量同步/测试数据/历史追溯/修复/重算等 ETL 任务与分析引擎。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（33 个测试包）。
- 测试覆盖：机构组合合计与占比（57.14%）、状态筛选、修复率 50%、
  财报日/非财报日监控与股票类型。

### 下一步

- ETL/同步端点（需任务与外部数据源）或前端界面。

## 2026-12-21（第五十五轮：nationaltm 概览与持仓列表）

### 已完成

- **`nationaltm` 增至 10 / 20 个端点**：
  - `GET /api/nt/overview`：持仓数、盈亏家数、平均收益率、成本口径收益率、
    浮动盈亏/持仓市值/成本（亿元）、更新时间；支持分组/状态/置信/指定机构筛选；
  - `GET /api/nt/positions`：持仓分页列表，含公告日相关子查询、
    排序白名单、搜索、持仓权重（按机构全部持仓市值计算）。
- **store**：概览聚合与持仓列表查询（参数化 SQL，无字符串拼接外部输入）。
- 未迁移：机构组合、修复状态、财报监控，以及同步/修复/重算任务与分析引擎。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（33 个测试包）。
- 测试覆盖：概览各项数值（收益率 5.0%、盈亏 0.01 亿、市值 0.21 亿、成本 0.2 亿、
  更新时间）、分组/状态筛选、持仓排序与权重、公告日、搜索、分页、非法排序退回。

### 下一步

- `nt/holder-portfolio`、`nt/repair-status`、`nt/report-monitor`。

## 2026-12-21（第五十四轮：nationaltm 详情类端点）

### 已完成

- **`nationaltm` 增至 8 / 20 个端点**：
  - `GET /api/nt/rank?limit=&sort_by=`：机构排行榜（按总收益或平均收益率）。
  - `GET /api/nt/detail/:ts_code`：持仓（含股票名称）+ 基本面 + 近三年 K 线 + 历史成本；
    查询失败时与原实现一样返回带 `error` 的空结构。
  - `GET /api/nt/detail/:ts_code/history-costs`：历史成本档案。
  - `GET /api/nt/history?ts_code=&holder=`：单股单机构历史持仓（按报告期升序）。
- **store**：机构排行 SQL、单股详情组合查询、历史成本、持仓历史。
- 未迁移：概览/持仓列表/机构组合/修复状态/财报监控，以及同步与修复任务、分析引擎。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（33 个测试包）。
- 测试覆盖：排行榜收益与排序、详情（最新持仓、名称、基本面、三年 K 线窗口、历史成本）、
  历史持仓顺序、非法排序参数退回默认。

### 下一步

- `nt/overview`、`nt/positions`、`nt/holder-portfolio`、`nt/repair-status`、`nt/report-monitor`。

## 2026-12-21（第五十三轮：nationaltm 基础只读端点）

### 已完成

- **`nationaltm` 模块（4 / 20 个端点）**：
  - `GET /api/nt/groups`：机构分组与最新一期持仓数（首项为全部）；
  - `GET /api/nt/statuses`：最新一期盈亏状态；
  - `GET /api/nt/confidence-levels`：A/B/C/D 四档分布（缺失补 0）；
  - `GET /api/nt/latest-date`：`nt_positions_analysis.update_time` 最大值。
- **store**：按股东名模式计数、状态去重、置信分布、最新日期。
- 未迁移：持仓列表/排行/详情/历史成本、同步与修复任务、分析引擎。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（33 个测试包）。
- 测试覆盖：分组计数（含 `is_latest=0` 排除）、状态、四档置信、最新日期。

### 下一步

- `nt/positions`、`nt/detail`、`nt/overview` 等读取端点。

## 2026-12-21（第五十二轮：pick-perf 补算任务）

### 已完成

- **`POST /api/pick-perf/run`**（异步）：滚动重算最近 N 个交易日，
  支持 `end`、`force`、`dates` 精确补算。
- **`GET /api/pick-perf/reconcile`**：孤儿 pending 日兜底重算（不重跑已有快照）。
- **`RunDate`**：
  - 按 `(日期, 策略)` 复用快照，未缓存才跑策略；
  - 写跑批留痕（含 0 信号与空仓原因）；
  - 按 `trade_calendar` 解析 T+1/T+2（日历缺失时退回池日期 + 14 天间隔防护）；
  - 回填四种买卖组合毛收益与成本后净收益；
  - T+1 封死涨停 → `untradable=1` 且净收益置空；
  - pending 原因分类：`calendar_gap` / `awaiting_date` / `suspended` / `no_kline`。
- **store**：交易日推算、明细与快照的分组批量 upsert、孤儿 pending 日期。
- 未迁移：信号 K 线外部补拉（缺 K 线时保持 pending）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（32 个测试包）。
- 端到端测试：两票一日，断言 T+1/T+2、`r_oo=2.857`、`r_cc=2.83`、
  T+1 一字封死票 `untradable=1` 且净收益为空、快照计数 2/2。

### 下一步

- `nationaltm`、剩余外部数据源端点，或最终统一对照。

## 2026-12-21（第五十一轮：pick-perf 汇总）

### 已完成

- **`GET /api/pick-perf/summary`**：
  - 分策略聚合四种买卖组合的平均收益、胜率、最好/最差、成本后净收益；
  - 只统计 `status='done'`；默认排除「回避」与 T+1 不可成交（`COALESCE(untradable,0)=0`）；
  - 0 样本策略补齐；附 `combo_labels`；
  - 额外返回：策略两两重叠度、已有信号日、区间计数（总数/已结算/待结算）、
    pending 原因构成。
- **store**：汇总聚合、重叠度（与汇总同口径）、日期、计数、pending 原因统计。
- 未迁移：`reconcile`（孤儿 pending 兜底）与 `run`（滚动补算）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（32 个测试包）。
- 测试覆盖：可买/回避/不可成交/待结算行的聚合口径、0 样本补齐、重叠度、
  日期、计数、pending 原因。

### 下一步

- `pick-perf/run` 滚动补算任务与 `reconcile`。

## 2026-12-21（第五十轮：pick-perf 明细与快照）

### 已完成

- **`GET /api/pick-perf/rows`**：收益明细分页。
  - 筛选：区间、策略、信号日、是否只看可买入；
  - 分页夹取（`page_size` 1~200）；
  - 名称缺失时按页回查股票池；
  - 附加语义化字段 `ret_auction_auction` / `ret_auction_close` /
    `ret_close_auction` / `ret_close_close`。
- **`GET /api/pick-perf/signals`**：读取 15:25 跑批快照并装配选股清单（不重跑策略）。
  - 快照缺失返回 `source=none` 与已跑策略列表；
  - 有可买票时清空空仓文案，否则沿用快照原因。
- **`GET /api/pick-perf/task/:tid`**：任务轮询。
- **store**：明细筛选/计数、快照读取。
- 未迁移：`summary`、`reconcile`、`run`（滚动补算）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（32 个测试包）。
- 测试覆盖：筛选/分页夹取、收益标签、名称兜底、可买入过滤；
  快照装配（gap 5.0、排除回避、无快照 source=none）。

### 下一步

- `pick-perf/summary` 与滚动补算任务。

## 2026-12-21（第四十九轮：fundflow 历史导入）

### 已完成

- **`POST /api/ff/import`**：导入外部补全的板块资金快照。
  - `rows` / `data` 二选一；单次上限 150 万行；
  - 日期接受 `YYYYMMDD` 或 `YYYY-MM-DD[THH:MM:SS]`，缺 code/biz 的行逐条丢弃；
  - 按 `(date, biz, code)` 幂等 upsert；同列集合的行合并成批量语句，
    未提供的列在冲突时保持原值；
  - 返回 `{ok, imported, dropped}`，权限 `data:write`。
- **store**：`SaveSectorFlow` 分组批量 upsert（列白名单）。
- `fundflow` 现迁移 6 / 10 个端点；剩余实时资金流、两个榜单、抓取。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（32 个测试包）。
- 测试覆盖：已有行局部更新（未提供列保持）、新行导入、非法行丢弃计数、空输入 400。

### 下一步

- 剩余 `fundflow` 外部端点，或 `nationaltm` / `game` 的下一步。

## 2026-12-21（第四十八轮：回测引擎）

### 已完成

- **事件驱动回测引擎** `modules/backtest`：
  - T 日信号 → T+1 开盘验证（弱转强要求高开、低吸类要求区间、其他不深低开）→
    T+2（或 `hold_days` 后）开盘卖出；
  - 封死涨停买不进（以信号日收盘为基准）、盘中止损（跳空按开盘价、一字板按理论价标注）；
  - 按个股自身序列定位 T+1/T+2（规避停牌）；
  - 汇总指标：胜率、盈亏比、最大回撤、逐日等权净值曲线、成本后净指标。
- **端点**：`POST /api/backtest`（异步）、`GET /api/backtest/task/:tid`、
  `GET /api/backtest/runs`。
- **store**：回测记录落库与最近记录查询。
- 未迁移：信号 K 线的外部补拉（`ensure_signal_klines`）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（32 个测试包）。
- 指标测试覆盖：空结果、三类收益的胜率/盈亏比/净值、最大回撤、净收益口径。

### 下一步

- pick_perf 与 `/api/pick-perf/*`。

## 2026-12-21（第四十七轮：picker 与 /api/pick）

### 已完成

- **picker**：
  - 单策略信号：以 `(上一交易日, d]` 窗口运行后按 `date == d` 过滤，
    同股同模式去重、评分降序、截断 `top_n`；
  - 选股清单装配：情绪周期、参考买入价（竞价=次日开盘 / 尾盘=当日收盘）、
    次日高开幅度、个股因子（连板/炸板/换手/成交额/封单/封板时间/行业）、
    名称兜底、空仓原因说明。
- **端点**：`POST /api/pick`（异步任务）、`GET /api/pick/task/:tid`。
- 策略运行异常会记录日志而不是静默变成 0 信号。
- 未迁移：`ensure_signal_klines` 的外部补 K。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试覆盖：信号去重/排序/截断、空仓原因四种分支。

### 下一步

- 回测引擎 `/api/backtest`。
- pick_perf 与 `/api/pick-perf/*`。

## 2026-12-21（第四十六轮：long-kong-long，9 套策略完成）

### 已完成

- **`long-kong-long` 龙空龙策略**：
  - 定龙：身位最高 → 封板最早 → 成交额最大；统计唯一性与板块梯队；
  - 情绪周期择时（主升/发酵/震荡/退潮）+ 成交额环比；
  - 四种信号：分歧转一致回封、总龙头主升、弱转强试错、空仓回避；
  - 每模式每日最多 3 条。
- 注册表分发新增 `long-kong-long`。
- **9 / 9 套策略全部迁移完成。**

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试构造两日数据：总龙头主升 92 分、二板弱转强试错 70 分、次日退潮回避 40 分。

### 下一步

- picker（选股装配）与 `/api/pick`。
- 回测引擎与 `/api/backtest`。
- pick_perf（T+1 收益统计）。

## 2026-12-21（第四十五轮：trend-resonance 策略）

### 已完成

- **`trend-resonance` 趋势共振策略**（Minervini SEPA 思想的 A 股适配）：
  - 候选池：快照 + 涨停池 + 当日成交额达标的日线（名称回查股票池）；
  - 8 条趋势过滤（均线多头排列、MA120 上行 ≥15 日、距 120 日高点 ≤25%、
    20 日涨幅处于候选前 30%、放量）；
  - 趋势强度加分 0~15；
  - 5 种买入信号：回踩 MA20、MACD 金叉（零轴上下）、均线粘合突破、
    缩量回调结束、趋势确认；
  - 全部本地日线，无外部依赖。
- 注册表分发新增 `trend-resonance`。
- 目前完成 **8 / 9** 套策略。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试用 260 根线性上升日线，断言趋势过滤通过、信号「回踩20均线企稳」、
  趋势加分后总分 95。

### 下一步

- 最后 1 套策略（long-kong-long）、picker、回测引擎。

## 2026-12-21（第四十四轮：zhaban-dip-buy 策略）

### 已完成

- **`zhaban-dip-buy` 策略**（涨停炸板次日低吸）：
  - 冲板高度（由涨停池倒推）、炸板次数、换手、收盘涨幅、MA5 生命线、
    当日成交均价线（VWAP）、收盘强度、板块共振、封板时间、情绪周期；
  - 12 类回避 + 可买入评分；
  - 负面清单一票否决；成交额门槛。
- 情绪环境计算抽成共享 `poolEnv`（`limit-up-pullback` 同步使用）。
- 注册表分发新增 `zhaban-dip-buy`。
- 目前完成 **7 / 9** 套策略。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试覆盖：冲板高度倒推、端到端信号（首板低吸、100 分、`peer_zt=2`、
  `above_vwap=true`、`env=发酵`）。

### 下一步

- 最后 2 套策略（long-kong-long、trend-resonance）、picker、回测。

## 2026-12-21（第四十三轮：xuanxue-wuxing 策略）

### 已完成

- **`xuanxue-wuxing` 策略**（玄学黄道五行）：
  - 行业五行映射 + 月令旺相 → 宜攻/宜避；
  - 建除吉凶与仓位上限；
  - 月相（满月 0.85 / 新月 1.10）、节气（吉节气 1.12）、2026 水逆（0.80）环境系数；
  - 五档分类（共振/宜攻/盘面强/随缘/避险）与基础分 × 环境系数；
  - 涨停池为候选，快照补名称（剔除 ST）。
- 注册表分发新增 `xuanxue-wuxing`。
- 目前完成 **6 / 9** 套策略。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试覆盖：分类矩阵、月相/节气/水逆、基础分、端到端信号（五行与强势五行写入 meta）与成交额门槛。

### 下一步

- 其余 3 套策略（long-kong-long、trend-resonance、zhaban-dip-buy）、picker、回测。

## 2026-12-21（第四十二轮：limit-up-pullback 策略）

### 已完成

- **`limit-up-pullback` 策略**（涨停缩量回调）：
  - 涨停日定位（最近一次涨停，距信号日 ≤ `max_gap`）；
  - 回调缩量（当日量比、回调期均量比）；
  - 回调不破位、回调深度限制、末端企稳（跌幅收窄/长下影/十字星）；
  - 情绪环境 gate（退潮期不买，震荡市需显式允许）；
  - 回避类：高位连板、破位、放量、深调；
  - 负面清单 + 成交额门槛。
- 环境计算复用池统计与 `marketcycle`（ST 剔除、封板率、最高板、成交额环比）。
- 注册表分发新增 `limit-up-pullback`。
- 目前完成 **5 / 9** 套策略。
- 未迁移：本地无日线时的外部补拉。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试用 6 日数据构造「涨停 → 缩量回调 → 企稳」，断言信号日、模式
  「首板·缩量回调·企稳」、满分 100、`ref_date` 与 `env=发酵`。

### 下一步

- 其余 4 套策略、picker、回测引擎。

## 2026-12-21（第四十一轮：money-flow 策略）

### 已完成

- **`money-flow` 策略**（龙头资金接力，仅当日涨停池）：
  - 从 K 线倒推连板身位（池里的 `consecutive` 历史常为空）；
  - 情绪周期（复用 review 概览 + 共享 `marketcycle`）；
  - 身位因子（3 板甜点位、5 板陷阱）、情绪 gate、封板率、资金档、封板质量、主线集群、量能健康；
  - 六种模式：三板主攻 / 高标接力 / 发酵试探 / 退潮回避 / 五板陷阱；
  - 回避类 `tradeable=false`。
- 注册表分发新增 `money-flow`。
- 目前完成 **4 / 9** 套策略。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试覆盖：身位推导、五种模式与封顶分数、2 板震荡不出信号、板块聚簇。

### 下一步

- 其余 5 套策略、picker、回测引擎。

## 2026-12-21（第四十轮：stock-skill 策略）

### 已完成

- **`stock-skill` 策略**（四大形态，互斥取最高分）：
  - 弱转强（烂板/涨停两种）；
  - 新龙头卡位（前高 ≥3 板且老龙头断板炸板 + 早封）；
  - 逆市加速（环境差：跌停 ≥10 或涨停 <20；秒板 / 早盘封板）；
  - 高辨识度核心（成交额排名 / 大额成交）。
- 负面清单 + 流动性门槛；成交额排名在过滤后的存活集上计算（与原实现一致）。
- 注册表分发新增 `stock-skill`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试构造两日数据，覆盖四种形态、成交额排名、老龙头卡位与无形态不出信号；
  并验证少于两个交易日返回空。

### 下一步

- 其余 6 套策略、picker、回测引擎。

## 2026-12-21（第三十九轮：closing-5pct 策略）

### 已完成

- **`closing-5pct` 策略**（收盘涨幅 ≥5% 四模型）：
  - 候选 = 涨停池 ∪ 炸板池（≥5%）∪ 全市场快照（5% ~ 涨停价-0.5%）；
  - 板块白名单（主板/创业板），科创板只作参考；
  - 负面清单一票否决；成交额门槛；
  - 四模型：烂板弱转强、高辨识度流动性、主升温和加速、大阳未封/诱多出货；
  - 输出统一的 `Signal`，回避类 `tradeable=false`。
- **统一截断**：`truncateSignals`（评分降序、日期升序、去重、`top_n × 交易日数`），
  `ma-break` 也已改用。
- **store**：`MarketSnapshot` 当日全市场快照。
- 注册表分发新增 `closing-5pct` / `closing_5pct`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试用单日构造数据覆盖五个模型的代表性结果（74/70/66/20/50），
  并验证板块过滤、成交额过滤、ST 否决、`top_n` 截断。

### 下一步

- 其余 7 套策略、picker、回测引擎。

## 2026-12-21（第三十八轮：ma-break 策略）

### 已完成

- **`ma-break` 策略**（MA20 放量突破 · 缩量小阳线入场）：
  - 涨停突破 MA20（前收 < MA20 且当日收盘 ≥ MA20）；
  - 量比分档：<3 回避、3~4 标准、4~6 偏大、≥6 放量过头；
  - 右侧（前 20 日涨幅 ≥5%）且可交易时加 8 分；
  - 突破后 1~10 个交易日内首个「缩量小阳线」作为入场信号；
  - 按评分→日期排序、去重并截断 `top_n × 交易日数`。
- **统一接口**：`internal/strategy` 新增 `Signal`、`Strategy` 接口与参数读取工具；
  `RunStrategy` 按名称分发（当前仅 `ma-break`，未知策略返回 400）。
- **store**：`KlineSeriesMany` 批量区间日线。
- 注意：`/api/pick` 尚需 picker，本轮只交付策略本体与测试。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试用一个 30 日构造数据，断言突破日、量比 4、评分 72、信号日、meta
  （`break_date`、`pull_days`），以及未知策略错误。

### 下一步

- 其余 8 套策略、picker、回测引擎。

## 2026-12-21（第三十七轮：strategy 注册表与日 K 接口）

### 已完成

- **策略注册表**：9 套策略的 `label` 与 `modes` 元数据。
  - 原实现是 dict，顺序即展示顺序；Go 用自定义 `MarshalJSON` 保持插入顺序。
- **`GET /api/strategies`**（需 `pick:run`）。
- **`GET /api/stock/:code/kline?start=&end=`**（公开只读）：
  - 默认最近 400 天到今日；
  - 区间未覆盖时返回已入库数据 + `error` 字段；
  - Go 版不触发外部抓取（原管理员分支未迁移）。
- 日 K 查询复用 `store.KlineRange`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试覆盖：注册表顺序/内容/JSON 合法性、日 K 区间、默认区间、未覆盖提示、未知代码。

### 下一步

- 逐套策略（从 `limit-up-pullback` 或 `ma-break` 开始）与回测引擎。

## 2026-12-21（第三十六轮：strategy 公共基础层）

### 已完成

- **`strategy` 公共因子**（`internal/strategy`）：
  - 板块口径：可交易白名单（主板+创业板）、沪深 A 股全口径、ST 判定；
  - 涨跌停幅度（仅按板块分档，ST 不降档）；
  - 小盘、涨跌幅、封板时间秒数、涨停统计解析、成交额排名、量能比；
  - `pack_meta`（剔除 nil、不转义 HTML）；
  - 下一个/上一个交易日。
- **成交假设与成本**（与原实现同一套常量）：
  - 一字板形态、封死涨停、跳空击穿止损；
  - 买入/卖出成交价与不可成交判定；
  - 成本后净收益率（往返 0.302%）。
- **负面清单**：ST、流动性、一字独食、连板透支（否决）；
  炸板未回封、超爆量分歧（警示）。标记排序后输出，保证稳定。
- **共享情绪周期**：新增 `shared/marketcycle`，`track` 与 `strategy` 共用同一实现。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（31 个测试包）。
- 测试覆盖：板块/ST/涨跌停、各类因子、pack_meta、成交价与成本、负面清单七类场景。

### 下一步

- 策略注册表与元数据、`GET /api/strategies`、`GET /api/stock/:code/kline`。
- 逐套策略与回测。

## 2026-12-21（第三十五轮：第二批统一新旧对照）

### 已完成

- 再次启动 Python（独立库副本）与 Go（独立库副本），对照 20+ 个已迁移端点：
  - xuanxue：calendar、daily、stock、backtest、predict、settle；
  - track：pool、ready、summary、backtest-stats、详情；
  - report：days、单日、正文、检索；
  - diary、watchlist（无行情）、backfill status、portfolio list。
- **完全一致**：上述除以下差异外全部逐字段一致。
- 对照发现并修复：
  - `xuanxue/predict`：涨停候选的 `industry` 应保留 NULL（原实现 `.get` 返回 None），
    我们之前填成了空串；
  - `xuanxue/predict`：涨停候选按代码升序处理，保证 `dropped` 顺序稳定；
  - `report` 缺报提示的星期映射（Go `Weekday` 以周日为 0，原实现以周一为 0）。
- 修复后复查：`predict` 与 `reports/days` **完全一致**。
- **已知差异**：`xuanxue/calendar/month` 的 `zt_count`。原实现用引用自身的字典推导，
  导致每个有涨停的日期恒为 1；Go 返回真实计数（K-022，待确认）。
- **数据漂移（非代码差异）**：运行中的 Python 实例会往自己的副本写新快照/跟踪行/组合净值，
  导致 `hot-rank snapshots`、`track pool/summary`、`portfolio list` 的差异。
  用共享时间戳/相同库核对后一致。

### 验证

- 对照端点逐字段一致（上述已解释项除外）。

### 下一步

- 确认 K-022 是否保留 Go 的正确计数。
- 继续 `strategy` / `nationaltm`。

## 2026-12-21（第三十四轮：backfill_admin）

### 已完成

- **`backfill` 管理模块（4 / 7 个端点）**：
  - `GET /api/admin/backfill?coverage=`：开关、范围、待补年份、可选覆盖度；
  - `POST /api/admin/backfill/delete`：整年删除日线、清除完成标记、失效缓存；
  - `POST /api/admin/backfill/rebuild-coverage`：重算按年汇总；
  - `POST /api/admin/backfill/market-amount`：外部成交额导入（校验范围、缺总额时沪深求和、幂等 upsert）。
- **store**：按年汇总重算、覆盖度读取、整年删除、股票代码数、显式成交额写入。
- 覆盖度读的是物化汇总表，不在轮询路径上聚合千万行日线（沿用原设计）。
- 未迁移：回补开关的后台 worker（`POST /api/admin/backfill`）、
  日更手动补跑与任务轮询（依赖调度器）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（29 个测试包）。
- 测试覆盖：默认状态与待补年份、完成标记、覆盖度（交易日/已覆盖/总代码数）、
  整年删除与汇总重算、成交额导入与各类非法输入。

### 下一步

- `strategy` 或 `nationaltm`；或补 backfill worker。

## 2026-12-21（第三十三轮：game 模拟游戏）

### 已完成

- **`game` 模块**：
  - 新建训练（异步任务，返回 `task_id`）；
  - 纯判断玩法（预测涨跌、命中率、最大/当前连击）；
  - 模拟交易玩法（买入/卖出/观望、费用、成本基准、已实现盈亏、
    最大回撤、胜率、同期买入持有基准）；
  - 快照（双盲时隐藏代码/名称/日期）、历史战绩分页、详情、删除。
- **store**：会话、步骤（按 `session_id+day` upsert）、成交、盲 K、级联删除。
- 已迁移 6 / 6 个路由；但**新建只支持日线 + 指定代码**：
  - 随机选股与当日分时模式未迁移；
  - 无本地日线时不自动补抓。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（28 个测试包）。
- 测试覆盖：双盲隐藏、参数校验（分时 501、缺代码、无日线）、纯判断命中与推进、
  交易买入/卖出/结算、历史/详情/删除。

### 下一步

- `strategy` 或 `nationaltm`；补齐 game 的随机/分时模式。

## 2026-12-21（第三十二轮：track 状态流转完成）

### 已完成

- **`RefreshOne`**：逐日写 `track_daily`（回调幅度、量比、支撑档、影线/十字星/企稳、
  MA5/MA10、斐波那契窗口），并推进：
  - 观察 → 回调（≥2 日且跌破涨停价）；
  - 超过 7 个交易日 → `expired/max_days`；
  - 破位 / 回调过深 / 派发 → `exited`；
  - 入场信号 → `ready`；ready 失去信号 → 回退 `pulling_back`。
- **`RefreshEntered`**：止损、止盈（2R）、移动止损（浮盈 8% 激活、回撤 3% 触发），
  并更新峰值与 meta。
- **`RefreshAll`**：先补入池、再推进所有 active 记录（默认 todo 视图，与原实现一致）。
- **`CatchUpPool`**：用「涨停池日期 − 已入池日期」差集补跑，逐日隔离失败。
- **异步端点**：`POST /refresh`、`POST /catch-up`、`GET /task/:tid`
  （复用进程内任务池；关闭时最多等待 15s）。
- **`track` 15 / 15 端点全部迁移。**

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（27 个测试包）。
- 测试覆盖：止盈/止损退出、破位退出与逐日明细、补跑差集与幂等。

### 下一步

- 生产库上与 Python 的逐票分值对照。
- 其他模块：`game`、`strategy`、`nationaltm`。

## 2026-12-21（第三十一轮：track 入场判定与情绪周期）

### 已完成

- **入场判定**（`entry.go`，四种信号，取最高分）：
  - 缩量回踩企稳（2~8 日、缩量、均量比、支撑、企稳、连续缩量/企稳加分、板块动量）；
  - 回马枪站上 5 日线（跌破后回升、量能比、MA5 支撑）；
  - 斐波那契窗口（3/5/8/13 日 + 企稳 + 回调区间 + 缩量）；
  - 断板反包（只认最新一根，间隔 ≤3 日）。
- **辅助判定**：派发形态、连续缩量、连续企稳。
- **情绪周期** `ClassifyCycle`：退潮优先 → 主升 → 发酵 → 震荡（阈值与原实现一致）。
- **共享值转换修正**：`dbval` 现在支持 Go 原生 `int`（此前测试用 int 会被当成 0），
  同时修正了据此发现的 tier 断言。
- 状态流转 `_refresh_one` / `refresh_all` 尚未接线（下一步）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（27 个测试包）。
- 测试覆盖：四种信号、最高分选择、退潮期无信号、周期六组阈值、序列判定。

### 下一步

- `_refresh_one`（逐日推进、退出条件）与 `refresh_all`、`catch-up`、`task` 端点。

## 2026-12-21（第三十轮：track 入池与手动加池）

### 已完成

- **入池引擎** `PoolFromLimitUp`：
  - 过滤科创板/北交所/老三板、ST/退市、成交额 < 2 亿、连板超过 3、已存在；
  - 用涨停日及前一日 K 线确定真实涨停价与四档支撑
    （一字板坍缩时用前一日结构补足）；
  - 原实现取区间内**最早**一根 K 线成交量作为 `zt_volume`，已如实复刻。
- **手动加池** `AddManual`：优先日 K，其次涨停池价格；已存在或无数据返回 0。
- **端点**：`POST /api/track/add`、`POST /api/track/pool-from/:date`。
- **store**：按代码+涨停日查询、区间日 K、白名单插入跟踪行。
- `track` 现迁移 12 / 15 个端点；剩余 `refresh`、`task/{tid}`、`catch-up`（状态流转）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 测试覆盖：入池过滤与幂等、涨停价/支撑/成交量取值、手动加池重复与无数据。

### 下一步

- 状态流转 `refresh_all`（逐日推进、入场/退出判定）与 `catch-up`。

## 2026-12-21（第二十九轮：xuanxue 预测与结算）

### 已完成

- **`/api/xuanxue/predict?date=`**：以前一交易日为基日，构建五行候选池。
  - 候选 = 昨日涨停池 ∪ 昨日收盘 ≥5% 未涨停；量比 ≥1.2；
  - 只保留涨停池来源（原项目回测结论）；
  - 技术过滤：60 日高点 ≥96% 且昨日未封板 → 标记「高位滞涨」并剔除；
  - 五行共振分档：共振/宜攻/盘面强/随缘，按档位、量比、涨幅排序；
  - 输出候选、分组、剔除项、强势五行等完整字段。
- **`/api/xuanxue/settle?date=`**：重建该日候选并结算次日表现
  （开盘/最低/最高/收盘涨幅、命中数、命中率）。
- **store**：批量日 K（按日期集合、按代码区间、按单日 OHLC）、股票名称表。
- **`xuanxue` 9 / 9 端点全部迁移完成。**

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（27 个测试包）。
- 测试覆盖：候选构建、量比、onlyZT 过滤、五行归属与分档、结算涨幅/命中率。

### 下一步

- 其他模块：`game`、`strategy`、`nationaltm`、`track` 引擎。

## 2026-12-21（第二十八轮：xuanxue 历史回测）

### 已完成

- **`GET /api/xuanxue/backtest?days=&end=`**：逐交易日回测宜攻/宜避五行的涨停强度。
  - `days` 夹在 1~250（参数层约束，避免 0/负数静默跑全表）；
  - 窗口取 `end` 之前最近 N 个交易日；
  - 每日输出干支、五行、建除、涨停数、宜攻/宜避、宜攻占比、五行分布（固定五键）。
- xuanxue 已迁移 7 / 9 个端点；剩余 `/predict`、`/settle`（依赖 predictor）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 测试覆盖：窗口范围、每日涨停数、五行固定五键、字段完整性、`days=0` 422、
  `end` 早于所有交易日 404。

### 下一步

- `/predict`、`/settle`（候选池与次日结算）。

## 2026-12-21（第二十七轮：xuanxue 个股五行分组）

### 已完成

- **`GET /api/xuanxue/stock/:date?wx=`**：当日涨停池按行业五行分组，
  每只股票附量比与 5 日涨幅。
  - 量比 = 当日量 / 前 5 个交易日均量（不含当日）；
  - 5 日涨幅 = 当日收盘 / 5 个交易日前收盘 - 1；
  - 每组按连板数降序；`wx` 命中时额外返回该组与 `total`。
- **store**：指定日期集合的日线片段查询、date 之前最近 5 个日线日期。
- xuanxue 已迁移 6 / 9 个端点；剩余 `/backtest`、`/predict`、`/settle`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 测试覆盖：量比 2.0 / 5 日涨幅 10.0、缺失历史为 null、未收录行业跳过、
  连板排序、`wx` 过滤、无池 404。

### 下一步

- `/backtest`（历史回测）、`/predict`、`/settle`。

## 2026-12-21（第二十六轮：xuanxue 行业五行与盘局引擎）

### 已完成

- **行业五行映射**（115 个行业，逐个从原 `industry_wx.py` 生成）。
- **五行盘局引擎** `DailySignal`：
  - 涨停池行业聚合到五行，计算占比；
  - 月令旺相 → 宜攻/宜避，计算宜攻占比；
  - 建除仓位上限，并在临近假期时按假期长度动态降仓
    （≥7 天 1/3、4~6 天 0.4、≤3 天 1/2）；
  - 输出强势五行（占比 > 1/5，按占比降序）。
- **端点**：`/api/xuanxue/industries?wx=`、`/api/xuanxue/daily?date=`、
  `/api/xuanxue/daily/:date`。
- **store**：`HolidayLengthWithin`（未来 N 个自然日内最近连续休市天数）。
- xuanxue 已迁移 5 / 9 个端点；剩余 `/stock/{date}`、`/backtest`、`/predict`、`/settle`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（27 个测试包）。
- 测试覆盖：行业总数与过滤、非法五行、五行各 1 家时的占比/强势判定/宜攻占比、
  空池、涨停池读取与 404/422、假期降仓。

### 下一步

- `/stock/{date}`（量比与 5 日涨幅）、预测与结算。

## 2026-12-21（第二十五轮：xuanxue 日历引擎）

### 已完成

- **玄学日历引擎** `modules/xuanxue/calendar.go`：
  - 使用 `github.com/6tail/lunar-go v1.4.8`（与 `lunar-python` 同作者、同版本）。
  - 复刻干支、纳音、建除、旬空、农历、节气、五行旺相休囚死与宜攻/宜避。
- **端点**：`GET /api/xuanxue/calendar?date=`、`GET /api/xuanxue/calendar/month?month=`
  （整月每日要素 + 涨停数）。
- 锚点用**镜像内的 lunar-python 实测**核对；原文档中 2025-01-29 的
  「旬空戌亥 / 建除除」有误，实测为「辰巳 / 收」。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（27 个测试包）。
- 测试覆盖：三个日期锚点（干支/旬空/纳音/建除/月柱/农历）、五行状态完整性、
  非法日期、整月日历（31 天、涨停数、首尾日期）、参数校验、nil store。

### 下一步

- 五行行业映射、玄学引擎 `/daily`、预测/结算。

## 2026-12-21（第二十四轮：report 模块）

### 已完成

- **`report` 每日报告模块（4 / 4 个端点）**：
  - `GET /api/reports/days`：日期树、总数、最新日期、来源、缺报提示；
  - `GET /api/reports/days/:date`：某日报告列表；
  - `GET /api/reports/content?date=&name=`：正文与元信息，含路径穿越防护；
  - `GET /api/reports/search?q=&limit=`：全文检索，`items` 截断但 `total`/`date_hits` 完整。
- 本地目录优先（`STOCK_REPORT_DIR` / 自动探测），目录不存在或为空时回退 GitHub API（5 分钟缓存，支持 token）。
- 分类规则、日期解析、生成时间解析、缺报检查（15:30 边界、交易日历优先）与原实现一致。
- 权限 `reports:read`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（26 个测试包）。
- 测试覆盖：分类/日期/生成时间、日期树与缺报、单日列表与 404、正文与路径穿越、检索截断与 `date_hits`。

### 下一步

- `xuanxue`、`game`、`nationaltm` 或 `strategy`。

## 2026-12-21（第二十三轮：track 支撑计算与只读接口）

### 已完成

- **`track` 支撑与仓位计算**（`support.go`）：
  - 四档支撑（含一字板坍缩用前一日结构补足）；
  - 最近支撑档、斐波那契窗口、下影线/十字星/企稳形态、MA、量价背离；
  - 胜率映射与半凯利仓位（上限 30%）。
- **`track` 只读接口（5 个）**：
  - `GET /api/track/pool`：筛选、排序白名单、`todo` 视图、默认过滤终态；
  - `GET /api/track/pool/:tid`：详情 + 逐日明细；
  - `GET /api/track/ready`；`GET /api/track/summary`；`GET /api/track/backtest-stats`。
  - 池列表附凯利仓位，entered 行附浮动盈亏。
- **`track` 操作类接口（5 个）**：
  - `POST /pool/:tid/confirm`：ready → entered，合并 meta（入场价/止损/峰值/移动止损标记）；
  - `POST /pool/:tid/exit`：entered → exited，记 `manual_exit` 与东八区退出日；
  - `DELETE /pool/:tid` 与 `DELETE /pool`（批量）：与旧实现一致标记 exited/manual；
  - `POST /purge`：默认 `dry_run=true`；**修正原实现先删明细导致空头排列行残留的顺序缺陷**（D-020）。
- **store 扩展**：跟踪池筛选/详情/明细、字段白名单更新、与旧实现一致的「移除=标记 exited/manual」、废票清理、近 7 日汇总。
- 权限 `data:write`（与原系统一致）。
- 已迁移 10 / 15 个端点；未迁移：状态流转引擎、手动加池、`pool-from`、`catch-up`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 测试覆盖：支撑位三组（正常/一字板/无前值）、最近支撑、斐波那契、K 线形态、MA、量价背离、胜率与凯利（与 Python 对照值）、池视图/排序/终态、详情 404、ready、summary、回测统计。

### 下一步

- track 状态流转引擎（`refresh_all`、入池、补跑、purge）。

## 2026-12-21（第二十二轮：cb-volume 观察池）

### 已完成

- **`cb_volume` 观察池**（1/2 端点：`GET /api/cb-volume/pool`）：
  - 最近 15 个交易日窗口；日历缺失时退回池内已有日期（新 → 旧）。
  - 每只转债只出现一次并归入最近一次放量档位，`times` 记窗内次数。
  - 返回转债与正股映射、放量日快照（价格/涨幅/成交额/倍数）。
  - 缓存 300s，权限 `watchlist:write`。
- **store 扩展**：放量池存在性、区间行、最近日期。
- 未迁移：空库懒补全与 `POST /api/cb-volume/backfill`（依赖外部行情源）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 测试覆盖：空池、档位/次数、正股映射、日历空洞。

### 下一步

- `track`（状态机 + 凯利仓位）。

## 2026-12-21（第二十一轮：portfolio 搜索补全 + zengzt）

### 已完成

- **`portfolio/search` 智能补全**：接入腾讯 `smartbox`，支持股票/ETF/LOF/分级基金，
  解析 `\uXXXX` 转义，失败降级为本地结果；portfolio 现 8/8 端点完整。
- **`zengzt` 曾涨停观察池**（1/1 端点）：
  - 最近 15 个交易日窗口（以 `trade_calendar` 为准）；
  - 每票只出现一次并归入最近一次档位，`times` 记窗内次数；
  - 日历空洞里的日期落入「更早(8-15日)」档且 `days_ago=null`；
  - 同档按日期倒序、再按代码排序；返回 `slots` 计数、`as_of`、`trading_days`；
  - 缓存 300s，权限 `watchlist:write`。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（22 个测试包）。
- zengzt 测试覆盖：档位/次数/日历空洞/排序、空日历。
- smartbox 测试覆盖：类型映射、unicode 转义、limit、HTTP 成功与失败降级、空查询。

### 下一步

- `cb_volume` 观察池、`track` 或 `game`。

## 2026-12-21（第二十轮：portfolio 模块）

### 已完成

- **`portfolio` 模块（8 / 8 个端点）**：
  - 新建、分页列表、搜索、详情、改名、买卖、刷新行情、删除。
  - 佣金万 2.5 双向、印花税 0.05% 仅股票卖出、一手 100 股/份。
  - 买入按含费金额更新加权成本；卖出计算已实现盈亏并累计到 `realized`。
  - 净值按**成交日**收盘价估算，避免补录历史交易污染当日净值；
    快照含最大回撤、胜率、未实现盈亏、仓位权重。
  - 整组要求 `portfolio:write`（与原系统一致）。
- **store 扩展**：组合/持仓/成交/净值 CRUD、最新与指定日 K 线、
  股票池名称与模糊搜索。
- 未迁移：`/search` 的腾讯智能补全（当前只查本地股票池）、
  无本地 K 线时的外部补抓。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- portfolio 测试覆盖：费用口径（与 Python 对照值）、新建/详情、
  买入现金与加权成本、卖出已实现盈亏、现金不足、整手/金额/持仓/代码校验、
  金额折算手数、改名/删除、分页、本地搜索。

### 下一步

- `/portfolio/search` 的腾讯补全、`game` 或 `track`。

## 2026-12-21（第十九轮：diary 导入修复 + watchlist 模块）

### 已完成

- **修复日记导入解析**（D-019，经用户批准）：标签行不再被最后一个小节吞掉，
  md/txt 均支持全角/半角冒号。
- **`watchlist` 模块（13 / 13 个端点）**：
  - 自选列表（可选行情与区间涨幅）、添加（幂等）、单条/批量删除、提醒阈值、
    批量行情（5s 缓存）、**批量导入**（上限 500，事务化，非法代码逐条返回）。
  - 分组：列表（含条目）、新建/修改/删除、条目加入/移除。
  - 区间涨幅与 MA 由本地 `daily_kline` 计算并缓存 1 小时。
- **store 扩展**：自选与分组的完整 CRUD、批量删除级联、事务化导入、
  最近收盘价、MA/区间涨幅计算（只取需要的 bar）。
- **共享**：`marketclock` 统一市场状态（live 与 watchlist 共用）。
- 未迁移：本地无 K 线时的外部补抓（原实现会抓 180 天日 K）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- watchlist 测试覆盖：幂等添加、行情/名称补全、区间数据、批量删除级联、
  分组 CRUD、提醒落库、行情缓存、MA/区间涨幅数值。

### 下一步

- `watchlist/import`、`track` 或 `portfolio`。

## 2026-12-21（第十八轮：diary 模块）

### 已完成

- **`diary` 模块**（10 / 10 个端点）：
  - 保存（按 date 唯一键 upsert）、按日读取、分页列表、删除、情绪选项、
    盈利曲线、自动填充、导入、导出（json/md/txt）、清空。
  - 保存时自动补市场指标（来自 review 概览 + market_amount，失败静默）。
  - 分页参数与 Python 一致：`page_size` 夹到 1..200，`page` 夹到 `[1,pages]`。
  - `profit_pct` 接受 `""`（前端清空 number 输入框）。
  - 导入支持结构化行与 `_raw`/`_fmt` 文本解析（md / txt）。
  - 导出保留 `Content-Disposition` 与文本格式；非 json/md 一律按 txt。
- **store 扩展**：日记的 upsert、筛选分页、计数、删除、清空、盈利序列、
  全量导出、逐条导入；写入列有白名单。
- **共享**：未引入新依赖。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- diary 测试覆盖：保存/更新、校验（mood/rating/date）、`""` 盈利点、
  列表筛选与分页夹取、删除/清空、盈利序列、md/txt 导出、空库导出、
  md 文本导入、导入校验、自动填充合并。
- 本地 HTTP 冒烟：保存 → 列表 → md 导出（含附件头）→ 删除 → 重复删除 404。

### 下一步

- `watchlist` / `track` / `portfolio` / `game` 等写路径模块。
- 已迁移模块的统一对照（本次未跑 Docker）。

## 2026-12-21（第十七轮：统一新旧对照）

### 已完成

- 启动 Python 对照实例（独立库副本）与 Go 服务（独立库副本），
  对已迁移端点做 JSON 深度比较。
- **完全一致**：
  - `trading-day`（含 `date_`、周末判定）、`trade-calendar`
  - `review/overview`、`ladder`、`sector`（单日与区间）
  - `ff/dates`、`ff/board`、`ff/history`、`ff/rank-history`（按日与按代码）
  - `live/changes`、`yesterday-zt/stats`、`yesterday-zt/detail`
  - `hot-rank/history`（同一快照戳）
- **有解释的差异**：
  - `review/emotion` 的成交额：Python 用交易所官方口径，Go 用腾讯/东财/tdx，
    约 0.1% 差异（K-018）。
  - `hot-rank/snapshots`、`trend`、`evolution`：对照期间 Python 实例的调度器
    往它自己的副本写入了新快照，窗口整体位移；同一快照戳的 `history` 完全一致。
  - `hot-rank/history?ts=<Python 新写入的戳>` 在 Go 侧 404，属同一原因。
- **对照中发现**：东财 `push2his` 会间歇性不可达（当时 `curl` 返回空）。
  为此新增 tdx 指数成交额作为第三级兜底（元 → 亿元），
  保持「tdx 优先」的既定原则。

### 验证

- 除上述已解释项外，所有对照端点逐字段一致。

### 下一步

- 继续迁移剩余模块（strategy / track / data / diary / portfolio / game 等）。

## 2026-12-21（第十六轮：电报分页修复 + 同花顺决策）

### 已完成

- **修复 K-020**：财联社电报 `pages>1` 时把游标写回 `last_time`，不再重复请求同一页
  （D-017，经用户批准；Python 原系统未改动）。
- **同花顺两端处置（D-018）**：`/api/live/ths/changes`、`/ths/popularity`
  保留路径并统一返回 503「同花顺数据源在 Go 版不可用」，
  与原路由在上游不可用时的状态一致。
- 评估文档 `analysis/05-ths-alternatives.md`：tdx 无法替代事件流/人气榜，
  备选为东财替代、503 或 Python sidecar；用户选择 503。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 新增测试：电报真实分页；同花顺两端 503 信封。

### 下一步

- 统一新旧接口对照。
- 继续迁移剩余模块（strategy / track / data / diary 等）。

## 2026-12-21（第十五轮：live 电报与昨涨停）

### 已完成

- **`GET /api/live/telegraph`**：财联社电报。
  - 复刻签名（参数排序 → SHA1 → MD5）、分类映射、当日时间窗、分页游标、
    `has_more` 判定；响应带市场状态。
- **`GET /api/live/yesterday-zt`**：东财昨涨停今日表现。
  - 非交易日/无数据时向前回退最多 7 个自然日；
  - 价格字段 `/1000` 还原，其余保留两位小数；
  - 用腾讯行情补高开比 `(今开/昨收-1)*100`，行情失败时保持 nil。
- **数值兼容**：新增 `shared/numutil.Round`，用 `big.Rat` 精确保留二进制值并做
  十进制 half-even，复刻 Python `round()`；`review`、`live` 已统一使用。
  （`RoundToEven(x*100)` 在 12.345 等值上与 Python 不一致。）
- `live` 现迁移 5 / 7 个端点；`/ths/changes`、`/ths/popularity` 依赖同花顺原生 SDK。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 测试覆盖：签名固定向量、电报分页与当日窗口、越界日期终止；
  昨涨停字段映射、高开比、日期回退、无数据、rc 异常；
  `numutil.Round` 与 Python 的对照向量。

### 待确认

- 原电报实现 `pages>1` 时 `last_time` 未更新，会重复请求同一页；
  Go 端保持相同行为，是否修复待定（见 known-issues）。

### 下一步

- 评估同花顺两个端点在 Go 端的替代方案。
- 对已迁移模块做统一新旧对照。

## 2026-12-21（第十四轮：live 盘面动态）

### 已完成

- **`live` 模块（3 / 7 个端点）**：
  - `GET /api/live/changes?type=&filter_st=&limit=`：东财盘口异动。
    复刻 8201 等类型白名单、ST/4/9 前缀过滤、时间倒序、
    「同一只票当日第几次出现」在截断前统计，返回 `{type,type_name,items,total,n}`。
  - `GET /api/live/yesterday-zt/stats?days=`：落库的昨涨停按日聚合
    （红盘率/晋级率/高开率/平均振幅/平均涨幅/大面数）。
  - `GET /api/live/yesterday-zt/detail?date=`：某日明细。
- **store 扩展**：昨涨停明细与按日聚合 SQL（与原实现同口径）。
- 未迁移：`/telegraph`、`/yesterday-zt`（外部抓取）、`/ths/changes`、
  `/ths/popularity`（依赖同花顺原生 SDK）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 测试覆盖：异动类型白名单、ST/板块过滤、时间排序、次数统计、limit 截断、
  rc 异常；昨涨停聚合口径与明细排序。

### 下一步

- `/telegraph`（财联社签名分页）与 `/yesterday-zt`（东财 + 腾讯高开比）。
- 同花顺两个端点需评估 tdx 或其他 Go 方案。

## 2026-12-21（第十三轮：热榜分时）

### 已完成

- **`GET /api/hot-rank/intraday?code=`**：
  - 腾讯 `web.ifzq` 分时优先，东财 `push2delay trends2` 兜底；
  - 两源都为空/失败返回 502，缺 code 返回 400。
- **腾讯源** `Intraday`：解析 `HHMM price volume amount`，`pre_price` 沿用原实现的首分钟价。
- **东财源** `Intraday`：解析 `f51..f58`；原 Python 把 trend 当 dict，
  实际是逗号分隔字符串，这里按字符串解析并记录差异。
- 至此热榜 7 个端点全部迁移（`/live`、`/intraday`、`/capture`、`/snapshots`、
  `/history`、`/trend`、`/evolution`）；「拟合快照」兜底仍未迁移。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 测试覆盖：腾讯/东财分时解析、主源失败后的降级、空结果 502、缺 code 400。

### 下一步

- 对已迁移模块做统一新旧接口对照。
- `live` 盘面动态模块。

## 2026-12-21（第十二轮：热榜实时抓取与落库）

### 已完成

- **三平台热榜抓取**（`hotrank/sources.go`）：
  - 同花顺 `fuyao` 热股榜；
  - 东方财富人气榜（POST）；
  - 淘股吧人气榜（带 Referer，校验 `status`/`dto`）。
  - 使用 `json.Decoder.UseNumber()` 保留原始数字文本，复刻 Python 的 int/float 区分。
  - 行情补全：腾讯批量快照补齐现价、涨跌幅与名称。
- **`GET /api/hot-rank/live`**：当前 25 分钟档已有快照则读库（`from_db=true`），
  否则实时抓取；附较上一档名次变化。
- **`POST /api/hot-rank/capture`**：抓取并幂等落库；按 D-015 修正原接口无鉴权的问题，
  现在要求 `data:write`。
- 腾讯源新增通用 `Snapshots`（名称/现价/涨跌幅/成交额/换手/市值）。
- 仍未迁移：`/intraday`（分时）、拟合快照生成。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 测试覆盖：三平台解析与截断、淘股吧异常状态、行情补全、`live` 读库分支、
  `capture` 落库与重复抓取幂等。

### 下一步

- `/api/hot-rank/intraday`（分时）。
- 对已迁移模块做统一新旧对照。

## 2026-12-21（第十一轮：hot-rank 数据库类端点）

### 已完成

- **`hotrank` 模块**（4 / 7 个端点）：
  - `GET /api/hot-rank/snapshots`：全部快照小时（倒序）。
  - `GET /api/hot-rank/history?ts=`：某时点三平台榜单，附较上一档名次变化
    （`rank_delta` 负值=名次上升）。
  - `GET /api/hot-rank/trend?code=&source=&days=`：个股热度/名次轨迹。
  - `GET /api/hot-rank/evolution?source=&hours=`：平台近 N 小时名次演化热力图，
    最多 60 只，按最新名次排序。
- 名称补全走 `stock_list`，带 5 分钟进程内缓存（与原实现一致）。
- **store 扩展**：快照时间、单小时快照、上一小时、区间、个股轨迹、股票名称表。
- 未迁移：`/live`、`/intraday`（外部抓取）、`/capture`（写操作）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- hotrank 测试覆盖：快照倒序、历史名次差、名称补全、404 场景、趋势区间、
  source 为空的行为、演化排序与序列、非法参数、25 分钟粒度。

### 下一步

- 对 review / fundflow / hotrank 做一轮新旧接口对照。
- 迁移 hot-rank 的外部抓取（三平台）。

## 2026-12-21（第十轮：fundflow 只读端点）

### 已完成

- **`fundflow` 只读模块**（5 / 10 个端点）：
  - `GET /api/ff/dates`：东财 + 财联社快照日期并集。
  - `GET /api/ff/board?date=&biz=&win=`：板块资金排行；本地逐日滚动求和，
    本地天数不足时按原口径回退；当日仅财联社数据时返回 `src=cls`。
  - `GET /api/ff/history?code=&biz=&days=`：单板块逐日资金历史（含名称解析）。
  - `GET /api/ff/rank-days?board=`：榜单落库日期。
  - `GET /api/ff/rank-history?board=&code=&date=&days=`：个股逐日名次或当天整榜。
- **store 扩展**：`sector_fund_flow(_cls)` 按来源查询、窗口、代码名、历史；
  `ff_amount_top` / `ff_cyb_weight` 的白名单查询（表名/列名绝不拼接外部输入）。
- **共享值转换** `shared/dbval`：统一动态行到 string/float/int 的转换，
  review 已改用。
- 未迁移：`realtime-flow`、`cyb-weight-top`、`market-amount-top`、`fetch`、`import`
  （依赖外部数据源与写操作）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- fundflow 测试覆盖：日期并集、win=1 排行与排序、滚动窗口累计、
  财联社降级、无数据、板块历史、榜单日期/个股序列/整榜、非法 board。

### 下一步

- `hot-rank` 只读端点。
- `fundflow` 的实时资金流与两个榜单（外部源）。

## 2026-12-21（第九轮：成交额抓取）

### 已完成

- **两市成交额抓取链**（`modules/marketamount` + 数据源）：
  - 腾讯 `qt.gtimg.cn`（GBK 解码），必须通过双重时间戳校验
    （日期等于目标交易日、时间 ≥ 15:00）；
  - 东方财富 `push2his` 指数日线 f57 作为降级；
  - 两市各自独立降级，只有都拿不到才算失败；
  - `Ensure` 幂等落库（已有 total 直接返回 cached），`Backfill` 自愈补抓。
- `store.SaveMarketAmount`：total 仅在两市都有值时计算，银行家舍入。
- `review` 情绪序列接入：先补齐成交额再读取，与原实现的调用顺序一致。
- **端到端验证**：5 个交易日的情绪序列成交额全部补齐，
  与 Python 对照值相差约 0.1%（Python 优先使用交易所官方口径，Go 暂用
  腾讯/东财降级源；K-018 记录为部分解决）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 单元测试：腾讯时间戳/GBK、东财解析、成交额 Ensure 缓存与失败、Backfill。

### 下一步

- 评估交易所官方成交额源（SSE / SZSE）以消除 0.1% 差异。
- 继续 `fundflow` / `hot-rank` / `live` 只读模块。

## 2026-12-21（第八轮：新旧接口对照）

### 已完成

- 用现有镜像启动 Python 对照实例（挂载**生产库副本**），Go 端使用另一份独立副本，
  对已迁移端点做 JSON 深度比较（数值容差 1e-9）。
- **完全一致**：
  - `/api/trading-day?date_=`（含周末判定）
  - `/api/trade-calendar?year=`
  - `/api/review/overview?date=`（除成交额字段）
  - `/api/review/ladder?date=`
  - `/api/review/sector?date=` 与区间模式
  - `/api/auth/me`
  - `/api/sentiment/index`（清空 Python 侧 Redis 后）
- **唯一差异**：`review/overview` 与 `review/emotion` 的 `amount` / `amount_chg`。
  原因：Python 会对缺失交易日实时抓取两市成交额，Go 端只读库中已有数据（K-018）。
- 对照中发现并修复：
  - 原 `/api/trading-day` 的实际参数名是 `date_`（FastAPI 未加 alias）；
    Go 端现在同时接受 `date` 与 `date_`。
  - `/api/health` 缺少 `pool_dates` 字段，已补上。
- 对照中发现部署风险：宿主机进程与 Docker 容器通过 bind mount 同时访问同一
  SQLite/WAL 会报 `file is not a database`（K-019）。

### 验证

- 除上述成交额字段外，所有已迁移端点逐字段一致。

### 下一步

- 迁移成交额抓取以关闭 K-018。
- 继续 `hot-rank` / `fundflow` / `live` 等只读模块。

## 2026-12-21（第七轮：review 模块）

### 已完成

- **`review` 模块** `modules/review`（5 个端点）：
  - `GET /api/review/dates`（缓存 180s）
  - `GET /api/review/overview?date=`（缓存 300s）
  - `GET /api/review/emotion?start=&end=`（缓存 300s）
  - `GET /api/review/ladder?date=`（缓存 300s）
  - `GET /api/review/sector?date=|start=&end=`（不缓存）
- 复盘引擎口径与原 `review/engine.py` 一致：剔除 ST、连板封顶 6 档、
  封板率/炸板率、晋级率、成交额环比、行业热度、连板梯队、板块生态。
- 舍入使用 `math.RoundToEven` 以贴近 Python 的银行家舍入。
- **store 扩展**：`GetPool`（动态列映射，保留真实表字段）与
  `MarketAmountRange`。
- 已知差异：`emotion` 不再对缺失交易日抓取两市成交额（K-018）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- review 测试覆盖：ST 剔除、封板/炸板率、晋级率、成交额环比、梯队排序、
  行业平局稳定性、单日/区间板块生态、情绪序列、最近窗口。

### 下一步

- 旧库行为对照（用生产库副本逐端点 diff）。
- `hot-rank` / `fundflow` / `live` 等只读模块。

## 2026-12-21（第六轮：前端决策更正 + sentiment 模块）

### 已完成

- **前端语言决策更正为 TypeScript**（D-010）：`AGENTS.md`、`DESIGN.md`
  已同步（Vue 3 + TypeScript、`<script setup lang="ts">`，避免滥用 `any`）。
- **撤销 asynq**（D-016）：恢复进程内任务池，asynq 依赖已从 `go.mod` 移除。
- **`sentiment` 模块** `modules/sentiment`：
  - `GET /api/sentiment/index`：抓取 AShareHub 公开页 `mo-data` 中的 `sent_idx`；
  - Redis 缓存 10 分钟；上游失败时回退旧缓存并标注 `stale` + `error`；
  - 无缓存时返回 502；
  - 解析器与 stale 回退均有单元测试。
- 缓存层新增 `GetJSON` / `SetJSON`，供需要 stale 语义的模块使用。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。

### 下一步

- `review` 只读模块（5 个端点，依赖复盘引擎）。

## 2026-12-21（第五轮：指数模块、交易日接口）

### 已完成

- **任务池保持进程内实现**：曾短暂改为 asynq，按用户要求撤销（D-016），
  恢复 `tasks.Manager`（`Submit`/`Get`/`Wait`，结果 TTL 2 小时），asynq 依赖已移除。
- **交易日 HTTP 接口**：`GET /api/trading-day`、`GET /api/trade-calendar`，
  接入 Redis 缓存（1h / 24h）。
- **指数模块** `modules/indices`：`/api/indices/minute`、
  `/api/indices/kline`，腾讯源，5s / 1h 缓存；解析与聚合逻辑有单元测试
  （httptest fixture）。
- **共享时间工具** `shared/timeutil`：固定东八区与日期格式，消除各模块重复定义。
- **访问日志修复**：错误响应的状态码从错误类型推导，不再把 400 记成 500。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 本地启动验证：`/api/trading-day` 正常与非法日期（400）、
  `/api/trade-calendar`；无 Redis 时缓存降级且 API 正常。

### 下一步

- `sentiment`、`review` 只读模块。


## 2026-12-21（第四轮：P0 横切能力）

### 已完成

- **Redis 缓存层** `internal/platform/cache`：
  - TTL、按前缀失效（边界过滤，`api:review` 不误删 `api:reviewx`）；
  - 30s 熔断冷却，Redis 不可用时直接回源；
  - 同 key single-flight；
  - key 由完整参数对象生成，修复原实现「位置参数不入 key」的缺陷；
  - 使用 miniredis 覆盖缓存命中、并发合并、前缀失效、熔断降级。
- **后台任务池** `internal/platform/tasks`：
  - 与旧 `tasks.py` 相同的契约（`running/done/error`、结果 TTL 2 小时、错误截断 500 字）；
  - `Wait(ctx)` 支持优雅关闭；含 TTL 清理与取消测试。
- **共享数据访问** `internal/store`：
  - 两套交易日语义（`PoolDates` vs `TradeCalendar`）分开命名；
  - `IsTradingDay`（未收录返回 nil）、半开区间、最近 N 日、前一交易日；
  - `meta` 读写与 `fetch:{kind}:{date}` 幂等标记，格式与旧系统一致。
- **数据源接口拆分**：删除「万能 Provider」，改为 `QuoteProvider`、
  `KlineProvider`、`InstrumentProvider`、`Closer` 小接口，模块按需依赖。
- 配置新增 `[cache]` 段与环境变量（`CACHE_ENABLED`、`REDIS_ADDR` 等）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。

### 下一步

- 交易日服务接入 HTTP（`/api/trading-day`、`/api/trade-calendar`）。
- 后台任务接入具体模块（选股/回测/跟踪等）。
- 开始 P1 只读模块：`indices`、`sentiment`、`review`。

## 2026-12-21（第三轮：原项目深度分析）

### 已完成

- 对原 Python 项目完成四份子系统深度分析，报告位于
  `docs/migration/analysis/`：
  - `01-infra-data.md`：启动/配置/数据库/store/缓存/鉴权/调度；
  - `02-market-data.md`：28 个外部数据源、降级链、熔断、tdx 替代性；
  - `03-strategy-auction-review.md`：9 套策略、回测、跟踪、竞价、复盘、pick_perf；
  - `04-routers-features.md`：24 个路由文件的端点清单、权限、缓存、副作用。
- 汇总文档 `analysis/00-summary.md`：跨子系统结论、必须冻结的计算口径、
  安全缺口、对 Go 工程的影响与迁移优先级。
- 用 tdx 源码核对了其能力清单（行情/K 线/分时/竞价/行业/板块/除权因子/F10/
  资金统计等）。
- 根据分析结果对齐 SQLite 连接参数：`busy_timeout=30000`，不启用外键
  （与原系统一致）。

### 关键结论

- 数据层是迁移核心：47+ 表、1024 万行日线、`meta` 幂等标记、两套交易日语义。
- `injoyai/tdx` 可替代 A 股行情/K 线/分时/指数/代码表/行业/除权因子等基础链路，
  但无法替代涨停池、资金流、热榜、资讯、美股/加密等同花顺/东财/平台数据。
- 成本（往返 0.302%）、涨跌停幅度、情绪周期阈值、策略窗口相关性、回测净值
  算法、AQS 权重等数值口径必须冻结并做黄金样本对拍。

### 下一步

1. 与用户确认 `00-summary.md` 第 10 节的 5 个待确认问题
   （共库/共缓存、目标数据库、旧 token 窗口、安全修正、多副本）。
2. 补齐 P0 横切能力：Redis 缓存、后台任务、Repository/upsert、交易日服务、
   数据源能力接口拆分。
3. 按 P1 优先级迁移只读模块。

## 2026-12-21（第二轮：数据库基线 + 认证）

### 已完成

- 数据库基线：从原项目 `stock.db` 导出完整 schema 为
  `backend/migrations/0001_baseline.sql`（49 张表、30 个索引）。
- 迁移执行器 `platform/database/migrate.go`：
  - `schema_migrations` 版本表；
  - 按文件名顺序执行，每个迁移独立事务；
  - 对已有 `meta` 表的旧库只登记基线、不重复建表；
  - 幂等，可重复执行。
- 认证模块 `internal/modules/auth`：
  - PBKDF2-SHA256 密码哈希/校验（与 Python 格式完全兼容，含固定向量测试）；
  - 会话 token（只存 sha256，7 天过期）、登出、过期清理；
  - 角色/权限：`super_admin` / `admin` / `viewer`，9 个权限点；
  - 旧版稳定 token 兼容为虚拟 super_admin；
  - 登录 / 登出 / me（游客身份）；
  - 用户管理：列表、角色选项、创建、修改、删除、重置密码，
    含内置管理员与「最后一名超级管理员」保护。
- HTTP 路由：`/api/auth/{login,logout,me}`、`/api/users*`（`user:manage`）。

### 验证

- `gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过。
- 端到端（真实进程 + 全新 SQLite）：
  - 启动时执行全量基线迁移并种子内置管理员；
  - `POST /api/auth/login` 返回 token 与权限；
  - 带 token 访问 `/api/users` 返回分页数据；
  - `/api/auth/me` 返回主体；
  - 登出后 token 立即失效；
  - SIGTERM 优雅退出。

### 下一步

1. Redis 缓存层（熔断 + single-flight）。
2. 只读公共模块：`review`、`hot-rank`、`fundflow`、`indices`、`sentiment`。
3. 数据管理与回补，接入通达信数据源。

## 2026-12-21（第一轮：盘点 + 基础工程）

### 已完成

- 阶段 A 初步盘点：项目定位、技术栈、规模、模块清单
  （`01-project-overview.md`、`03-module-inventory.md`）。
- 功能矩阵初版（`feature-matrix.md`），全部业务模块仍待深度分析。
- 阶段 B 架构设计：
  - `docs/architecture/overview.md`
  - `docs/architecture/backend.md`
  - `docs/api/api-inventory.md`
  - `docs/api/response-standard.md`
- 阶段 C 基础工程（Go + Echo v5）：
  - Go 模块 `github.com/fireinrain/fight-for-stock/backend`
  - 配置加载（TOML + 环境变量）、结构化日志、SQLite 连接
  - 统一响应信封与集中错误处理
  - 中间件：RequestID、Recover、AccessLog、CORS、BodyLimit
  - `/api/health`、`/api/ready`
  - 优雅关闭、Dockerfile、Makefile、README、`.env.example`
  - `marketdata.Provider` 接口 + 通达信（tdx）适配器骨架
- 验证：`gofmt`、`go build ./...`、`go vet ./...`、`go test ./...` 全部通过；
  本地启动后 `curl /api/health`、`/api/ready` 返回正常，SIGTERM 优雅退出。

### 下一步（建议顺序）

1. 建立数据库基线：导入原 schema、迁移执行器、Repository 基础设施。
2. 迁移 `auth` / `users`（PBKDF2 兼容），打通受保护路由。
3. 迁移只读公共模块（`review`、`hot-rank`、`fundflow`、`indices`、`sentiment`）。
4. 迁移数据管理与回补（`data`、`backfill_admin`），接入 tdx 数据源。
5. 迁移策略与回测（`strategy`、`backtest`）。
6. 迁移自选/竞价/跟踪/游戏/组合/日记/报告/玄学/国家投资。
7. 迁移调度任务与 Redis 缓存。
8. 迁移 Vue 前端（JavaScript）。
9. 新旧系统行为对照、测试、切换与回滚验证。

> 状态说明：基础工程可运行；业务功能尚未迁移，不能宣称重构完成。
