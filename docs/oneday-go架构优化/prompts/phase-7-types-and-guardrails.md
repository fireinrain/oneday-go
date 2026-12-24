# OpenCode Prompt｜Phase 7：领域类型化与架构守卫

目标：从已重构的 Review/Backtest 内部模型逐步减少 `map[string]any`，并建立可自动执行的包依赖规则。

先调查核心 map 的来源和消费者，不做全仓库机械替换。

要求：
- 核心业务输入/输出使用明确结构体。
- Store/Provider Adapter 做数据规范化；HTTP DTO 独立负责外部 JSON 兼容。
- 对 NULL、字段缺失、数值类型、单位、时区、排序做兼容测试。
- 添加最小的静态依赖检查：modules 不 import transport/http；platform 不 import modules；modules 不 import Echo；transport 不构建具体 Provider/DB 客户端。
- 如果当前阶段有合理例外，写白名单并说明理由，不能简单忽略所有违规。

禁止：改 API 契约、删除动态字段或修改金融计算口径。

验证：Go tests、vet、race、前端 build（如 JSON 变化）、依赖检查 CI。最终更新架构文档与 ADR。
