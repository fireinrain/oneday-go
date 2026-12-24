# OpenCode Prompt｜Phase 6：MarketData 装配和 fallback 策略

请阅读 `05-行情数据源治理.md` 与当前 data-lineage 文档。

目标：从 Router 迁出 Provider 实例化，并选择一个已经存在的 fallback 链做可测试的组合器试点。

必须先整理数据能力矩阵：每个字段来自哪个 Provider、单位、时间、空值、复权/交易日语义、备用来源。信息不明确时标记待确认，不得猜。

实施：
- Provider 实例在 bootstrap 构建并统一关闭。
- 业务 Service 只依赖能力接口。
- 只有数据语义一致时才 fallback。
- 明确哪些错误触发 fallback，参数错误和合法空结果不应盲目 fallback。
- 保留 Provider 来源、数据时间和抓取时间日志。
- 选一个既有链先迁移，其余保持原状。

禁止：更改行情口径、资金流算法、热榜来源、复权方式和公开 JSON；禁止将所有平台接口抽象成一个无差别万能 Provider。

测试首选成功、首选网络失败后 fallback、参数错误不 fallback、空数据、两边失败、Context timeout、单位转换和来源标记。
