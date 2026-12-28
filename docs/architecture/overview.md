# 架构总览

## 目标

在保留原 Python 系统业务行为的前提下，用 Go + Echo v5 重建后端，
用 Vue 3 + TypeScript 重建前端，形成可独立运行、测试、部署与长期维护的
前后端分离系统。

## 当前形态（2026-12-28）

```text
cmd/server/main.go
  │  signal.NotifyContext（应用 root Context）
  ▼
internal/bootstrap（唯一 Composition Root）
  ├── wire_database.go   打开 SQLite / PostgreSQL / MySQL 并迁移
  ├── wire_infra.go      Cache、Tasks、CronScheduler、tdx 及全部行情源、klinefill
  ├── wire_modules.go    27 个业务模块的 Service / Handler → []http.RouteMount
  ├── wire_jobs.go       8 个 Cron Job（nt-sync / hot-rank / cb-rescan / proxy / auction / daily / backfill / wencai-subscriptions）
  └── wire_http.go       NewRouter（只处理 HTTP） + NewServer
        │
        ▼
internal/transport/http  中间件、认证门禁、健康检查、挂载 RouteMount、SPA 兜底
        │
        ▼
internal/modules/*       业务规则（22 个模块通过 ports.go 定义消费方接口）
        │
        ▼
internal/store + platform/*  数据库 / 缓存 / 任务池 / 行情源
```

详细结构见 [`backend.md`](backend.md)，依赖规则见
[`agent-architecture-rules.md`](agent-architecture-rules.md)。

## 形态

**模块化单体（modular monolith）**：单一 Go 进程，内部按业务领域分模块。
默认不拆微服务；只有在明确出现独立伸缩、隔离或部署需求时才评估拆分。

## 分层与依赖方向

```
            ┌──────────────────────────────┐
HTTP ──────►│ transport/http (Echo v5)     │  路由、中间件、错误转换
            └──────────────┬───────────────┘
                           │ 调用
            ┌──────────────▼───────────────┐
            │ modules/<domain>             │  handler → service → repository
            │  handler / service / repo    │  业务规则只在这里
            └──────────────┬───────────────┘
                           │ 依赖接口
            ┌──────────────▼───────────────┐
            │ platform/*                   │  database / cache / marketdata / logger
            └──────────────┬───────────────┘
                           │
            ┌──────────────▼───────────────┐
            │ 外部系统                      │  SQLite/MySQL/PG、行情源、Redis、文件
            └──────────────────────────────┘
```

硬性规则：

1. `modules` 不导入 `transport/http`；路由由 `transport/http/router.go` 组装。
2. `service` 不接收 `*echo.Context`，只接收 `context.Context` 与 DTO。
3. `repository` 不感知 HTTP。
4. `platform` 只提供基础设施能力，不含业务规则。
5. 模块之间通过显式接口/服务调用，不允许隐式全局状态。

## 数据边界（硬性规则）

系统仅处理沪深股票（含沪深 ETF/LOF 等非北交所标的），**排除全部北交所、北证、新三板股票与内容**：
代码前缀 4/8/92、BJ/BSE 标识、北证指数（如 899050）以及含“北交所/北证/新三板”等文本的问句与记录均在前后端统一拦截或过滤。
详细范围、实现位置与存量数据库边界见 [beijing-exchange-exclusion.md](beijing-exchange-exclusion.md)。

## 关键设计

### 数据源抽象

`platform/marketdata.Provider` 定义行情能力（代码表、盘口、日 K……）。
首选实现为通达信（`injoyai/tdx`）；其他源作为兜底适配器。业务模块只依赖接口，
因此可以按股票/数据类型组合多个源，或在某个源故障时降级。

### 策略插件

`modules/strategy` 定义 `Strategy` 接口（名称、模式、运行入口）。
每套战法一个实现文件并注册到注册表；新增策略不修改分发逻辑。
回测复用同一接口，保证选股与回测口径一致。

### 统一响应与错误

所有 Handler 经 `shared/httpx` 输出 `{code, message, data}`。内部错误在
`ErrorHandler` 中分类：应用错误（可展示）、Echo HTTP 错误、未知错误
（记录日志，对外只返回 500）。

### 后台任务

`internal/jobs` 用 `context` 管理任务生命周期，随 HTTP 服务一起优雅停止。
多实例部署时需数据库锁或单实例约束，避免重复执行。

## 前端

Vue 3 + TypeScript + Vite + Vue Router，Pinia 仅在确有跨页面共享状态时引入。
页面、组件、composables、API 模块、stores 职责分离；所有请求经统一 API 客户端。

### 弹窗与错误提示约定

- 所有自定义弹窗/抽屉通过 `composables/useDialog.ts` 统一管理：弹窗栈保证仅栈顶响应 Esc/Tab，Tab 焦点圈定，打开聚焦/关闭归还触发元素，卸载自动解绑；局部输入需自行处理 Esc 时标记 `data-esc-local`。
- `api/error.ts` 的 `describeApiError` / `safeServerMessage` 统一生成可展示错误：5xx 一律使用稳定文案（可附合法 `request_id`），4xx 仅接受清洗后的短业务提示；`api/index.ts` 不再向组件透传原始 `response`，页面不得直接读取后端 `message`。

### API 客户端：401 与超时策略

- 登录态在 HttpOnly Cookie 中，前端 `auth.ts` 不缓存 token；首次导航与挂载通过 `/api/auth/me` 校验并刷新角色/权限。
- 全局 401：`api/index.ts` 拦截 401 并回调 `main.ts` 注册的处理器，清空身份状态后跳转 `/login?redirect=<原路径>&expired=1`，登录页展示「登录状态已失效」提示；并发 401 只跳转一次，登录/登出/`me` 请求跳过以避免循环。
- 403：路由守卫跳回 `/review?login=1&denied=<路径>` 并打开切换账号弹窗，明确提示当前账号缺少该页面权限；侧边栏点击受限菜单同样给出提示。
- 超时：普通请求默认 30s（`DEFAULT_REQUEST_TIMEOUT`）；后端 `server.write_timeout_sec = 60`。仅明确同步长耗时接口（问财查询/立即运行、组合刷新、日记导入导出、可转债回填、清理北交所、补跑覆盖度/删除年度数据等）使用 65s（`LONG_REQUEST_TIMEOUT`，比服务端 60s 多留 5s 以读取错误响应）；备份 zip 下载走流式 `timeout: 0`，其余长任务统一使用任务 ID 轮询。


### 生命周期与清理约定

- 页面定时器/轮询必须在卸载时停止：普通周期数据用 `usePoll`（自带可见性暂停与卸载清理）；后台任务轮询统一用 `pollTask` + `AbortController`（`useAbortOnUnmount` 或组件 `onBeforeUnmount` abort），不再手写裸 `setInterval` 轮询。`NationalTm` 的同步/修复任务轮询已迁移为 `pollTask`，卸载时 abort 并阻止在途响应回写。
- 全局监听（`window`/`document`）用命名函数成对注册/移除，放在 `onMounted`/`onBeforeUnmount` 或 `onUnmounted`；`App.vue` 卸载时同时清理时钟、交易日每日状态定时器、全屏监听与预警引擎（`stopAlertEngine` 移除其 `storage`/`visibilitychange` 监听和定时器）。交易日状态在 `localStorage` 按东八区自然日缓存，成功获取后当天不再请求 `/api/trading-day`，仅在零点后或首次失败重试时刷新。
- 防抖/延迟定时器与异步回调均需在卸载时 `clearTimeout` 并以 `disposed` 标志阻止回调创建新轮询或触发下载（`Portfolio`、`Watchlist`、`HotRank`、`Picker`、`TradeDatePicker`、`DataManage` 已按此收口）。
