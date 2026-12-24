# 10｜OpenCode 执行手册

## 1. 如何启动

先将本方案解压到仓库根目录旁边，或复制 `AGENTS-补充规则.md` 的必要部分追加到现有 `AGENTS.md`。不要覆盖仓库当前 627 行左右的 `AGENTS.md`。

建议先把本目录作为参考文档，不要直接把目标目录树整体复制进项目。真正实施时每次只给 Agent 一个 Phase 提示词。

## 2. 每次开工要求

让 OpenCode 先执行：

```bash
git status --short
git rev-parse HEAD
go version
```

然后阅读：
- 仓库 `AGENTS.md`
- `docs/migration/progress.md`
- `docs/migration/feature-matrix.md`
- 本方案 `01-现状审计.md`
- 当前阶段指定文档

若工作区有用户改动，先保护它们，不得 reset/checkout/clean。

## 3. 分步执行原则

- 一个 Phase 一个 PR/提交。
- 先输出调查报告和修改计划，再编辑代码。
- 对每个新接口列出所有调用方。
- 对每个被移动的逻辑列出原文件、新文件与行为等价证据。
- 不允许为了通过测试删除或弱化旧测试。
- 不允许未经授权改数据库 schema、策略算法、交易参数、公开 API 或 Vue 页面。
- 测试没有执行就标注“未执行”，不得说通过。

## 4. 推荐执行顺序

1. `prompts/phase-0-baseline.md`
2. `prompts/phase-1-bootstrap-router.md`
3. `prompts/phase-2-task-manager.md`
4. `prompts/phase-3-lifecycle-cron.md`
5. `prompts/phase-4-cache-singleflight.md`
6. `prompts/phase-5-review-repository.md`
7. `prompts/phase-6-marketdata.md`
8. `prompts/phase-7-types-and-guardrails.md`

不要直接从 Phase 2 跳到 Phase 6，也不要让 Agent 一次执行全部阶段。

## 5. 每阶段完成报告模板

要求 Agent 最终按以下格式报告：

```text
## 本阶段完成情况
- 完成项：
- 未完成项：
- 未改变的外部契约：

## 文件变更
- 修改：
- 新增：
- 删除：

## 行为兼容性
- HTTP：
- 数据库：
- 行情字段：
- 任务状态：
- 业务计算：

## 验证结果
- 命令：
- 结果：
- 未执行项：

## 风险与后续
- 风险：
- 后续建议：
```

## 6. 不准越界修改

本轮架构重构默认不触碰：
- 任何股票策略的筛选条件、权重、阈值和买卖假设；
- 复盘指标计算口径；
- 回测撮合、手续费、滑点、涨跌停和 T+1 规则；
- 现有 API JSON 字段、状态码、权限判断；
- 数据库表、索引、主键、迁移文件；
- 前端设计和页面交互（除非 Task 新状态确实需要且阶段任务明确包含）；
- Go/Node/前端依赖版本。

必要变更必须另开 ADR/issue，获得维护者确认。
