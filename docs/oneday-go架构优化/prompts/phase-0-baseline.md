# OpenCode Prompt｜Phase 0：基线盘点

你正在维护 `fireinrain/onedaygo`。开始前必须遵守仓库现有 `AGENTS.md`，本任务只做调查，不修改业务代码。

请执行并记录：
1. `git status --short`、`git rev-parse HEAD`、`go version`。
2. `cd backend && gofmt -l . && go vet ./... && go test ./...`。
3. 对关键并发包运行 `go test -race ./internal/platform/tasks/... ./internal/platform/cache/... ./internal/jobs/...`（包路径以实际为准）。
4. 搜索所有 `Tasks.Submit`、`Tasks.Wait`、`context.Background()` 用于后台任务/Job 的位置。
5. 统计 Router 中 Provider 创建、Service 创建、Job 注册、HTTP 路由注册的代码区段。
6. 列出所有 Service 直接依赖 `*store.Store` 的模块，并标注测试现状。
7. 找到前端如何解释任务状态 `running/done/error`。

输出 `docs/architecture/refactor-baseline.md`，内容含 commit SHA、测试结果、依赖地图、调用点清单、风险、建议顺序。不要改业务逻辑、API、数据库、前端和依赖版本。测试未执行必须明确写未执行，不得声称通过。
