# API 文档（入口）

本仓库的 API 文档已统一收口，**不要直接编辑本文件**：

- 权威契约（自动生成）：[`docs/api/openapi.yaml`](docs/api/openapi.yaml)
- 契约维护与当前边界：[`docs/api/README.md`](docs/api/README.md)
- 模块 / 权限 / 端点索引：[`docs/api/api-inventory.md`](docs/api/api-inventory.md)
- 统一响应与错误规范：[`docs/api/response-standard.md`](docs/api/response-standard.md)
- 运行时文档：`GET /api/docs`（Swagger UI）、`GET /api/openapi.json`
- 修改路由后：`cd backend && make openapi`，并运行 `go test ./...` 校验契约同步

早期手工维护的完整接口清单已作为历史资料归档到
[`docs/migration/archive/api-manual-legacy.md`](docs/migration/archive/api-manual-legacy.md)。
