# 数据库方言设计（SQLite → MySQL / PostgreSQL）

> 目标：当前生产库仍是 SQLite，但代码结构为「以后无缝切到 MySQL 或 PostgreSQL」做好准备。
> 本文是设计文档；实现按第 7 节分阶段推进。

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

## 2. 现状与障碍（已核查）

| 障碍 | 现状 |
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
migrations/
├── sqlite/0001_baseline.sql …
├── mysql/0001_baseline.sql …
└── postgres/0001_baseline.sql …
```

- SQLite 迁移集 = 现有文件（移动，不改内容）。
- MySQL / PostgreSQL 迁移集由基线**一次性转换**生成：类型映射（`TEXT`/`VARCHAR`/`DOUBLE`/`INTEGER`），
  去掉 `AUTOINCREMENT`，主键与索引保留同名。
- 转换脚本入库（`scripts/gen_schema.py`），并用「两种方言建库后逐表比较列/索引」作为校验。
- `schema_migrations` 表按方言独立。
- 以后新增迁移必须同时提供三份 SQL（CI 校验文件齐全）。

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
| P1 | `Dialect` 接口 + PG 占位符重写器 + `upsertGrouped` 方言分支 + `InsertReturningID` | ✅ 已完成（2026-12-23）：方言接口与三种实现、引号/注释感知的 `?`→`$n`、Upsert 子句、`QuoteIdent`、`TableExistsQuery`、`ReturningID`、Store 注入；6 组单测 + 45 个测试包通过。`Open` 的驱动切换仍留待 P2。 |
| P2 | 三份迁移集 + `migrate.go` 方言化 + schema 转换脚本 | ✅ 已完成：PostgreSQL（pgx + 重写驱动）与 MySQL（原生 `?`）均建库 49 表并通过集成测试 |
| P3 | 标识符引用审查 + 方言差异 SQL | ✅ 完成：驱动层统一改写（PG `$n`、MySQL 冲突语法/`REPLACE`/保留字）；`Dialect.Concat`/`ILike`；`LastInsertId` 方言化。已在 **PostgreSQL 16 与 MySQL 8 上真实启动服务**（登录、自选读写）。剩余仅完整页面级回归 |
| P4 | `cmd/migrate-db` 数据迁移与校验 | ◐ 已实现并验证 SQLite→PostgreSQL（4 行样例：49 表扫描、行数校验通过、重复执行幂等）；MySQL 目标走同一代码路径，待容器验证 |
| P5 | 备份/恢复、文档、CI 矩阵 | ◐ 已加 `db-matrix.yml`（PostgreSQL/MySQL service 容器跑集成测试）；备份策略已在 deployment.md 说明（非 SQLite 用 pg_dump/mysqldump） |

## 8. 风险

- **CI 成本**：每方言都跑全量测试会明显变慢，建议核心包 + DB 集成测试跑三方言，其余跑 SQLite。
- **保留字/大小写**：MySQL 与 PG 更严格，需逐条审查存量 SQL。
- **并发语义**：SQLite 单写者与 MySQL/PG 的隔离级别不同，事务用例要重新验证。
- **驱动差异**：pgx 不支持 `LastInsertId`、参数风格不同、时间类型更严格。
