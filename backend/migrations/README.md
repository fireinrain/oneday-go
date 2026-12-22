# 数据库迁移

原项目数据库为 SQLAlchemy Core 管理的 SQLite（默认），并有 47+ 张表。
迁移策略：

1. **优先共库**：Go 版本直接使用原项目的 `stock.db`，前期只读，避免双写。
2. **基线 schema**：从原库导出 schema 作为迁移基线（只记录，不改结构）。
3. **增量迁移**：所有结构变更必须以编号 SQL 文件提交，经审查后执行。
4. **兼容性**：迁移期间不得修改字段语义、主键、索引、状态值、金额精度、
   时区或 NULL 语义。

> 迁移执行器与基线文件待建立（见 `docs/migration/known-issues.md` K-007）。

## 当前实现

- 执行器：`backend/internal/platform/database/migrate.go`
- 脚本内嵌：`backend/migrations/embed.go`（`//go:embed *.sql`）
- 版本表：`schema_migrations(version, applied_at)`
- `0001_baseline.sql`：原库完整 schema 快照（不含数据）。
  - 新库：直接执行建表；
  - 已由 Python 初始化的旧库（存在 `meta` 表）：只登记为已应用，不重复建表。

新增迁移：创建 `000N_描述.sql`，在独立事务中执行；已发布文件不得修改。
