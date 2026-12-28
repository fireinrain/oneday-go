# 文档索引

> 本目录分三类，阅读或修改前先看文档顶部的状态说明：
>
> - **现状文档**：描述当前代码与运行方式，随实现更新。
> - **迁移过程**：决策、进度、功能矩阵、已知问题；最新状态在前，历史轮次归档不改写。
> - **历史快照 / 原项目分析**：保留日期与原始结论，只用于追溯，不代表当前实现。
>
> 根目录另有 [README.md](../README.md)（项目说明与命令）、[AGENTS.md](../AGENTS.md)（Agent 工作准则）、
> [DESIGN.md](../DESIGN.md)（**历史**重构提示词手册）、[api.md](../api.md)（API 文档入口）。

## 从哪里开始

- 第一次接触项目：根目录 [README.md](../README.md) → 本文 → [migration/status.md](migration/status.md)。
- 改代码前：读 [architecture/overview.md](architecture/overview.md)、[architecture/backend.md](architecture/backend.md) 与相关模块文档。
- 改路由 / 权限 / 请求体后：更新 `docs/api/openapi.yaml`（`cd backend && make openapi`），跑 `go test ./...`。
- 完成一轮工作后：同步 `status.md`、`feature-matrix.md`、`known-issues.md`、`decisions.md`，并替换 `progress.md` 最近一轮记录（最新在顶部）。

## 现状

| 文档 | 内容 |
|---|---|
| [migration/status.md](migration/status.md) | 一页现状（2026-12-28 同步）：总体结论、基线、质量门禁、审查处置与当前边界 |
| [migration/feature-matrix.md](migration/feature-matrix.md) | 功能矩阵（逐模块状态、证据与遗留边界） |
| [migration/known-issues.md](migration/known-issues.md) | 已知问题：未解决 / 已接受边界、已解决 |
| [migration/data-lineage.md](migration/data-lineage.md) | 外部数据源、表写入来源与接口数据血缘 |
| [architecture/overview.md](architecture/overview.md) | 总体架构、模块数量、分层与依赖方向、前端交互约定 |
| [architecture/backend.md](architecture/backend.md) | 后端目录、装配、中间件、任务池、防错护栏、测试与契约 |
| [architecture/deployment.md](architecture/deployment.md) | 单二进制、Docker、数据卷、单实例约束、CI/CD |
| [architecture/database-dialects.md](architecture/database-dialects.md) | SQLite/MySQL/PostgreSQL 方言设计、三套迁移与已知差异 |
| [architecture/marketdata-capabilities.md](architecture/marketdata-capabilities.md) | 行情数据源能力矩阵与 fallback 规则 |
| [architecture/beijing-exchange-exclusion.md](architecture/beijing-exchange-exclusion.md) | 北交所 / 北证 / 新三板全系统排除边界与存量清理 |
| [architecture/corporate-action-ledger.md](architecture/corporate-action-ledger.md) | 组合公司行动账本（送转/配股/分红）口径与历史边界 |
| [architecture/agent-architecture-rules.md](architecture/agent-architecture-rules.md) | 架构重构专项规则与落地位置 |
| [audit/technical-debt.md](audit/technical-debt.md) | 技术债清单（架构优化后剩余项与 2026-12-27 性能优化记录） |

## API

| 文档 | 内容 |
|---|---|
| [api/openapi.yaml](api/openapi.yaml) | **API 契约权威来源**（自动生成，覆盖全部 `/api` 路由、认证、权限、请求体与错误信封） |
| [api/README.md](api/README.md) | 契约生成/校验流程、新增路由约定与当前边界 |
| [api/api-inventory.md](api/api-inventory.md) | 当前 Go 服务模块、权限模型与端点索引 |
| [api/response-standard.md](api/response-standard.md) | 统一响应信封、错误码与安全约束 |
| [api.md](../api.md) | 入口页；早期手工接口清单已归档到 [archive/api-manual-legacy.md](migration/archive/api-manual-legacy.md)（不再维护） |

## 迁移过程

| 文档 | 内容 |
|---|---|
| [migration/decisions.md](migration/decisions.md) | 决策记录（D-xxx，含三方言、复权、北交所排除、安全与契约） |
| [migration/progress.md](migration/progress.md) | 2026-12-28 最近轮次（最新在顶部，按时间倒序） |
| [migration/archive/progress-rounds-131-152-pre-audit.md](migration/archive/progress-rounds-131-152-pre-audit.md) | 历史轮次：2026-12-21 ~ 2026-12-27（编号 131–152，含重号） |
| [migration/archive/progress-rounds-1-130.md](migration/archive/progress-rounds-1-130.md) | 历史轮次：2026-12-21 ~ 2026-12-24（第 1–130 轮） |
| [migration/status-2026-12-24.md](migration/status-2026-12-24.md) | 历史状态快照（2026-12-24），保留日期前缀，不再回改 |
| [migration/01-project-overview.md](migration/01-project-overview.md) | 历史分析快照：原 Python 项目定位、技术栈与规模（2026-12-21） |
| [migration/03-module-inventory.md](migration/03-module-inventory.md) | 历史分析快照：原 Python 后端模块与端点清单（2026-12-21） |

> 计划中的 `02-database-analysis.md` 未单独成文，数据库相关依赖见 `01` 与
> `analysis/01-infra-data.md`。轮次编号说明：历史归档与 2026-12-28 全局审查后重新起算的
> 137–151 存在重号（如 12-25 第 151、12-21 第 137–139），引用时请带日期。

### 原项目深度分析（`migration/analysis/`，历史快照）

> 分析对象为原 Python 系统（2026-12-21 ~ 22）；状态结论以 [known-issues.md](migration/known-issues.md) 与
> [decisions.md](migration/decisions.md) 为准。

| 文档 | 内容 |
|---|---|
| [00-summary.md](migration/analysis/00-summary.md) | 四份子系统分析的汇总 |
| [01-infra-data.md](migration/analysis/01-infra-data.md) | 基础设施与数据层 |
| [02-market-data.md](migration/analysis/02-market-data.md) | 行情采集与外部数据源 |
| [03-strategy-auction-review.md](migration/analysis/03-strategy-auction-review.md) | 策略/回测/跟踪/竞价/复盘 |
| [04-routers-features.md](migration/analysis/04-routers-features.md) | 路由与业务模块 |
| [05-ths-alternatives.md](migration/analysis/05-ths-alternatives.md) | 同花顺两端替代方案 |
| [06-external-sources-decision.md](migration/analysis/06-external-sources-decision.md) | 外部抓取链路决策 |
| [07-open-decisions.md](migration/analysis/07-open-decisions.md) | 待决差异汇总（多数已落到 decisions.md） |
| [08-endpoint-benchmark.md](migration/analysis/08-endpoint-benchmark.md) | 接口性能基准与优化记录 |
| [09-business-parity-matrix.md](migration/analysis/09-business-parity-matrix.md) | Python 与 Go 的业务行为对照矩阵（K-004） |

### 架构优化资料（历史方案）

- [oneday-go架构优化/README.md](oneday-go架构优化/README.md)：2026-12-24 架构优化方案、ADR、阶段提示词与文件清单。
  Phase 0~7 已实施；目录内路径、计数与待办为当时快照。
- [architecture/refactor-baseline.md](architecture/refactor-baseline.md)：Phase 0 改造前基线报告。

## 审查与质量

| 文档 | 内容 |
|---|---|
| [audit/global-review-2026-12-28.md](audit/global-review-2026-12-28.md) | 2026-12-28 全局审查原始证据 + 修复进展同步（P0/P1/P2 处置状态） |
| [audit/technical-debt.md](audit/technical-debt.md) | 技术债清单、后端性能与生命周期优化记录 |
| [backend/README.md](../backend/README.md) | 后端开发、测试与集成测试命令 |
| [backend/migrations/README.md](../backend/migrations/README.md) | 三方言迁移脚本列表与新增迁移约定 |

## 文档维护约定

1. 现状文档（`README.md`、`backend/README.md`、`architecture/*`、`status.md`）只写已由代码/测试证实的内容；不写死测试包数量。
2. 历史快照保留原文，不改写当时结论；过时内容在顶部加日期与“历史快照”声明。
3. 业务/数据边界变化同步 `decisions.md`、`feature-matrix.md`、`known-issues.md` 与相关架构文档。
4. `progress.md` 只保留最近日期轮次，最新在顶部；更早轮次移入 `migration/archive/`。
5. 文档内相对链接必须可解析；新增/移动文档时同步更新本索引，避免产生失效链接。
