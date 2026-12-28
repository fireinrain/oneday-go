# OneDayGo 架构优化与渐进式重构实施方案

> **实施状态（2026-12-28）**：本目录是 2026-12-24 架构优化的方案、ADR 与当时基线，Phase 0~7 已实施。
> 文中的路径、计数与待办属于当时快照；当前实现以 [`../architecture/overview.md`](../architecture/overview.md)、
> [`../architecture/backend.md`](../architecture/backend.md) 与 [`../migration/status.md`](../migration/status.md) 为准。


> 版本：1.0  
> 评估基线：GitHub `fireinrain/onedaygo` 的 `main` 分支，2026-12-24 可见源码与文档  
> 目标：供项目维护者与 OpenCode 等 AI 编程 Agent 分阶段执行；不是要求一次性重写。

## 文档包说明

本方案以仓库现状为基准，明确区分“已经具备的设计”和“需要改进的实现”。核心策略是保留模块化单体，不更换 Echo v5，不引入微服务、Kafka、分布式任务框架或新的 ORM。

### 阅读顺序

1. `00-执行摘要.md`：先了解建议和优先级。
2. `01-现状审计.md`：核对已发现的源码事实、问题与风险。
3. `02-目标架构.md`：目标分层、目录结构、请求和任务流。
4. `03-模块边界与依赖规则.md`：包依赖准则与边界迁移方式。
5. `04-后台任务系统设计.md`：Worker Pool、排队、取消、生命周期和 API 兼容。
6. `05-行情数据源治理.md`：Provider 能力、来源优先级、兜底和数据质量。
7. `06-数据访问渐进式改造.md`：共享 Store 如何渐进式收敛，不搞 Repository 大爆炸。
8. `07-应用装配与优雅关闭.md`：bootstrap、HTTP、Cron 和资源关闭顺序。
9. `08-测试与质量门禁.md`：每个阶段的验证命令和测试矩阵。
10. `09-分阶段实施计划.md`：按 PR/提交拆分的执行路线。
11. `10-OpenCode 执行手册.md` 与 `prompts/`：可以直接交给 Agent 的任务提示词。
12. `AGENTS-补充规则.md`：建议追加到仓库现有 `AGENTS.md` 的规则，不应覆盖原文件。
13. `adr/`、`diagrams/`：架构决策记录和 Mermaid 图。

## 最重要的执行原则

- 先做基线验证，再改代码；每阶段独立提交、独立回归。
- 第一阶段只搬移职责，不改业务口径、数据库结构、HTTP JSON 契约和前端页面。
- 不要把所有 `*store.Store` 一次性替换成 Repository；先选一个边界清晰的模块试点。
- 不要全局设置“所有行情数据源都可互相 fallback”；只有数据语义相同的来源才能兜底。
- 任务队列有上限；队列满时明确拒绝，不允许无限创建 Goroutine。
- 所有后台工作都必须有应用级生命周期、超时策略、退出路径和可观测性。
- 任何任务完成报告必须列出真正执行过的命令及结果；未执行的测试不得声称通过。

## 评估基线与主要源码入口

- 仓库首页与技术栈：<https://github.com/fireinrain/onedaygo>
- 当前项目 Agent 规范：<https://github.com/fireinrain/onedaygo/blob/main/AGENTS.md>
- 架构总览：<https://github.com/fireinrain/onedaygo/blob/main/docs/architecture/overview.md>
- 迁移进度：<https://github.com/fireinrain/onedaygo/blob/main/docs/migration/progress.md>
- 应用装配：`backend/internal/bootstrap/bootstrap.go`
- HTTP 路由与组装：`backend/internal/transport/http/router.go`
- 任务池：`backend/internal/platform/tasks/tasks.go`
- Cron：`backend/internal/jobs/cron.go`
- 缓存：`backend/internal/platform/cache/cache.go`
- 共享 Store：`backend/internal/store/store.go`
- 行情抽象：`backend/internal/platform/marketdata/marketdata.go`
- 复盘 Service 示例：`backend/internal/modules/review/service.go`

## 本方案不做什么

- 不把模块化单体改成微服务。
- 不改变 SQLite 默认部署和单实例约束。
- 不强制拆分所有业务表、SQL 文件或模块目录。
- 不全面引入 DDD 聚合、CQRS、事件总线、依赖注入框架。
- 不在架构重构期间重新定义股票计算公式、交易日历、行情字段单位、历史数据口径、复权口径或权限行为。
- 不将这份文档中的示例代码直接复制为生产实现；必须先对照实际调用方、Go 版本和 Echo v5 API。