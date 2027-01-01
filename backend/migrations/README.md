# 数据库迁移

原项目数据库为 SQLAlchemy Core 管理的 SQLite（默认），主库 48 张表；
执行 `0002` 后为 49 张表，执行 `0003` 后新库为 53 张表，执行 `0004` 后新库为 55 张表，执行 `0005` 后新库为 56 张表，执行 `0006` 后仍为 56 张表（仅给 `nt_history_cost` 增加口径字段）。
迁移策略：

1. **优先共库**：Go 版本直接使用原项目的 `stock.db`，前期只读，避免双写。
2. **基线 schema**：从原库导出 schema 作为迁移基线（只记录，不改结构）。
3. **增量迁移**：所有结构变更必须以编号 SQL 文件提交，经审查后执行。
4. **兼容性**：迁移期间不得修改字段语义、主键、索引、状态值、金额精度、
   时区或 NULL 语义。

## 当前实现

- 执行器：`backend/internal/platform/database/migrate.go`
- 脚本内嵌：`backend/migrations/embed.go`（`//go:embed *.sql`）
- 版本表：`schema_migrations(version, applied_at)`
- `0001_baseline.sql`：原库完整 schema 快照（不含数据）。
  - 新库：直接执行建表；
  - 已由 Python 初始化的旧库（存在 `meta` 表）：只登记为已应用，不重复建表。
- `0002_call_auction_daily_stat.sql`：竞价按日汇总表（原系统由启动 `create_all` 建）。
- `0003_wencai_subscriptions.sql`：问财收藏 / 策略订阅 / 运行记录 / 入选明细 4 张表。
- `0004_adjust_factor.sql`：复权因子与同步状态 2 张表（`adjust_factor` / `adjust_factor_sync`）。
- `0005_portfolio_corporate_actions.sql`：`portfolio_position` 新增 `opened_at`（当前持仓段起算日）；新增 `portfolio_corporate_action` 公司行动账本表（送转加股、配股扣款、现金分红，按 `(portfolio_id, code, ex_date)` 幂等）。
- `0006_nationaltm_history_cost_v2.sql`：`nt_history_cost` 新增 `basis_date`、`calc_version`（仍为 56 张表）。
- `0007_wencai_global_scope.sql`：移除 `wencai_favorite` / `wencai_subscription` 的 `user_id` 与用户级唯一约束，改为全局 `question_hash` 唯一；历史重复问句保留最小 id，重复订阅关联运行/入选明细一并清理。
- `0008_portfolio_corporate_action_identity.sql`：PostgreSQL 手工方言补丁——`0005` 生成的 `portfolio_corporate_action.id` 遗漏自增序列，现绑定 `portfolio_corporate_action_id_seq` 并 `setval` 兼容存量行；SQLite/MySQL 为空操作占位，保持三方言版本号一致（后续重新生成基线时可吸收该修正）。
- `postgres/`、`mysql/`：由 `backend/scripts/gen_{pg,mysql}_schema.py` 从基线生成的方言迁移集，
  由 `MigrateDialect` 执行；除经审阅的方言修正（如 `0008`）外不要手工改生成文件，改基线后重新生成并人工核对（重点检查 PG 自增序列）。
- **Python 共库兼容**：Python 项目先启动时可能已建出与 Go 迁移重叠的表/列，但 Go 的 `schema_migrations` 里尚无对应记录。迁移执行器在 `adoptExistingSchema` 中处理：四张问财表已存在且主表含 `question_hash` 时登记 `0003`（旧 `user_id` 结构后续由 `0007` 升级）；问财已是无 `user_id` 的全局结构时同时登记 `0007`；`nt_history_cost` 已有 `basis_date` 时只补缺失的 `calc_version`，避免重复 `ADD COLUMN`。新库与未受 Python 影响的旧库仍按原 SQL 顺序执行。
- 连接串通过 `STOCK_DATABASE_URL` 指定（`sqlite:///...`、`postgres://...`、`mysql://...`），
  数据迁移工具见 `cmd/migrate-db`。

新增迁移：创建 `000N_描述.sql`，在独立事务中执行；已发布文件不得修改。
