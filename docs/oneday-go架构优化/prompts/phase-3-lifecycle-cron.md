# OpenCode Prompt｜Phase 3：App Shutdown 与 Cron Context

请先读 `07-应用装配与优雅关闭.md`。

目标：统一服务生命周期，确保 HTTP、Cron、异步任务停止接纳/退出后再关闭其依赖。

必须调查 `cmd/server` 的 signal 处理、HTTP Server Shutdown、`App.Close` 调用路径、Cron Job 中的 Context 和 DB/Provider 使用。

实现要求：
- Cron Job 不再用 `context.Background()` 运行；Scheduler/Job 获得应用级 root Context 与单 Job timeout。
- 保留 `SkipIfStillRunning`。
- App 提供幂等 `Shutdown(ctx)`；如保留 `Close()`，只作为兼容包装。
- 停止 HTTP 接入、停止 Cron 调度、停止 Task 接纳、等待/取消任务，最后关闭 Cache/Provider/DB。
- 不忽略 Stop/Wait/Close 错误；聚合返回并记录未退出任务。
- 确认数据库不会在运行中的任务仍访问时被正常路径提前关闭。

禁止修改 Job 业务规则、cron 周期、交易日时间窗和数据库 schema。

验证：单测、集成 Shutdown 测试、并发 race 测试；模拟任务运行中收到取消，确保资源顺序正确。报告命令及结果。
