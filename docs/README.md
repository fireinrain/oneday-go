# 文档索引

> 文档分三类：**现状**（随代码更新）、**迁移过程**（历史记录，不回改）、
> **原项目分析**（Python 系统的调查结果）。
> 根目录另有 [README.md](../README.md)（项目说明）、[AGENTS.md](../AGENTS.md)（Agent 工作准则）、
> [DESIGN.md](../DESIGN.md)（重构手册）。

## 从哪里开始

- 第一次接触项目：根目录 [README.md](../README.md) → 本文 → [migration/status.md](migration/status.md)。
- 维护文档：改动代码后同步 `status` / `feature-matrix` / `known-issues`，
  并在 `progress.md` 顶部追加一轮记录。

## 现状

| 文档 | 内容 |
|---|---|
| [migration/status.md](migration/status.md) | 一页现状：总体结论、覆盖、待办 |
| [migration/feature-matrix.md](migration/feature-matrix.md) | 功能矩阵（逐模块迁移状态） |
| [migration/known-issues.md](migration/known-issues.md) | 已知问题：未解决 / 已解决 |
| [architecture/overview.md](architecture/overview.md) | 总体架构、分层与依赖方向 |
| [architecture/backend.md](architecture/backend.md) | 后端目录、模块模板、中间件、错误模型、测试 |
| [architecture/deployment.md](architecture/deployment.md) | 单二进制、Docker 镜像、数据卷、CI/CD |
| [architecture/database-dialects.md](architecture/database-dialects.md) | SQLite/MySQL/PostgreSQL 方言设计 |
| [architecture/marketdata-capabilities.md](architecture/marketdata-capabilities.md) | 行情数据源能力矩阵与 fallback 规则 |
| [architecture/agent-architecture-rules.md](architecture/agent-architecture-rules.md) | 架构重构专项规则与落地位置 |
| [architecture/refactor-baseline.md](architecture/refactor-baseline.md) | 架构优化基线报告（Phase 0，改造前证据） |
| [audit/technical-debt.md](audit/technical-debt.md) | 技术债清单（架构优化后剩余项） |

## API

| 文档 | 内容 |
|---|---|
| [api/api-inventory.md](api/api-inventory.md) | 原系统端点清单与权限 |
| [api/response-standard.md](api/response-standard.md) | 统一响应信封、错误码与安全约束 |

## 迁移

| 文档 | 内容 |
|---|---|
| [migration/decisions.md](migration/decisions.md) | 决策记录（D-xxx） |
| [migration/progress.md](migration/progress.md) | 最近的迁移轮次（最新在顶部） |
| [migration/archive/](migration/archive/) | 更早的轮次记录 |
| [migration/data-lineage.md](migration/data-lineage.md) | 每一项数据的来源与血缘 |
| [migration/01-project-overview.md](migration/01-project-overview.md) | 原项目定位、技术栈与规模 |
| [migration/03-module-inventory.md](migration/03-module-inventory.md) | 原项目模块清单 |

> 编号沿用最初的盘点计划序号（`DESIGN.md` 提示词 01）；计划中的 02 依赖分析没有单独成文，
> 相关依赖信息散见 01 与 `analysis/01-infra-data.md`。

### 原项目深度分析（`migration/analysis/`）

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

## 其它

- [backend/README.md](../backend/README.md)：后端开发命令与目录约定
- [backend/migrations/README.md](../backend/migrations/README.md)：迁移脚本说明
