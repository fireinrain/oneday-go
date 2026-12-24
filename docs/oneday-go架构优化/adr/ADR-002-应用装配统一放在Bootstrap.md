# ADR-002：应用装配统一放在 bootstrap

- 状态：Proposed
- 日期：2026-12-24

## 背景

仓库已有 `internal/bootstrap`，但 `transport/http/router.go` 仍创建多种数据源、Service、Job 并注册路由，导致 Router 承担 Composition Root 职责。

## 决策

将具体实例创建、Service 装配、Job 注册移到 bootstrap 同 package 的 wiring 文件。Router 仅创建 Echo、中间件和挂载已经构建的路由集合。

## 后果

- 新增模块主要修改 bootstrap wiring 与对应模块，不再向 Router 堆依赖构造。
- bootstrap 可以在无 HTTP 请求的测试中验证依赖装配。
- 初期允许保留旧模块 Register API，随后逐个迁移 Echo adapter。
