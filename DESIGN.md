# Python → Golang Echo v5 + Vue3 + TypeScript 项目重构提示词手册

> **历史资料**：本手册是重构启动阶段的提示词与通用约束，不是当前实现状态。
> 当前现状以 [`README.md`](README.md)、[`docs/architecture/overview.md`](docs/architecture/overview.md)、
> [`docs/migration/status.md`](docs/migration/status.md) 与 [`docs/api/openapi.yaml`](docs/api/openapi.yaml) 为准。

版本：1.1

## 一、项目重构目标

将现有 Python 项目完整重构为：

| 技术领域 | 技术选型 |
|---|---|
| 后端语言 | Golang |
| Web 框架 | Echo v5 |
| HTTP | Go 标准库 net/http |
| 前端框架 | Vue 3 |
| 前端语言 | TypeScript |
| 构建工具 | Vite |
| 路由 | Vue Router |
| 状态管理 | Pinia（按需） |
| API | RESTful API |
| API 文档 | OpenAPI |
| 数据库 | 优先沿用原 Python 项目 |
| 部署 | Docker / Docker Compose |

本次工作不是简单地将 Python 代码翻译为 Go，而是一次完整的业务系统重构。

最终目标：

1. 完整迁移原 Python 项目的业务功能。
2. 保留原项目的业务规则和数据行为。
3. 使用 Go + Echo v5 构建新的后端。
4. 使用 Vue3 + TypeScript 构建新的前端。
5. 实现前后端完全分离。
6. 建立清晰、可维护的工程架构。
7. 保证新系统可以独立运行、测试和部署。

不得为了技术升级而随意改变原项目的业务行为。

---

# 二、最高优先级：AI Agent 工作准则

你是一名资深 Golang 架构师、Echo 框架开发者、Vue3 前端架构师和软件迁移工程师。

你负责将现有 Python 项目迁移到 Go + Echo v5 + Vue3 + TypeScript。

以下约束必须严格遵守。

## 2.1 后端技术约束

必须使用：

- Golang
- Echo v5
- Go 标准库 net/http
- Go Context
- Echo Middleware
- Echo Binder
- Echo 统一错误处理机制

依赖：

```go
github.com/labstack/echo/v5
github.com/labstack/echo/v5/middleware
```

必须使用 Echo v5 的 API，不允许混用 Echo v4 的代码。

Echo v5 Handler 签名：

```go
func Handler(c *echo.Context) error
```

禁止照搬 Echo v4 的接口式 Context 写法。

官方资料：

- https://echo.labstack.com/
- https://github.com/labstack/echo
- https://pkg.go.dev/github.com/labstack/echo/v5

### Echo 框架使用原则

1. HTTP 服务使用 Echo。
2. 路由使用 Echo Router。
3. 中间件优先使用 Echo 官方 Middleware。
4. 请求参数通过 Echo Binder 绑定。
5. 参数校验使用可插拔 Validator。
6. 所有 Handler 使用统一错误返回机制。
7. 使用 Echo 的集中式 HTTPErrorHandler。
8. 合理使用 Echo Group 实现路由分组。
9. 业务层不能依赖 Echo Context。
10. Repository 不允许依赖 Echo。
11. Service 不允许直接操作 Echo HTTP Response。
12. 需要传递取消和超时信息时，使用标准库 context.Context。

Echo 只负责 HTTP 接入层，不允许把全部业务逻辑写在 Handler 中。

### 关于 net/http

Echo 本身建立在 Go 标准库 net/http 之上。

因此：

- 优先使用标准库 HTTP 能力。
- 第三方组件优先选择兼容 net/http 的实现。
- 不要无必要地引入 fasthttp。
- 不要无必要地再引入其他 HTTP Server 框架。
- 不要为了追求性能提前更换网络层。

### 关于 Echo Context

Echo Context 只能用于当前请求生命周期内的 HTTP 处理。

不要将 Echo Context：

- 保存到全局变量。
- 长期保存到 Service。
- 长期保存到 Repository。
- 传入后台 Goroutine 后继续使用。
- 当作跨请求共享状态。

需要将 HTTP 请求数据转换成独立 DTO，再交给业务层。

后台任务需要使用独立的 context.Context 和明确的生命周期管理。

## 2.2 前端技术约束

使用：

- Vue 3
- TypeScript（ES Modules）
- Vite
- Vue Router
- Composition API
- `<script setup lang="ts">`

禁止：

- 滥用 `any`。
- Vue 2。
- 不必要的全局状态。
- 直接在页面中硬编码后端 URL。
- 在多个页面重复实现 API 请求逻辑。

## 2.3 架构原则

优先使用模块化单体架构。

不要默认引入微服务。

不要为了表现架构复杂度而创建大量无实际用途的接口、抽象层和空目录。

每个业务模块应当具有明确职责和清晰依赖关系。

---

# 三、第一阶段：全面分析 Python 原项目

这个阶段只允许分析，不允许修改原项目。

## 提示词 01：全面分析项目结构

请全面阅读当前 Python 项目。

不要只阅读 README。

分析：

1. 目录结构。
2. Python Web 框架。
3. 项目启动入口。
4. 路由注册方式。
5. Controller / View。
6. Service。
7. Repository / DAO。
8. ORM。
9. 数据库。
10. 缓存。
11. 消息队列。
12. 后台任务。
13. 定时任务。
14. 第三方 API。
15. 文件处理。
16. 用户认证。
17. 权限控制。
18. 日志。
19. 异常处理。
20. 部署方式。
21. 测试体系。

需要追踪真实调用链。

不能只根据文件名称推断模块职责。

如果项目比较大，应当分批分析，并持续维护待分析目录清单。

输出：

```text
docs/migration/
├── 01-project-overview.md
├── 02-dependency-analysis.md
├── 03-module-inventory.md
└── 04-analysis-progress.md
```

## 提示词 02：完整业务功能逆向分析

全面分析 Python 项目实际实现的业务功能。

必须找出：

- 所有 API。
- 所有业务入口。
- 所有业务 Service。
- 所有数据库读写。
- 所有后台任务。
- 所有定时任务。
- 所有第三方调用。
- 所有权限检查。
- 所有文件操作。
- 所有状态变化。

针对每项功能，输出：

| 字段 | 内容 |
|---|---|
| 功能名称 | 业务功能 |
| 模块 | 所属模块 |
| 入口 | API / Job / 内部调用 |
| 调用链 | 完整调用路径 |
| 输入 | 参数及约束 |
| 业务规则 | 实际逻辑 |
| 数据依赖 | 数据库表及字段 |
| 外部依赖 | 第三方服务 |
| 输出 | 返回结构 |
| 异常 | 错误处理 |
| 副作用 | 数据、文件、任务变化 |

输出：

`docs/migration/04-business-inventory.md`

## 提示词 03：数据库逆向分析

全面分析现有数据库。

包括：

- 表结构。
- 字段。
- 数据类型。
- 索引。
- 唯一约束。
- 外键。
- 触发器。
- 事务。
- ORM 查询。
- 原生 SQL。
- 数据迁移历史。

特别检查 Python 和 Go 的数据类型差异：

- None / nil。
- datetime / time.Time。
- Decimal / decimal 类型。
- 大整数。
- JSON。
- NULL 和零值。
- 时区。
- 编码。
- 小数精度。

不能因为 Go ORM 的映射方式不同就擅自修改数据库结构。

输出：

- docs/migration/05-database-analysis.md
- docs/migration/06-data-mapping.md

---

# 四、第二阶段：确定 Echo 后端架构

## 提示词 04：总体架构设计

基于原 Python 项目的分析结果，设计新系统架构。

后端必须围绕 Echo v5 设计。

重点考虑：

1. Echo Server 生命周期。
2. 路由分组。
3. Handler。
4. Service。
5. Repository。
6. Middleware。
7. 统一错误处理。
8. 参数绑定。
9. 参数校验。
10. 数据库事务。
11. 认证授权。
12. 日志。
13. 后台任务。
14. 定时任务。
15. 第三方接口。
16. 文件处理。
17. 优雅关闭。

需要说明各层之间的依赖关系。

推荐依赖方向：

```text
HTTP / Echo
    |
    v
Handler
    |
    v
Service
    |
    v
Repository
    |
    v
Database
```

业务逻辑不能依赖 Echo。

Handler 负责：

- HTTP 输入。
- 参数绑定。
- 参数校验。
- 调用 Service。
- HTTP 响应转换。

Service 负责：

- 业务规则。
- 业务流程。
- 事务协调。
- 业务异常。
- 外部服务协调。

Repository 负责：

- 数据库查询。
- 数据库写入。
- 数据持久化。

最终输出：

- docs/architecture/overview.md
- docs/architecture/backend.md
- docs/architecture/frontend.md
- docs/architecture/database.md
- docs/architecture/decisions/

## 提示词 05：Echo 后端目录结构设计

请根据 Python 原项目实际模块设计 Echo 后端目录。

以下是参考结构，不允许机械套用：

```text
backend/
├── cmd/
│   └── server/
│       └── main.go
│
├── internal/
│   ├── bootstrap/
│   │   └── bootstrap.go
│   │
│   ├── config/
│   │   └── config.go
│   │
│   ├── transport/
│   │   └── http/
│   │       ├── server.go
│   │       ├── router.go
│   │       ├── errors.go
│   │       ├── middleware/
│   │       └── handler/
│   │
│   ├── modules/
│   │   ├── auth/
│   │   │   ├── handler.go
│   │   │   ├── service.go
│   │   │   ├── repository.go
│   │   │   ├── model.go
│   │   │   └── dto.go
│   │   │
│   │   ├── user/
│   │   └── example/
│   │
│   ├── infrastructure/
│   │   ├── database/
│   │   ├── cache/
│   │   ├── logger/
│   │   └── storage/
│   │
│   └── jobs/
│
├── migrations/
├── scripts/
├── tests/
├── configs/
├── docs/
├── go.mod
├── go.sum
├── Makefile
└── Dockerfile
```

设计要求：

1. Echo 相关代码集中于 HTTP 接入层。
2. 业务模块不得依赖 Echo。
3. Service 不直接返回 HTTP 状态码。
4. Repository 不处理 HTTP 请求。
5. DTO 不与数据库 Entity 混为一体。
6. 避免循环依赖。
7. 避免过度抽象。
8. 根据业务规模合理拆分 Package。
9. 不需要跨项目复用的代码优先放在 internal。
10. 只有真正需要对外复用的代码才考虑 pkg。

请结合项目业务实际确定最终目录。

输出：

`docs/architecture/backend-structure.md`

## 提示词 06：Echo HTTP Server 设计

请基于 Echo v5 设计完整 HTTP Server。

重点检查和实现以下部分：

### Server

- Echo 实例创建。
- HTTP 监听。
- ReadTimeout。
- WriteTimeout。
- IdleTimeout。
- MaxHeaderBytes。
- 优雅启动。
- 优雅关闭。
- Shutdown 超时。
- 关闭时释放数据库和缓存连接。

### Router

- API 版本管理。
- 路由分组。
- 路由注册。
- 公共路由。
- 认证路由。
- 管理员路由。
- 权限控制。
- 404。
- 405。

### Middleware

根据实际需要选择：

- Request ID。
- Request Logger。
- Recover。
- CORS。
- Secure Headers。
- Body Limit。
- Rate Limiter。
- JWT Authentication。
- Authorization。
- Timeout。
- CSRF（适用时）。
- 自定义访问日志。

需要明确 Middleware 执行顺序。

不要无条件启用全部中间件。

### Handler

Handler 只做 HTTP 相关工作：

1. 解析请求。
2. 绑定参数。
3. 参数校验。
4. 调用 Service。
5. 转换响应。
6. 返回错误。

不要将复杂业务逻辑放在 Handler。

### Binder

优先使用 Echo Binder。

针对复杂输入场景，考虑自定义 Binder，但必须说明原因。

注意处理：

- JSON。
- Query。
- Path。
- Form。
- Multipart。
- 文件上传。
- 空字段。
- 默认值。
- 非法类型。

### Validator

建立统一参数验证机制。

校验失败使用统一错误结构。

输出：

- docs/architecture/echo-server.md
- docs/architecture/echo-middleware.md
- docs/architecture/error-handling.md

## 提示词 07：统一 API 和错误规范

为 Echo 后端建立统一的 API 响应规范。

例如：

成功：

```json
{
  "code": 0,
  "message": "success",
  "data": {}
}
```

失败：

```json
{
  "code": 40001,
  "message": "invalid parameter",
  "data": null
}
```

具体结构需要与原 Python 项目兼容，不能直接假设必须使用上述格式。

设计：

- HTTP 状态码规则。
- 业务错误码。
- 参数错误。
- 认证失败。
- 权限不足。
- 资源不存在。
- 数据冲突。
- 内部错误。
- 第三方服务异常。
- 数据库异常。

使用 Echo 的集中式 HTTPErrorHandler 实现错误转换。

不允许 Handler 随意返回不同风格的错误 JSON。

需要区分内部错误信息与对外错误信息，不能泄露 SQL、Token、密钥和堆栈。

输出：

- docs/api/response-standard.md
- docs/api/error-codes.md
- docs/api/openapi.yaml

---

# 五、第三阶段：Vue3 前端架构

## 提示词 08：设计 Vue3 前端工程

使用：

- Vue 3。
- TypeScript（ES Modules）。
- Vite。
- Vue Router。
- Composition API。

禁止滥用 `any` 逃避类型检查。

根据原项目的实际 UI 选择合适的组件库和 CSS 方案。

参考结构：

```text
frontend/
├── public/
├── src/
│   ├── api/
│   ├── assets/
│   ├── components/
│   ├── composables/
│   ├── layouts/
│   ├── router/
│   ├── stores/
│   ├── utils/
│   ├── views/
│   ├── App.vue
│   └── main.js
├── index.html
├── vite.config.js
└── package.json
```

需要设计：

- 页面布局。
- 路由结构。
- 公共组件。
- API 请求封装。
- 登录状态。
- 权限控制。
- 全局异常处理。
- 表单验证。
- Loading。
- Empty State。
- Error State。

输出：

`docs/architecture/frontend-structure.md`

## 提示词 09：前后端 API 契约

以 OpenAPI 为统一接口契约。

要求：

1. Go Handler 与 OpenAPI 保持一致。
2. Vue API 请求与 OpenAPI 保持一致。
3. 请求参数必须有明确结构。
4. 响应字段必须明确。
5. 业务错误码必须统一。
6. 分页规则必须统一。
7. 文件上传下载必须明确。
8. 不允许前端和后端各自猜测接口格式。

API 基础路径建议：

```text
/api/v1/
```

具体接口根据原 Python 项目分析确定。

输出：

- docs/api/openapi.yaml
- docs/api/api-inventory.md

---

# 六、第四阶段：Go + Echo 后端实现

## 提示词 10：建立 Echo 基础工程

现在开始实现后端基础工程。

使用 Echo v5，不使用其他 Web 框架替代。

第一阶段只实现：

1. Go Module。
2. Echo Server。
3. 配置管理。
4. 路由注册。
5. Middleware。
6. 统一错误处理。
7. 数据库连接。
8. 日志。
9. 健康检查。
10. 优雅关闭。
11. Dockerfile。
12. Makefile。
13. 基础测试。

建议 HTTP Server 相关代码分离：

```text
transport/http/
├── server.go
├── router.go
├── errors.go
├── middleware/
└── handler/
```

要求：

- 可以独立启动。
- 可以独立编译。
- `/health` 可正常访问。
- `/ready` 能检查实际依赖是否可用。
- 配置外置。
- 敏感信息不能提交到 Git。
- 提供 `.env.example`。
- 提供 README。

必须实际执行：

```bash
go mod tidy
go test ./...
go vet ./...
go build ./...
```

不能只生成代码而不验证。

## 提示词 11：业务模块迁移

每次迁移一个完整业务模块。

迁移流程：

1. 阅读原 Python 代码。
2. 理解调用链。
3. 分析数据库操作。
4. 分析事务。
5. 确认业务规则。
6. 设计 Go Model。
7. 设计 DTO。
8. 实现 Repository。
9. 实现 Service。
10. 实现 Echo Handler。
11. 注册 Echo 路由。
12. 实现所需 Middleware。
13. 编写单元测试。
14. 编写集成测试。
15. 对比 Python 原实现。

必须遵循：

```text
Echo Handler
      |
      v
Service
      |
      v
Repository
```

Handler 使用 `*echo.Context`。

Service 和 Repository 只依赖业务数据结构及必要的标准库抽象。

Service 不应该接收 Echo Context。

使用 `context.Context` 传递超时和取消信号。

所有数据库操作必须正确处理错误和事务。

每个模块完成后更新迁移清单。

## 提示词 12：业务行为一致性验证

对新旧系统使用相同输入进行对照测试。

包括：

- 正常情况。
- 参数缺失。
- 空值。
- NULL。
- 非法参数。
- 重复请求。
- 并发请求。
- 超时。
- 事务回滚。
- 第三方接口失败。
- 数据库失败。
- 时间边界。
- 金额精度。
- 权限边界。

不能因为新系统已经返回 HTTP 200，就认定迁移成功。

必须对比：

1. HTTP 响应。
2. 业务结果。
3. 数据库变化。
4. 副作用。
5. 错误行为。

未经批准的行为变化视为迁移缺陷。

---

# 七、第五阶段：Vue3 页面实现

## 提示词 13：建立前端基础工程

建立完整 Vue3 + TypeScript 工程。

实现：

- Vite。
- Vue Router。
- Layout。
- API 封装。
- 全局错误处理。
- 登录状态。
- 权限控制。
- 公共组件。
- 环境变量。

统一 API Base URL。

开发环境通过 Vite Proxy 转发到 Echo 后端。

避免在各页面直接写后端地址。

## 提示词 14：逐页迁移原系统

阅读原项目已有页面和交互逻辑。

逐页迁移：

- 页面布局。
- 表格。
- 表单。
- 筛选。
- 搜索。
- 分页。
- 弹窗。
- 批量操作。
- 文件上传。
- 文件下载。
- 状态显示。
- 权限控制。

每个页面都必须与 Go 后端实际 API 对接。

不能只制作静态 UI。

必须验证：

- 按钮是否可用。
- 表单是否能提交。
- 参数是否正确。
- 接口是否正常。
- 数据是否正确刷新。
- 错误是否正确显示。
- Loading 是否正确处理。

---

# 八、第六阶段：数据库迁移

## 提示词 15：数据库迁移设计

优先保留 Python 项目现有数据库。

根据项目实际情况决定使用：

- database/sql。
- GORM。
- sqlx。
- sqlc。

不要为了使用某个 ORM 而改变数据结构。

需要检查：

- NULL。
- 事务。
- 主键。
- 索引。
- 唯一约束。
- 时间字段。
- 精度。
- 锁。
- 并发更新。
- 连接池。

如果需要改动数据库：

1. 给出变更理由。
2. 提供 Migration。
3. 评估兼容性。
4. 提供备份方案。
5. 提供校验脚本。
6. 提供回滚方案。

严禁未经确认直接修改生产数据库。

---

# 九、第七阶段：测试体系

## 提示词 16：建立完整测试

### Go + Echo

建立：

- Service 单元测试。
- Repository 测试。
- Handler 测试。
- Middleware 测试。
- Validator 测试。
- HTTP 集成测试。
- 数据库集成测试。
- 并发测试。
- 性能测试。

Echo Handler 测试可以使用标准库 `net/http/httptest`，结合 Echo 的上下文创建和请求处理能力。

重点验证：

- HTTP 状态码。
- JSON 结构。
- 参数绑定。
- 参数验证。
- 认证。
- 权限。
- 统一错误处理。
- 请求超时。
- 异常恢复。

### Vue3

建立：

- 组件测试。
- 页面测试。
- API Mock。
- Router 测试。
- 用户交互测试。

### E2E

测试真实业务闭环：

- 登录。
- 核心业务操作。
- 新增。
- 修改。
- 删除。
- 查询。
- 文件处理。
- 权限验证。

所有核心业务必须有可重复的自动化测试。

---

# 十、第八阶段：性能和安全检查

## 提示词 17：Echo 后端专项审查

请重点审查 Echo 使用是否合理。

检查：

1. 是否将业务逻辑错误地放进 Handler。
2. 是否错误地长期保存 Echo Context。
3. 是否正确传递请求 context.Context。
4. 是否正确处理请求取消。
5. Middleware 顺序是否合理。
6. HTTP Error Handler 是否统一。
7. Binder 是否存在输入风险。
8. Validator 是否覆盖关键参数。
9. 是否正确配置 HTTP 超时。
10. 是否正确关闭 Server。
11. 是否存在 Goroutine 泄漏。
12. 是否存在数据竞争。
13. 是否有 SQL 注入。
14. 是否存在敏感信息泄露。
15. 是否正确管理数据库连接池。

运行：

```bash
go test ./...
go test -race ./...
go vet ./...
```

必要时进行基准测试。

不要单纯用框架性能榜单判断项目性能。

## 提示词 18：前端安全审计

检查：

- XSS。
- Token 保存。
- 登录状态。
- 路由权限。
- API 权限。
- 重复请求。
- 大列表性能。
- 文件上传。
- 文件下载。
- 敏感数据。
- 错误信息暴露。

同时检查 Go 后端是否真正执行权限控制。

不能只依赖 Vue 页面隐藏按钮来实现权限保护。

输出：

- docs/audit/security-report.md
- docs/audit/performance-report.md
- docs/audit/technical-debt.md

---

# 十一、第九阶段：Docker 和上线

## 提示词 19：部署设计

请设计完整部署方案。

需要包含：

```text
Deployment
├── frontend
├── backend
├── database
├── redis（如果需要）
└── reverse-proxy
```

根据项目实际依赖决定是否需要 Redis 等服务。

要求：

- Go 多阶段构建。
- Vue3 静态资源构建。
- 非 Root 用户运行。
- 环境变量配置。
- 健康检查。
- 日志输出。
- 服务启动顺序。
- 数据库持久化。
- 反向代理。
- HTTPS。
- 优雅停止。

不要无条件将所有依赖塞进 Docker Compose。

## 提示词 20：新旧系统切换

制定 Python → Go 的正式切换计划。

需要考虑：

1. Python 系统持续运行。
2. Go 系统独立部署。
3. 数据库兼容。
4. 数据备份。
5. 业务功能验证。
6. 灰度验证。
7. 监控。
8. 流量切换。
9. 回滚。

特别检查新旧系统共享数据库时的写入兼容性。

不能未经设计就让两个版本同时修改相互不兼容的数据。

---

# 十二、项目持续维护文件

必须在项目根目录维护：

```text
AGENTS.md

docs/
├── migration/
│   ├── 01-project-overview.md
│   ├── 02-dependency-analysis.md
│   ├── 03-module-inventory.md
│   ├── 04-business-inventory.md
│   ├── 05-database-analysis.md
│   ├── 06-data-mapping.md
│   ├── feature-matrix.md
│   ├── progress.md
│   ├── known-issues.md
│   └── decisions.md
│
├── architecture/
│   ├── overview.md
│   ├── backend.md
│   ├── echo-server.md
│   ├── echo-middleware.md
│   ├── frontend.md
│   └── database.md
│
├── api/
│   ├── openapi.yaml
│   ├── api-inventory.md
│   └── error-codes.md
│
└── audit/
    ├── security-report.md
    ├── performance-report.md
    └── technical-debt.md
```

## feature-matrix.md

必须维护原项目和新项目的功能对应关系：

| 功能 | Python 位置 | Go 模块 | Vue 页面 | 状态 |
|---|---|---|---|---|
| 登录 | 原认证模块 | modules/auth | login | 待迁移 |
| 用户管理 | 原用户模块 | modules/user | users | 待迁移 |
| 文件管理 | 原文件模块 | modules/storage | files | 待迁移 |

状态只能使用：

- 未分析。
- 已分析。
- 已设计。
- 开发中。
- 待测试。
- 测试通过。
- 已验收。
- 暂缓。
- 已批准删除。

不能因为代码文件已经创建就将功能标记为完成。

---

# 十三、最终验收条件

## 后端

- 使用 Echo v5。
- 使用正确的 v5 API。
- Go 项目可以独立构建。
- HTTP Server 可以独立运行。
- 路由完整。
- Middleware 正常。
- 参数绑定正确。
- 参数校验正确。
- 错误处理统一。
- 数据库正常。
- 认证授权正常。
- 核心业务完整。
- 后台任务正常。
- 优雅关闭正常。

## 前端

- Vue3 正常构建。
- 使用 TypeScript。
- 所有页面可访问。
- 所有 API 正常。
- 页面交互完整。
- 权限控制正常。
- 错误处理正常。
- 无明显静态占位功能。

## 系统

- 原 Python 业务功能完整迁移。
- 数据兼容。
- 测试通过。
- 部署文档完整。
- 回滚方案完整。
- 无未批准的业务行为变化。

---

# 十四、AI Agent 最终工作原则

1. 先读项目，再开始编码。
2. 先建立功能清单，再做迁移。
3. 先确定数据契约，再开发前后端。
4. 每次迁移一个完整业务模块。
5. 每完成一个模块都必须执行测试。
6. 不允许随意删除原功能。
7. 不允许擅自变更数据库。
8. 不允许为了性能提前过度优化。
9. 不允许引入不必要的依赖。
10. 不允许混用 Echo v4 和 Echo v5。
11. 不允许将业务逻辑写进 Echo Handler。
12. 不允许将 Echo Context 传入业务层。
13. 不允许只生成代码而不实际运行。
14. 不允许忽略测试失败。
15. 不允许只做静态 Vue 页面。
16. 不允许泄露生产密钥。
17. 必须持续更新项目文档和迁移进度。

当 AI 会话中断或上下文不足时：

1. 先读取 AGENTS.md。
2. 阅读 docs/migration/progress.md。
3. 阅读 feature-matrix.md。
4. 查看 known-issues.md。
5. 检查当前 Git 状态。
6. 根据已有进度继续。

不要重新猜测已经确定的需求。

最终目标：

在保留原 Python 项目全部核心业务能力的基础上，建立一套使用 Golang + Echo v5 + Vue3 + TypeScript 的现代化、模块化、可测试、可部署、可长期维护的后端与前端系统。

以实际业务行为为依据，以功能完整性为第一原则，以工程质量为长期目标。