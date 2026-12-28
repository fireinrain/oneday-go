# 迁移状态（当前）

> 更新：2026-12-28。历史快照使用日期后缀保存，例如
> [status-2026-12-24.md](status-2026-12-24.md)，不再回改。逐轮记录见
> [progress.md](progress.md)，逐模块状态见 [feature-matrix.md](feature-matrix.md)。

## 总体结论

Python → Go 的业务迁移**主体与功能对齐已完成**，Go 服务承担实际 API 与页面访问；
不再处于“只实现 `/api/health` 与 `/api/ready`”的阶段。按 `AGENTS.md` 第 14 节
Definition of Done，逐模块验收签字、部署与回滚演练仍未全部完成，因此不宣称重构流程完全收尾。

## 当前基线（2026-12-28）

| 区域 | 现状 | 证据 / 入口 |
|---|---|---|
| 后端 | Go 1.27 + Echo v5；全量业务模块与路由已挂载 | `backend/internal/modules`、`backend/internal/bootstrap` |
| 数据库 | SQLite 默认；PostgreSQL / MySQL 方言层与三套迁移（0001–0008） | `backend/migrations/{,mysql,postgres}`、`docs/architecture/database-dialects.md` |
| 认证与权限 | `ffs_session` HttpOnly Cookie + CSRF；9 权限点、3 角色；`super_admin` 与 `admin` 唯一差别是 `user:manage` | `docs/api/api-inventory.md`、`backend/internal/bootstrap/route_permissions_test.go` |
| API 契约 | `docs/api/openapi.yaml` 由完整路由装配自动生成并签入；运行时 `/api/docs` 与 `/api/openapi.json` 同源输出；逐接口带 `x-required-permission`、Cookie/Bearer 认证、请求体模型与错误信封 | `docs/api/README.md`、`backend/internal/bootstrap/openapi_contract_test.go` |
| 前端 | Vue 3 + TypeScript + Vite；页面/按钮按权限分层；报告 Markdown 经 DOMPurify 消毒；弹窗统一 `useDialog`（Esc/焦点圈定/焦点归还）；API 错误经 `describeApiError` 脱敏兜底 | `web/`、`docs/migration/decisions.md` D-038/D-042/D-044 |
| 外部数据 | 公开数据源与降级链见数据血缘；问财为个人使用、全局共享收藏/订阅 | `docs/migration/data-lineage.md`、D-037 |

## 质量门禁（最近一次完整验证，2026-12-28）

```bash
cd backend
gofmt -l .
go vet ./...
go build ./...
go test ./...
go test -race ./...
bash scripts/check_backend_coverage.sh

cd ../web
npm test
npm run build
```

- 上述命令在 2026-12-28 的实现上全部通过；测试包数量随模块增删变化，以命令输出为准。
- 覆盖率最低阈值：`internal/store >= 40%`，写路由所属 handler 包合计 `>= 25%`。
- 数据库矩阵（PostgreSQL 16 / MySQL 8）通过 `PG_TEST_DSN` / `MYSQL_TEST_DSN` 在 CI
  `db-matrix.yml` 中运行；同库多包必须 `-p 1` 串行。

## 当前边界与未完成项

- 逐模块最终“已验收”签字、部署与回滚演练尚未完成（见技术债清单）。
- 前端部分页面的人工交互逐项验收仍在功能矩阵中跟踪。
- 已知业务简化边界保留在 [known-issues.md](known-issues.md)：组合公司行动（K-052）、
  模拟游戏不复权（K-050）、国家队复杂复权假设（K-051）等。
- OpenAPI 当前已建模认证、权限、请求体与统一信封；查询参数和成功响应 `data` 内部字段
  尚未逐接口建模（见 `docs/api/README.md` 的“当前边界”）。
- 全局审查处置边界（详见 [global-review-2026-12-28.md](../audit/global-review-2026-12-28.md)）：
  - P0-1~P0-4、P1-1~P1-5、P1-8、P2-1、P2-6 已处理；P0-4 按用户要求仅保留启动告警。
  - P1-4 按用户要求未做 ECharts 按需异步加载 / vendor 拆分，Vite 大包告警保留。
  - P1-6 仅补后端 store 集成、权限矩阵、并发边界与覆盖率门禁；前端 lint/E2E 与依赖漏洞扫描不处理。
  - P1-7（安全响应头 / pprof 暴露面）按用户要求不处理。
  - P2-2（动态类型与巨型文件）及 P2-3/4/5 按用户要求不处理、保持原样；P2-6 中 HotRank 第三方外链不做 HTTPS/代理改造。
  - 未做真实浏览器人工键盘回归；`npm test` 仅覆盖 jsdom 层的弹窗/错误/消毒逻辑。

## 从这里开始读

1. [功能矩阵](feature-matrix.md)：逐模块状态。
2. [已知问题](known-issues.md)：未解决项与已解决项。
3. [迁移进度](progress.md)：最近一轮改动与验证。
4. [API 契约](../api/openapi.yaml) 与 [契约维护说明](../api/README.md)。
5. [全局审查报告](../audit/global-review-2026-12-28.md) 与 [技术债清单](../audit/technical-debt.md)。
