# OpenCode Prompt｜Phase 5：Review Repository 试点

请阅读 `03-模块边界与依赖规则.md`、`06-数据访问渐进式改造.md`。先检查 review.Service 对 Store 的全部调用，不允许只按文档示例定义不完整接口。

目标：只解耦 Review，不批量改其他模块。

步骤：
1. 列出 Review 当前使用的每个 Store 方法和字段。
2. 由 `modules/review` 定义消费方 Repository/Reader 小接口。
3. 用 Adapter 调用现有 Store 方法，第一步不改 SQL。
4. 将 Review Service 改为依赖接口。
5. 增加 Fake Repository 单元测试；保留 SQLite Adapter 集成测试。
6. 如果接口需要 `map[string]any`，先保持兼容，但新内部类型应从 Adapter 边界开始渐进引入。
7. 对比 Review 输出字段、NULL、排序、ST 过滤、连板、晋级率、成交额缺失场景。

禁止改变复盘公式、交易日处理和 API JSON。不得顺手重构 Diary、Backtest 或所有 Store。

完成后报告 Review Service 不再依赖 `*store.Store` 的证据、所有测试结果和未解决的数据模型问题。
