# 文档索引

## 架构

| 文档 | 内容 |
|---|---|
| [architecture/overview.md](architecture/overview.md) | 总体架构、分层与依赖方向 |
| [architecture/backend.md](architecture/backend.md) | 后端目录、模块模板、中间件、错误模型 |
| [architecture/deployment.md](architecture/deployment.md) | 单二进制、Docker 镜像、CI/CD |
| [architecture/database-dialects.md](architecture/database-dialects.md) | SQLite/MySQL/PostgreSQL 方言设计与分阶段计划 |

## API

| 文档 | 内容 |
|---|---|
| [api/api-inventory.md](api/api-inventory.md) | 原系统端点清单与权限 |
| [api/response-standard.md](api/response-standard.md) | 统一响应信封、错误码与安全约束 |

## 迁移

| 文档 | 内容 |
|---|---|
| [migration/01-project-overview.md](migration/01-project-overview.md) | 原项目定位、技术栈与规模 |
| [migration/03-module-inventory.md](migration/03-module-inventory.md) | 模块清单 |
| [migration/feature-matrix.md](migration/feature-matrix.md) | 功能矩阵（各模块迁移状态） |
| [migration/progress.md](migration/progress.md) | 迁移进度流水 |
| [migration/known-issues.md](migration/known-issues.md) | 已知差异与阻塞项 |
| [migration/decisions.md](migration/decisions.md) | 决策记录（D-xxx） |
| [migration/data-lineage.md](migration/data-lineage.md) | 每一项数据的来源与血缘 |

### 原项目深度分析

| 文档 | 内容 |
|---|---|
| [analysis/00-summary.md](migration/analysis/00-summary.md) | 四份子系统分析的汇总 |
| [analysis/01-infra-data.md](migration/analysis/01-infra-data.md) | 基础设施与数据层 |
| [analysis/02-market-data.md](migration/analysis/02-market-data.md) | 行情采集与外部数据源 |
| [analysis/03-strategy-auction-review.md](migration/analysis/03-strategy-auction-review.md) | 策略/回测/跟踪/竞价/复盘 |
| [analysis/04-routers-features.md](migration/analysis/04-routers-features.md) | 路由与业务模块 |
| [analysis/05-ths-alternatives.md](migration/analysis/05-ths-alternatives.md) | 同花顺两端替代方案 |
| [analysis/06-external-sources-decision.md](migration/analysis/06-external-sources-decision.md) | 外部抓取链路决策 |
| [analysis/07-open-decisions.md](migration/analysis/07-open-decisions.md) | 待决差异汇总 |
| [analysis/08-endpoint-benchmark.md](migration/analysis/08-endpoint-benchmark.md) | 接口性能基准与优化记录 |

## 项目级规范

- [AGENTS.md](../AGENTS.md)：Agent 工作准则
- [DESIGN.md](../DESIGN.md)：重构手册
