# OpenCode Prompt｜Phase 2：有界 Task Manager

请先阅读 `04-后台任务系统设计.md` 和 `08-测试与质量门禁.md`。在修改前搜索全部 Task Manager 调用方和前端任务状态解析。

目标：将无界 Goroutine 改成固定 Worker Pool + 有界队列；保留当前单实例、内存任务状态、任务 ID 格式和默认两小时结果 TTL。

必须完成：
- TaskFunc 接收 `context.Context`。
- Workers/QueueSize/TaskTimeout/ResultTTL/MaxRetainedTasks 可配置并有校验。
- Submit 返回 TaskID + error，定义 ErrClosed、ErrQueueFull。
- 关闭接纳与 Submit 原子协调，避免 WaitGroup Add/Wait 竞态。
- 任务 panic recover，任务超时/取消有明确终态。
- 记录 task_id/kind/queue_wait/run_duration；错误脱敏。
- 对任务公开状态的修改先确认前端兼容；若增加 queued，必须同时更新契约测试和 UI 状态（只有明确必要才改 UI）。
- 所有调用方更新，提交成功后的异步任务不能直接继承 HTTP Request Context。

禁止：引入 Redis Stream/Kafka/外部任务系统；修改任务业务逻辑或任务接口 JSON 其它字段。

测试必须覆盖并发上限、队列满、manager closed、timeout、cancel、panic 后 worker 可继续、TTL、容量清理、Get/Submit/Shutdown 并发，并运行 `go test -race`。汇报真实结果。
