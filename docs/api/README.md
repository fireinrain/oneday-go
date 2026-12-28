# API 文档与契约

## 权威来源

1. **签入契约**：[`openapi.yaml`](openapi.yaml) —— 由 Go 路由器实际注册的路由自动生成，
   包含每个接口的认证方式（HttpOnly Cookie / Bearer）、`x-required-permission`、请求体模型
   和统一响应/错误信封。
2. **运行时文档**：服务启动后访问 `/api/docs`（Swagger UI）或 `/api/openapi.json`
   （与签入契约由同一生成器输出）。
3. **响应规范**：[`response-standard.md`](response-standard.md)。
4. **模块索引**：[`api-inventory.md`](api-inventory.md)。

## 生成与校验

```bash
cd backend
make openapi      # 重新生成 ../../docs/api/openapi.yaml
go test ./internal/bootstrap -run '^TestOpenAPIContract$' -count=1
```

`TestOpenAPIContract` 在完整装配路由后获取 `/api/openapi.json`，与签入的 YAML 做语义比较；
任何新增/删除/修改路由而未同步契约都会使测试失败。它同时检查：

- 所有已注册的 `/api` 路由都出现在契约中；
- 每个 operation 都有 `x-required-permission`，不能为 `unclassified`；
- 每个写路由（POST/PUT/PATCH/DELETE）要么声明了具体请求体 schema，要么显式列入“无请求体”；
- 写路由权限声明与 `TestWriteRoutePermissionMatrix` 的实际中间件权限矩阵一致。

## 新增路由时怎么做

1. 在 `backend/internal/transport/http/apidocs_contract.go` 中：
   - 为新路径前缀补充 `routeAccessFor` 权限规则；
   - 有 JSON 请求体：加入 `requestSchemaRefs` 并在 `openAPISchemas()` 定义字段；
   - 无 JSON 请求体：加入 `noRequestBody`。
2. 更新 [`api-inventory.md`](api-inventory.md) 的模块/权限索引。
3. 运行 `make openapi` 并提交更新后的 `openapi.yaml`。
4. 运行 `go test ./internal/bootstrap ./internal/transport/http` 验证契约与路由权限。

## 当前边界

- 路径参数由生成器从 Echo 路由自动提取；查询参数尚未自动抽取，具体参数见 handler 的
  `QueryParam` 实现与前端调用。
- 统一成功/失败信封已建模；成功响应 `data` 的内部字段仍按业务模块返回，未逐接口建模。
- `/api/docs` 的 Swagger UI 资源通过 CDN 加载，离线环境只能使用 `/api/openapi.json` 或签入的
  `openapi.yaml`。
