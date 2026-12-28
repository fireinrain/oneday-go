# 数据库方言设计（SQLite → MySQL / PostgreSQL）

> 目标：默认仍用 SQLite，同一份代码只改配置即可连接 MySQL 或 PostgreSQL。
> 本文是设计文档；第 7 节的阶段 P1~P5 均已完成（见该表）。

## 1. 目标与非目标

**目标**
- 同一份 Go 代码，只改配置即可连接 SQLite / MySQL / PostgreSQL。
- 数据可通过工具迁移，迁移后可回滚。
- 行为（查询结果、事务、幂等写入）在三方言下一致。
- 有自动化测试证明三方言下的核心路径。

**非目标**
- 同时多方言读写同一库。
- 为方言引入 ORM；继续使用 `database/sql` + 手写 SQL。
- 现在就改变生产库。

## 2. 立项基线与已解决障碍（2026-12-23 快照）

> 下表是设计时核查到的起点，不是当前状态；各项已在第 7 节 P1~P5 中解决或以方言接口/生成脚本替代。当前三方言运行时均可用，SQLite 仍是默认。

| 初始障碍 | 立项时现状 |
|---|---|
| 驱动 | 只有 `glebarez/go-sqlite`（纯 Go） |
| 配置 | `config.SQLitePath()` 对 `mysql://` / `postgresql://` 直接报错 |
| 占位符 | 66 个文件使用 `?`；PostgreSQL 需要 `$1,$2…` |
| Upsert | 15 处 `ON CONFLICT … DO UPDATE`；MySQL 需 `ON DUPLICATE KEY UPDATE` |
| 其它 SQLite 专有 | `INSERT OR REPLACE`、`PRAGMA`、`sqlite_master`、`VACUUM INTO`（备份） |
| 迁移脚本 | 基线是 SQLite DDL（`0001_baseline.sql` + `0002_…`） |
| 自增主键回填 | 依赖 `LastInsertId()`；pgx 不支持，需要 `RETURNING id` |
| 保留字 | 列名含 `rank`、`status`、`date` 等；MySQL 8 对 `rank` 等保留，必须统一引用标识符 |
| 并发写 | SQLite 单写者；MySQL/PG 行级并发，事务语义要重新验证 |

## 3. 目标架构

```
                       ┌─────────────────────────────┐
  config (DSN) ───────►│ database.Open(cfg)          │
                       │  ├─ driver: sqlite/mysql/pg │
                       │  ├─ Dialect (接口)          │
                       │  └─ *sql.DB + 连接池参数     │
                       └──────────────┬──────────────┘
                                      │
                 ┌────────────────────┴─────────────────────┐
                 │ Store / Repository（沿用现有调用方式）      │
                 │  · 普通查询：? 占位符                        │
                 │  · 冲突写入：dialect.Upsert(...)            │
                 │  · 标识符：dialect.QuoteIdent(...)          │
                 └────────────────────┬─────────────────────┘
                                      │
                       ┌──────────────┴──────────────┐
                       │ SQL 重写层（仅 PG 需要）       │
                       │  ? → $1,$2 …（驱动包装器）     │
                       └─────────────────────────────┘
```

### 3.1 Dialect 接口

```go
// internal/platform/database/dialect.go
type Dialect interface {
    Name() string                       // sqlite | mysql | postgres
    Placeholder(n int) string           // ? / ? / $n
    QuoteIdent(s string) string        // "x" / `x` / "x"
    Upsert(table string, conflict []string, cols []string) string // ON CONFLICT / ON DUPLICATE KEY
    InsertOrReplace(table string, cols []string) string
    TableExistsQuery() string          // sqlite_master / information_schema
    SupportsReturning() bool           // pg: true
    BackupStrategy() string            // file copy / mysqldump / pg_dump
}
```

要点：
- **占位符重写集中一处**：PostgreSQL 通过包装 `driver.Driver` 在 `Prepare/Exec/Query` 前把 `?` 改为 `$n`。现有 66 个文件的 SQL 不需要改。MySQL 原生支持 `?`。
- **Upsert 集中一处**：`store.upsertGrouped` 是唯一构造冲突语句的地方（15 处调用都经过它），改为调用 `Dialect.Upsert`。
- **标识符引用**：新增 `Dialect.QuoteIdent`，先用于新代码；存量 SQL 在切换 MySQL 前统一审查（`rank` 等列名必须引用）。
- **LastInsertId**：封装 `store.InsertReturningID(ctx, tx, query, args)`：SQLite/MySQL 用 `LastInsertId`，PostgreSQL 用 `RETURNING id`。
- **Schema 探测**：`migrate.go` 的 `tableExists` 按方言选择 `sqlite_master` 或 `information_schema`。
- **备份**：SQLite 用现有快照；MySQL/PG 用 `mysqldump` / `pg_dump`（外部工具）或逻辑导出端点。

### 3.2 驱动与连接池

| 方言 | 驱动 | 连接池 |
|---|---|---|
| SQLite | `glebarez/go-sqlite`（纯 Go） | 10/5，WAL，busy_timeout 30s |
| PostgreSQL | `github.com/jackc/pgx/v5/stdlib` | 按 CPU/部署配置，预 ping |
| MySQL | `github.com/go-sql-driver/mysql` | 同上，启用 `parseTime`、`charset=utf8mb4` |

配置沿用原项目的 URL 形式：`mysql+pymysql://…` / `postgresql+psycopg2://…` 会被归一化为驱动 DSN。

## 4. Schema 与迁移

**原则**：Go 代码维护一份「逻辑 schema」，每种方言各有一份 DDL 迁移集。

```
migrations/                    # SQLite 基线（根目录）
├── 0001_baseline.sql
├── 0002_call_auction_daily_stat.sql
├── …
├── 0008_portfolio_corporate_action_identity.sql
├── mysql/                     # 与根目录同名的 MySQL DDL
│   └── 0001_baseline.sql … 0008_…
└── postgres/                  # 与根目录同名的 PostgreSQL DDL
    └── 0001_baseline.sql … 0008_…
```

- SQLite 迁移集为根目录文件（`go:embed` 直接加载），按顺序执行。
- MySQL / PostgreSQL 迁移集由根目录 SQLite 迁移转换生成：类型映射（`TEXT`/`VARCHAR`/`DOUBLE`/`INTEGER`），
  去掉 `AUTOINCREMENT`，主键与索引保留同名；生成脚本为
  `backend/scripts/gen_mysql_schema.py` 与 `backend/scripts/gen_pg_schema.py`。
- 生成后的 DDL 仍必须人工检查并提交；PostgreSQL 自增列需确认序列默认值（见 `0008`）。
- `schema_migrations` 表按方言独立。
- 以后新增迁移必须同时提供三份 SQL（CI 与集成测试校验文件齐全）。

## 5. 数据迁移

提供 `cmd/migrate-db`：

```
migrate-db --from sqlite:///data/stock.db --to postgres://…
```

- 逻辑导出：按表读取 → 批量写入目标库（分批、事务、可断点续传）。
- 顺序：schema → 基础表 → 派生表。
- 校验：每表行数 + 关键聚合（如 `daily_kline` 的 `COUNT(*)/MIN(date)/MAX(date)`）。
- 回滚：目标库保留迁移前快照；切换前不删除源库。

## 6. 兼容性核对清单

| 特性 | SQLite | MySQL | PostgreSQL |
|---|---|---|---|
| `?` 占位符 | ✅ | ✅ | ❌ → 重写为 `$n` |
| `ON CONFLICT … DO UPDATE` | ✅ | ❌ → `ON DUPLICATE KEY UPDATE` | ✅ |
| `INSERT OR REPLACE` | ✅ | `REPLACE INTO` | `INSERT … ON CONFLICT DO UPDATE` |
| `||` 字符串拼接 | ✅ | ❌（默认）→ `CONCAT` | ✅ |
| `substr` / `COALESCE` / `ROUND` | ✅ | ✅ | ✅ |
| `PRAGMA` / `sqlite_master` | ✅ | 用 `information_schema` | 用 `information_schema` |
| `VACUUM INTO` 备份 | ✅ | mysqldump | pg_dump |
| `LastInsertId` | ✅ | ✅ | ❌ → `RETURNING` |
| `rank` 等保留字 | 宽松 | 严格 | 严格 |
| `LIKE` 大小写 | ASCII 不敏感 | 依赖排序规则 | 敏感（可用 `ILIKE`） |

## 7. 分阶段计划

| 阶段 | 内容 | 验收 |
|---|---|---|
| P1 | `Dialect` 接口 + PG 占位符重写器 + `upsertGrouped` 方言分支 + `InsertReturningID` | ✅ 已完成（2026-12-23）：方言接口与三种实现、引号/注释感知的 `?`→`$n`、Upsert 子句、`QuoteIdent`、`TableExistsQuery`、`ReturningID`、Store 注入；6 组单测通过；当时 `Open` 的驱动切换留待 P2。 |
| P2 | 三份迁移集 + `migrate.go` 方言化 + schema 转换脚本 | ✅ 已完成：PostgreSQL（pgx + 重写驱动）与 MySQL（原生 `?`）均建库并完成基线 49 表集成测试（此后新增 0003~0008） |
| P3 | 标识符引用审查 + 方言差异 SQL | ✅ 完成：驱动层统一改写（PG `$n`、MySQL 冲突语法/`REPLACE`/保留字）；`Dialect.Concat`/`ILike`；`LastInsertId` 方言化。已在 **PostgreSQL 16 与 MySQL 8 上真实启动服务**（登录、自选读写）。剩余仅完整页面级回归 |
| P4 | `cmd/migrate-db` 数据迁移与校验 | ✅ 已完成：SQLite→PostgreSQL 与 SQLite→MySQL 8 均验证（基线 49 表扫描、行数校验通过、重复执行幂等、中文 utf8mb4 正确） |
| P5 | 备份/恢复、文档、CI 矩阵 | ✅ `db-matrix.yml` CI 矩阵；应用内备份支持三方言（非 SQLite 为逻辑导出，可恢复到空库） |

## 8. 风险

- **CI 成本**：每方言都跑全量测试会明显变慢，建议核心包 + DB 集成测试跑三方言，其余跑 SQLite。
- **保留字/大小写**：MySQL 与 PG 更严格，需逐条审查存量 SQL。
- **并发语义**：SQLite 单写者与 MySQL/PG 的隔离级别不同，事务用例要重新验证。
- **驱动差异**：pgx 不支持 `LastInsertId`、参数风格不同、时间类型更严格。


## 9. 2026-12-28 关键数据路径集成测试补充

- 业务 SQL 不要直接写 SQLite 专属的 `INSERT OR REPLACE` / `INSERT OR IGNORE` 并依赖驱动统一改写；统一使用 `Dialect.UpsertSuffix` 或显式方言分支（`UpsertNTStockBasic` 已修正，PostgreSQL 上不再报 `syntax error at or near "OR"`）。
- 自增主键：SQLite `INTEGER PRIMARY KEY` 自动分配、MySQL 生成脚本使用 `AUTO_INCREMENT`，PostgreSQL 生成脚本可能遗漏序列；`0008_portfolio_corporate_action_identity.sql` 补上 `portfolio_corporate_action.id` 序列默认值。新增自增表须在三方言迁移测试中实际插入验证。
- 唯一键错误映射：认证仓储的唯一冲突不能只匹配 SQLite 文案，需识别 PostgreSQL `23505` 与 MySQL `1062`（`modules/auth/repository.go` 已按驱动错误类型判断）。
- 并发写入：SQLite 下避免“事务内先 SELECT 再写入”的升级写锁模式；`SaveDiary` 改为单条原子 UPSERT（MySQL 用 `LAST_INSERT_ID(id)`，SQLite/PG 用 `RETURNING id`），`ApplyPortfolioCorporateAction` 改为先抢占账本唯一键再更新关联行，避免 `SQLITE_BUSY` 与重复入账。
