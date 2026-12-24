# OpenCode Prompt｜Phase 1：拆分 Router 与 Bootstrap

请先读仓库 `AGENTS.md`、本方案 `02-目标架构.md`、`07-应用装配与优雅关闭.md` 和 Phase 0 基线报告。

目标：只搬移依赖创建与装配职责，不改变任何业务行为/API/数据库。

执行步骤：
1. 先检查 Git 工作区，保护用户未提交改动。
2. 盘点 `router.go` 中所有 Provider、Service、Job 和 Route 的创建位置。
3. 将 Provider 构造移至 `bootstrap/wire_infra.go`；将 Service 构造移至 `bootstrap/wire_modules.go`；将 Job 注册移至 `bootstrap/wire_jobs.go`；将 HTTP Server 构造放入 `bootstrap/wire_http.go`。这些文件先保持 `package bootstrap`。
4. Router 仅保留 Echo 实例、中间件、健康检查和路由挂载。第一轮允许暂时继续调用已有模块 `Register`，不要一次性迁移全部模块 Handler。
5. 缩减 RouterDeps，使它不再持有创建 Service/Provider/Job 所需的底层依赖。
6. 确保所有 Job 在 Scheduler Start 前注册。
7. 对照原代码逐个核对初始化顺序、默认值、fallback、权限中间件、API 路径。

禁止：修改 SQL/schema、策略算法、HTTP JSON、错误码、前端、依赖版本；禁止删除旧测试。

验证：`gofmt`、`go vet ./...`、`go test ./...`、相关 HTTP 合约/集成测试。输出文件变更、行为等价说明和实际测试结果。不要宣称没有执行的测试通过。
