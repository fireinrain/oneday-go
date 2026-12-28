# API 响应规范

## 成功

```json
{ "code": 0, "message": "ok", "data": {} }
```

## 分页成功

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "items": [],
    "pagination": { "page": 1, "page_size": 20, "total": 0, "pages": 1 }
  }
}
```

## 失败

```json
{ "code": 502, "message": "指数日K暂不可用", "data": null, "request_id": "req-123" }
```

- `code`：业务错误码；当前沿用原系统约定，默认等于 HTTP 状态码，成功为 0。
- `message`：可安全展示的中文提示。
- `data`：失败时恒为 `null`。
- `request_id`：失败响应附带，取自 `X-Request-ID`；用于对照服务端日志排查，成功响应省略。
- HTTP 状态码与 `code` 同时表达错误类别；不得只返回 200。

## 错误类别

| 场景 | HTTP | code |
|---|---|---|
| 参数错误 | 400 | 400 |
| 参数校验失败 | 422 | 422 |
| 未登录 / Token 失效 | 401 | 401 |
| 权限不足 | 403 | 403 |
| 资源不存在 | 404 | 404 |
| 方法不允许 | 405 | 405 |
| 请求体过大 | 413 | 413 |
| 数据冲突 | 409 | 409 |
| 限流 | 429 | 429 |
| 依赖不可用 | 503 | 503 |
| 未知内部错误 | 500 | 500 |

## 安全约束

- 不返回 SQL、堆栈、文件路径、密钥、上游 URL 或第三方原始错误。
- 内部错误必须写结构化日志（含 request_id），客户端只看到稳定文案与 `request_id`。
- 第三方/上游故障统一用 `apperr.Upstream("稳定中文文案", err)`（502）或 `apperr.ServiceUnavailable(...)`（503）；原始 `err` 仅保存在 `apperr.Error.Err` 中供日志记录。
- 异步任务状态、降级回退字段（如 `error` / `warnings`）遵循同一规则：只返回稳定文案，原始错误写日志；任务状态由 `tasks.publicTaskError` 兜底。
- 认证与授权必须在后端执行，前端隐藏按钮不构成权限控制。

## 前端消费约定

- 页面统一使用 `web/src/api/index.ts` 的响应拦截器；拦截器通过 `web/src/api/error.ts` 的 `describeApiError` 生成可展示错误，只暴露 `message`、`status`、`requestId`、`canceled`，**不再把原始 `err.response` 挂到错误对象上**。
- 前端对 5xx 一律不展示后端原文，按 502/503/504 与其它 5xx 给固定中文文案（可附经格式校验的 `request_id`）；4xx 仅接受清洗后的短业务提示，命中 SQL、DSN、URL、堆栈/文件路径、凭证关键词、HTML 错误页或底层异常文本时按状态码兜底。
- 页面不得直接读取 `e.response.data.message`，也不得自行拼接上游/内部错误文本；新增错误提示直接使用捕获到的 `e.message`。
- 取消、超时、无响应分别展示「请求已取消」「请求超时，请稍后重试」「网络连接失败，请检查网络后重试」。
- 对应实现与测试：`web/src/api/error.ts`、`web/src/api/error.test.ts`、`web/src/api/index.ts`。

## 实现位置

`backend/internal/shared/httpx`（信封、分页、集中错误处理）；`web/src/api/error.ts`（前端展示层脱敏兜底）。
