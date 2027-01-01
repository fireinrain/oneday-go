# 迁移进度

> 记录 2026-12-28 全局审查及复权收尾的最近轮次，按时间倒序（新 → 旧）。
> 更早轮次见归档：[2026-12-21~12-27（131–152）](archive/progress-rounds-131-152-pre-audit.md)、
> [2026-12-21~12-24（1–130）](archive/progress-rounds-1-130.md)。
> 当前状态看 [status.md](status.md)，逐模块状态看 [feature-matrix.md](feature-matrix.md)。
>
> 编号说明：2026-12-28 全局审查后的轮次编号从「第一百三十七轮」重新起算，
> 与历史归档中的部分轮次（如 12-25 第 151、12-21 第 137–139）存在重号；引用时请带日期。

## 2026-12-29（第一百五十四轮：北交所数据清理异步化与查询优化）

### 背景

线上点击「清理北交所」后网页超时：原接口同步执行，`daily_kline` 的 `TRIM(code) LIKE ...` 删除约 29 秒，随后 `RefreshKlineYearStat` 两次千万行全表聚合约 43 秒，合计超过前端 65 秒与后端 60 秒写超时。

### 实现摘要

- Store：新增 `PurgeBeijingDataWithProgress(ctx, progress)`，保留 `PurgeBeijingData(ctx)` 兼容包装；删除代码列改为索引友好的原始前缀范围条件（`4/8/92`、`BJ/BSE`），与名称/问句文本条件拆分执行；20 万行以内小表追加脏数据兜底扫描；仅当删除过 `daily_kline` 或年度汇总仍残留北交所代码时才重算年度统计；`RefreshKlineYearStat` 改为一次 `(year, code)` 聚合 + 日期索引枚举交易日，减少一次全表聚合；进度回调覆盖扫描/清理/提交/重算各阶段。
- dataadmin：新增 `PurgeManager` 后台任务管理器（同一时间单任务、root Context 生命周期、Shutdown 等待、60 分钟保留、失败文案脱敏、完成后失效 `api:` 缓存）；`POST /api/data/purge-beijing` 改为启动任务并返回 `task_id`；新增 `GET /api/data/purge-beijing/:task_id` 查询进度；权限仍为 `user:manage`（仅超级管理员）。
- 前端：`DataManage.vue` 点击清理后改为轮询任务状态并展示进度条与当前阶段，完成后展示清理条数/表分布/告警并刷新状态；`api` 增加 `purgeBeijingStatus` 与 `PurgeBeijingTask` 类型；页面卸载时清理轮询定时器。
- 测试与文档：补充 Store 清理（含前缀/后缀/空白脏数据、进度回调、无删除跳过年度重算）与异步管理器单测；同步 `beijing-exchange-exclusion.md`、`decisions.md`、`known-issues.md`、`feature-matrix.md`、`data-lineage.md` 和 OpenAPI 契约。

### 验证

- 本地 1.8GB / 1024 万行数据库副本实测：清理接口 SQL 阶段约 3.2 秒（原约 72 秒）；需要重算年度统计时约 32 秒，但已由后台任务执行并上报阶段，不再占用 HTTP 请求；清理后全库代码/文本关键词检查无北交所残留。
- `go test ./internal/store ./internal/modules/dataadmin ./internal/bootstrap ./internal/transport/http` 通过；前端 `npx vue-tsc --noEmit` 通过。

## 2026-12-28（第一百五十三轮：trading-day 按日缓存）

### 改动

- 前端 `App.vue`：移除每 5 分钟 `setInterval` 轮询；新增 `utils/tradingDay.ts`，按东八区自然日把 `{date, isTradingDay}` 缓存到 `localStorage`，当天刷新/重开页面与重新登录直接复用，仅在东八区零点后或首次请求失败（5 分钟后重试，不落缓存）时再请求 `/api/trading-day`；卸载/退出登录仍清理定时器并用 generation 丢弃过期响应。
- 后端 `calendar` handler：日历完整的年份把 `trading-day` 缓存 TTL 从 1 小时改为到东八区当日结束；缓存命中时直接返回，不再查询日历或触发缺口抓取；日历缺失/抓取失败仍按工作日近似并保留 1 小时 TTL，避免错误近似被缓存整天。

### 验证

- `go test ./internal/transport/http/handlers/calendar/ -count=1`、`go vet` 通过（新增缓存命中与 TTL 单测）。
- `npm test -- --run src/utils/tradingDay.test.ts` 4 项通过；`npm run build` 通过（仍仅有 Vite 500KB chunk 告警）。

## 2026-12-28（第一百五十二轮：文档收尾与现状同步）

### 已完成

- 重写 [`docs/README.md`](../../docs/README.md)：按「现状 / API / 迁移过程 / 历史资料 / 审查质量」重新索引，补齐 corporate-action-ledger、beijing-exchange-exclusion、审计报告与归档文件，明确现状文档与历史快照边界。
- 同步根 [README.md](../../README.md) 与 [backend/README.md](../../backend/README.md)：Vite 代理改为当前 `:8080`；构建/测试命令更新（`vue-tsc -b`、Vitest 内容、race、覆盖率、contract、三方言集成）；认证公开路径、Cookie + CSRF、CI 工作流（新增 db-matrix，docker 仅 tag/手动）与当前三方言/目录说明。
- 同步架构文档：overview 更新为 27 个业务模块 / 22 个 ports.go / 8 个 Cron Job（新增 wencai-subscriptions）并补弹窗与错误提示约定；backend 更新 Cron 列表与端口数；deployment 更新公开路径、Cookie/CSRF、单实例约束与 CI；database-dialects 把立项障碍标为 2026-12-23 快照，修正迁移目录（根目录 SQLite + `mysql/` + `postgres/`）、生成脚本与 0008；agent-architecture-rules 去掉固定测试包数；technical-debt 更新重活组 11 步与 22 个模块。
- 清理 `docs/migration/known-issues.md`：修复 4 列/3 列混用与空行断表，拆为「未解决 / 已接受边界」（K-010/013/019/022/027/050/051/052/053）与「已解决」（57 项），按编号排序；K-008/K-048/K-022 等旧计数与措辞同步。
- 同步 `data-lineage.md`：补全东财成交额榜/可转债、腾讯可转债日K、财联社板块资金/涨停原因、CoinLore+Gate、socks5 代理池、同花顺官方 hithink 的当前状态；`market_snapshot` 与遗留 `nt_corporate_actions` 说明；删除已过时的「未迁移/待确认」项。
- 同步 `status.md` / `feature-matrix.md` / `api-inventory.md` / `response-standard.md`：补 P2-6 与审查处置边界；删除功能矩阵重复的「用户管理」「国家投资页」行；后台调度 8 个 Cron、重活 11 步；API 文档改为自动生成契约 + 契约测试；补前端 `describeApiError` 消费约定与 410 墓碑说明。
- 整理历史资料：`api.md` 改为入口页，原 1087 行手工清单归档为 `docs/migration/archive/api-manual-legacy.md` 并标注不再维护；`DESIGN.md`、`docs/oneday-go架构优化/README.md`、01/03 原项目分析加历史声明；`progress.md` 拆出 2026-12-25~12-27（131–152）到 `archive/progress-rounds-131-152-pre-audit.md`，保留 2026-12-28 最近 20 项按时间倒序排列，并说明重号。
- 全局审查报告顶部追加「修复进展同步」表（P0/P1/P2 处置与用户要求不处理项），原文证据保留不回改。

### 验证

- Python 扫描全部 Markdown 相对链接：0 失效（含归档与文档索引）。
- `git diff --check`：通过。
- 本轮仅修改 Markdown 文档与 `api.md` 入口，未修改 Go/前端代码，未重跑后端/前端测试。

## 2026-12-28（第一百五十一轮：P2-6 前端弹窗可访问性与 API 错误提示脱敏）

### 实现

- 新增 `web/src/composables/useDialog.ts`：全局弹窗栈；仅栈顶响应 Esc/Tab；Tab/Shift+Tab 在弹窗内循环；打开时记录触发元素并聚焦弹窗，关闭/卸载归还焦点（嵌套关闭回到下层弹窗）；卸载自动解绑捕获监听；`[data-esc-local]` 允许局部输入框先处理 Esc。
- 全部自定义弹窗/抽屉接入 `useDialog` + `role="dialog"`、`aria-modal="true"`、`tabindex="-1"` 与可读标签：App 登录/移动菜单、AlertCenter、KlineModal、EmChartModal、AuctionHistoryModal、AuctionValidationModal、UserManage（新增/编辑、重置密码）、HotRank 趋势弹窗、FundFlow（历史排名/排名历史）、Watchlist（搜索、预警）、NationalTm 持仓详情、Track 跟踪详情、Portfolio 抽屉、Review 行业明细、Diary 盈利曲线与清空确认；Portfolio 旧手写 keydown 监听与 `unbindDrawerKey` 已移除；EmChartModal/AlertCenter 旧全局 Esc 监听已移除。
- 可访问性：symbol-only 按钮（清空搜索、清空问句、分组重命名/删除、关闭提示、关闭各弹窗）补 `aria-label`；TradeDatePicker 日历按钮、前后月、输入、日期格键盘操作与 Esc；ThemePicker `aria-expanded`/`role="menu"`/Esc；App 桌面/移动导航与折叠/全屏按钮补键盘和标签；`styles.css` 增加统一 `:focus-visible` 焦点环。
- API 错误脱敏：新增 `web/src/api/error.ts`；`api/index.ts` 拦截器改用 `describeApiError` 并不再挂原始 `response`；`DataManage.vue` 仅使用 `e.message`。5xx 固定文案（可带合法 request_id），4xx 仅接受清洗后的短业务提示，命中 SQL/DSN/堆栈/路径/凭证/HTML/网络内部错误时按状态码兜底；取消/超时/无响应分别固定提示。
- 测试：新增 `useDialog.test.ts`（6 项）与 `error.test.ts`（20 项）；原有 `reportMarkdown.test.ts`（5 项）保持通过。
- 文档：D-044、K-066、本轮进度。
- 按用户要求未处理：不对 HotRank 第三方外链做 HTTPS/代理改造（P0 已停用）；P2-2、P2-3/4/5 保持原样。

### 验证

- `npm test`（Vitest）：3 个测试文件、31 项全部通过。
- `npm run build`（`vue-tsc -b && vite build`）：通过；保留 Vite 默认 500KB 大包告警。
- 本轮仅改前端与文档，未改后端，未重新运行 Go 测试。

## 2026-12-28（第一百五十轮：P2-1 API 契约自动生成与文档漂移清理）

### 实现

- `backend/internal/transport/http/apidocs_contract.go`：逐路由权限分类（`routeAccessFor`）、写路由请求体 schema 映射（`requestSchemaRefs`）与无请求体清单（`noRequestBody`）；覆盖 auth/users、data/backfill、review/indices/live/attention、track、ff、auction、hot-rank、nt、diary、watchlist/zengzt/cb-volume、portfolio、game、strategy/pick/backtest/wencai、reports、交易日与日 K 例外；未分类/未建模会被契约测试拦截。
- `docs.go`：operation 增加 `x-required-permission`、可选 `x-optional-permission`、描述；受保护接口声明 `cookieAuth`（`ffs_session`）或 `bearerAuth`；写路由引用具体请求体 schema 或无请求体（不再无条件 `{type:object}`）；响应统一 `Envelope` + `ErrorEnvelope`（含 `request_id`）与 400/401/403/422/429/503 错误模型；`components` 增加 `cookieAuth`、`ErrorEnvelope`、请求体模型。
- `backend/internal/bootstrap/openapi_contract_test.go`：完整装配后校验 `/api/openapi.json` 与 `docs/api/openapi.yaml` 语义一致、全 `/api` 路由覆盖、权限不为 `unclassified`、写路由不落 `JsonObject`；`UPDATE_OPENAPI=1` 写入契约；`Makefile` 增加 `make openapi`。
- `route_permissions_test.go`：读取运行时 OpenAPI 并把写路由具体路径匹配到模板，校验 `x-required-permission` 与实际权限矩阵一致。
- 文档：`docs/api/openapi.yaml`（新增，自动生成）、`docs/api/README.md`、`docs/api/api-inventory.md` 重写为 Go 现状；README 更新数据库方言、契约/API 入口、质量门禁，删除“56 个测试包”硬编码；`docs/architecture/backend.md` 更新契约章节；`docs/migration/status.md` 更新为 2026-12-28 当前状态，旧快照保留为 `status-2026-12-24.md`；`docs/README.md` 同步索引；`config.go` 修正 `SQLitePath` 方言注释/错误文案；D-043、K-065。
- 依赖：`gopkg.in/yaml.v3` 从间接依赖提升为直接依赖（`go mod tidy`）。

### 验证

- `make openapi` 重新生成契约成功；`go test ./internal/bootstrap -run '^TestOpenAPIContract$' -count=1` 通过。
- `go test ./internal/transport/http -run 'TestAPIDocs' -count=1` 通过（新增 cookie/bearer、LoginRequest 引用、ErrorEnvelope、用户管理权限断言）。
- `go test ./internal/bootstrap -run '^TestWriteRoutePermissionMatrix$' -count=1` 通过（含写路由 OpenAPI 权限声明一致性）。
- 全量验证通过：`gofmt -l .` 无输出；`go vet ./...`、`go build ./...`、`go test ./... -count=1`、`go test -race ./... -count=1` 全部通过；`check_backend_coverage.sh` 通过（store 47.2% >= 40%，写路由 handlers 29.8% >= 25%）。
- 前端回归：`npm test`（Vitest 1 文件 5 项）通过；`npm run build`（vue-tsc + vite build）通过，保留 Vite 默认 500KB 大包告警。

## 2026-12-28（第一百四十九轮：P1-8 报告 Markdown 消毒）

### 实现

- 新增 `web/src/utils/reportMarkdown.ts`：独立 `Marked` 实例将原始 HTML token 转义为文本（禁止 raw HTML 进入 DOM）；DOMPurify 白名单消毒，禁止表单/嵌入/样式/SVG/MathML 标签、`style`/`srcset`/`data-*` 属性；外链统一 `target="_blank"` + `rel="noopener noreferrer"`，页内 `#` 锚点不强制新窗口。
- `web/src/views/Reports.vue`：`marked.parse` + `v-html` 改为 `renderReportMarkdown`；更新安全注释；`buildToc` 外链兜底跳过页内锚点。
- 新增 `web/src/utils/reportMarkdown.test.ts`（Vitest + jsdom）：覆盖常规 Markdown 保留、脚本/iframe/style/事件处理器/`javascript:`/`data:text/html` 剥离、原始 HTML 转义、外链与页内锚点属性断言、DOM 无 style/svg/math 节点。
- 依赖与 CI：`dompurify` 加入 dependencies；`vitest`、`jsdom` 加入 devDependencies；`package.json` 新增 `test: vitest run`；`ci.yml` 前端增加 `npm test`。
- 文档：D-042、K-064、本轮进度。

### 验证

- `npm test`（Vitest）：1 个测试文件、5 项断言全部通过。
- `npm run build`（`vue-tsc -b && vite build`）：通过；仍保留 Vite 默认 500KB 大包告警（P1-4 约束）。
- 本轮未改后端，未重新运行 Go 测试。

## 2026-12-28（第一百四十八轮：P1-6 后端关键数据路径集成、权限矩阵与覆盖率门禁）

### 实现

- **跨方言 store 集成测试**：新增 `backend/internal/store/critical_paths_integration_test.go`，`TestCriticalStoresIntegration` 覆盖 SQLite 常跑、PostgreSQL 16 / MySQL 8（`PG_TEST_DSN` / `MYSQL_TEST_DSN`）的 auth SQL 仓储（用户/会话/过期清理/重复冲突）、wencai（收藏/订阅/运行/快照/级联删除）、watchlist（增删/提醒/分组/导入/均线）、diary（保存/筛选/统计/导入导出/清空）、portfolio（持仓/成交/净值/公司行动/搜索/删除级联）、nationaltm（基础资料/行情/股东/持仓/历史成本/修复与考古目标/排除北交所）读写路径；每个子用例前清空业务表。
- **并发边界**：集成测试新增并发子用例（并发收藏同一问句、同日日记 upsert、同一公司行动并发入账、并发追加成交）；`nationaltm/ntjob_test.go` 新增并发 `Start` single-flight 测试；`auth/login_guard_concurrency_test.go` 新增并发失败累计/限流隔离测试。
- **写路由权限矩阵**：新增 `backend/internal/bootstrap/route_permissions_test.go`，覆盖全部写路由的匿名 401、viewer 403、仅 `user:manage` 路由对普通 admin 403（权限中间件拦截，不产生业务副作用）。
- **CI 与门禁**：`ci.yml` 增加 `go test -race ./...` 与 `backend/scripts/check_backend_coverage.sh`；`db-matrix.yml` 的 PG/MySQL 步骤同时运行 `platform/database` 与 `internal/store`（`-p 1` 串行）。覆盖率最低阈值：store >= 40%（实测 47.2%）、写操作路由所属 handler 包合计 >= 25%（实测 29.8%）。
- **测试发现并修复的缺陷**：
  - PostgreSQL `0005` 生成的 `portfolio_corporate_action.id` 缺自增序列：新增 `0008_portfolio_corporate_action_identity.sql`（PG 设置序列默认值与 `setval`；SQLite/MySQL 空操作占位）。
  - `UpsertNTStockBasic` 使用 `INSERT OR REPLACE` 在 PostgreSQL 报语法错误：改用 `Dialect.UpsertSuffix`。
  - `modules/auth/repository.go` 的 `isUniqueViolation` 不识别 MySQL 1062：增加 pgx `PgError 23505` / mysql `MySQLError 1062` 类型判断。
  - `SaveDiary` 事务内先查再写导致 SQLite 并发 `SQLITE_BUSY`：改为单条原子 UPSERT（MySQL `LAST_INSERT_ID(id)`，SQLite/PG `RETURNING id`）。
  - `ApplyPortfolioCorporateAction` 并发先查后写触发 `SQLITE_BUSY` 且存在重复入账窗口：改为事务内先抢占账本唯一键（`Dialect.UpsertSuffix` + `RowsAffected`），再更新持仓/组合现金，失败整体回滚。
- **文档**：`architecture/backend.md` 测试策略、`architecture/database-dialects.md`、`migrations/README.md`、D-041、K-063、本轮进度。

### 验证

- `gofmt -l .` 无输出、`go vet ./...` 通过、`go test ./... -count=1` 全量通过。
- PostgreSQL 16 / MySQL 8 本机 Docker 实跑 `TestCriticalStoresIntegration` 全部子用例（含并发）通过。
- `bash backend/scripts/check_backend_coverage.sh`：store 47.2% >= 40%；写路由 handlers 29.8% >= 25%。
- `go test -race ./... -count=1` 全量通过（exit 0）。
- 本次只处理后端 P1-6；未处理前端 ESLint/Vitest/Playwright 与依赖漏洞扫描。

## 2026-12-28（第一百四十七轮：P1-5 前端生命周期清理收口）

### 实现

- `NationalTm.vue`：移除两个裸 `setInterval`，同步/修复任务轮询改用 `pollTask` + `AbortController`（2s 间隔、不退避、串行请求）；`onBeforeUnmount` abort 两路轮询并设置 `disposed`，在途响应/终态刷新不会在卸载后执行；新任务先 abort 旧轮询。
- `Portfolio.vue`：抽屉 `keydown` 改为 `bindDrawerKey`/`unbindDrawerKey` 成对管理（`nextTick` 回调校验 `drawerOpen`/`disposed`）；搜索防抖、blur 延迟与抽屉关闭延迟定时器统一清理；搜索异步回调加 `disposed` 守卫。
- `Watchlist.vue`（自选搜索防抖）、`HotRank.vue`（行点击防抖）、`Picker.vue`（复制提示）、`TradeDatePicker.vue`（blur 延迟）补齐卸载清理与卸载后回写守卫。
- `DataManage.vue`：新增 `disposed` 守卫，`onUnmounted` 标记后所有在途请求/回调不再创建新轮询、更新进度或触发备份下载。
- `localAlerts.ts` / `App.vue`：`stopAlertEngine` 一并移除 `storage` 与 `visibilitychange` 监听；`App.vue` 卸载调用 `stopAlertEngine` 并移除命名全屏监听，保留时钟/交易日轮询清理。
- 文档：`architecture/overview.md` 新增「生命周期与清理约定」，`decisions.md`（D-040）、`known-issues.md`（K-062）。

### 验证

- `npm --prefix web run build`（`vue-tsc -b && vite build`）通过。
- 本轮未改后端，未运行后端测试；未做浏览器手工切换页面验收。

## 2026-12-28（第一百四十六轮：P1-4 静态资源缓存、缺失资源 404 与 Go 层 gzip）

### 实现

- `backend/internal/transport/http/spa.go`：启动时预读内嵌静态资源，预计算 SHA-256 ETag 与 gzip 内容；请求阶段不再 `fs.ReadFile`。`assets/*` 返回 `Cache-Control: public, max-age=31536000, immutable`，`index.html` 与 SPA 回退返回 `no-cache`；支持 `If-None-Match` 304、HEAD、`Content-Length`、`X-Content-Type-Options: nosniff`。缺失的 `/assets/*`、`/assets` 及任何带扩展名路径直接 404，只有无扩展名路由回退 `index.html`；`/api*` 保持 API 404。
- Go 层 gzip：对 >=1KB 的文本/JS/JSON/XML/SVG 按 `Accept-Encoding: gzip` 返回预压缩内容（解析 q=0），附加 `Vary: Accept-Encoding`，gzip 与原始内容使用不同 ETag；Nginx 侧 gzip 保持启用。
- `web/vite.config.ts`：移除 `chunkSizeWarningLimit: 2000`，恢复 Vite 默认 500KB 告警。
- 按用户明确要求，未对 ECharts 做异步加载或独立 vendor chunk 拆分，仅保留大包告警可见。
- 测试：新增 `spa_test.go` 覆盖缓存头、ETag/304、缺失静态资源 404、SPA 路由回退、gzip 解压一致性、q=0、gzip ETag 304 与 HEAD；`TestSPAFallback` 补充缓存头与缺失资源 404 断言。
- 文档：`architecture/deployment.md`、`migration/decisions.md`（D-039）、`known-issues.md`（K-061）。

### 验证

- `go test ./internal/transport/http -run TestSPA -count=1` 通过。
- `go test ./...`、`go vet ./...`、`npm --prefix web run build` 结果见最终回复。

## 2026-12-28（第一百四十五轮：页面/按钮/接口权限分层收口）

### 实现

- 只读分析页统一 `data:read`：`web/src/auth.ts` `PAGE_PERMISSIONS` 补齐 `/review /hot-rank /ff /cloud /live /xuanxue /nt /quotes`，`/track` 与 `/watchlist` 页面改为 `data:read`；`web/src/App.vue` 侧边栏 `perm` 同步；后端 `review/indices/sentiment/live/xuanxue/fundflow(GET)/hotrank(GET)/nationaltm(GET)/usmarket/crypto` 全部显式挂载 `data:read`。
- `/track` 读写拆分：`track.Register` 接收读/写两组中间件，后端 GET `data:read`、POST/DELETE `data:write`；前端 `Track.vue` 只读隐藏刷新、补跑、批量停用、入场/退出/停用与复选框，保留只读的“刷新列表”“详情/K线”和加自选（`watchlist:write`）。
- 解除 `isAdmin` 误用：`FundFlow.vue` 抓取最新、`HotRank.vue` 加自选、`AlertCenter.vue` 与 `localAlerts.scan` 全部改为具体权限点；`useWatchlistToggle` 暴露 `canToggle`（`watchlist:write`），无权限时不拉 `/api/watchlist`、`toggle` 给出提示。
- 写操作按钮收口：`DataManage.vue` 抓取行情/日更/K线回补/资金导入包在 `can('data:write')` 内，只读时跳过 `loadBfStatus`，用户管理/备份/清理北交所改用 `user:manage`；`NationalTm.vue` 同步/重算/考古/修复仅 `data:write`；`HotRank`/`Review`/`Live`/`Auction` 加自选按钮按 `watchlist:write` 隐藏。
- `/watchlist`：页面权限 `data:read`；自选/曾涨停/可转债页签与添加按钮仅 `watchlist:write`，viewer 默认落到集合竞价并纠正地址栏，`onMounted` 仅在有写权限时加载自选与分组。
- 测试：`TestWiringEndToEnd` 增加 viewer 对 `/api/review/dates`、`/api/ff/dates`、`/api/nt/latest-date`、`/api/track/summary` GET 200，以及 `/api/track/refresh`、`/api/track/catch-up`、`/api/track/pool/999`、`/api/ff/fetch`、`/api/nt/sync` 返回 403。
- 文档：`architecture/backend.md`、`api/api-inventory.md`、`migration/decisions.md`（D-038）、`known-issues.md`（K-060）。

### 验证

- `npm --prefix web run build` 通过。
- `go test ./...`、`go vet ./...` 结果见最终回复。

## 2026-12-28（第一百四十四轮：P1-3 问财数据全局化与角色权限边界确认）

### 实现

- 新增迁移 `0007_wencai_global_scope.sql`（sqlite / postgres / mysql）：`wencai_favorite`、`wencai_subscription` 移除 `user_id`、用户级唯一约束与 `idx_wencai_favorite_user`；改为全局 `question_hash` 唯一；旧库重复问句保留最小 id，重复订阅的 run/pick 一并清理（README 说明）。
- Store `wencai.go`：收藏/订阅结构体移除 `UserID`，查询/写入/删除均不再带 `user_id`；`AddWencaiFavorite` upsert 冲突键改为 `question_hash`。
- Service `wencai`（favorites/subscriptions/performance/ports）与 HTTP `collections.go`：全部移除 `userID` 参数、归属校验与 `currentUserID`；`/api/wencai/favorites*`、`/api/wencai/subscriptions*` 仍仅受 `pick:run` 权限保护，所有登录账号共享全局收藏/订阅/运行记录/回测。
- 角色权限：确认 `RolePermissions` 已满足 `super_admin` 全部权限（含 `user:manage`）、`admin` 仅缺 `user:manage`；新增 `TestAdminAndSuperAdminPermissionDifferenceIsOnlyUserManage`、`TestAdminRoleCannotManageUsers`（admin 访问 `/api/users` 403，super_admin 200）。前端「用户管理」入口保持仅 `isSuperAdmin` 可见。
- 测试：`TestFavoritesCRUDGlobal`、订阅重复冲突改为全局语义；新增 `TestWencaiGlobalScopeMigrationUpgrade` 覆盖旧库重复数据清理、`user_id` 列移除与全局唯一约束。
- 文档：`architecture/backend.md`、`api/api-inventory.md`、`migration/feature-matrix.md`、`decisions.md`（D-037）、`known-issues.md`（K-059）。

### 验证

- `go test ./...`、`go vet ./...` 结果见最终回复；前端未改代码，沿用上一轮 `npm run build` 通过结果。

## 2026-12-28（第一百四十三轮：修复 P1-2 错误响应泄露上游/内部细节）

### 实现

- `shared/apperr`：新增 `Upstream(message, err)`（502）、`ServiceUnavailable(message, err)`（503）、`PublicMessage(err, fallback)`；原始错误只进入 `Err`，不进入对外消息。
- `shared/httpx`：失败信封增加 `request_id`（`omitempty`，成功响应不带）；5xx 一律使用稳定中文文案并保留日志，不再透传 `echo.HTTPError.Message`；补齐 500/502/503/504 文案。
- 业务模块：指数分时/日K、热榜分时、情绪缓存降级与 502、国家队 engine/service/job、数据管理备份/快照/三池/日线任务、策略表现兜底重算、资金流缓存降级、盘面/同花顺、报告、模拟游戏、竞价、可转债、玄学、问财兜底错误均改为稳定文案 + 服务端日志。
- 任务池：`tasks.publicTaskError` 只展示 `apperr.Message`、超时/取消固定提示或通用「任务执行失败，请稍后重试」；原始错误经 `sanitizeErrorText` 写日志，不再进入任务状态接口。
- 北交所清理告警：`PurgeBeijingData` 的 `warnings` 改为稳定文案，原始 DB 错误写日志。
- 文档：`docs/api/response-standard.md`、`docs/architecture/backend.md`、`known-issues.md`（K-058）。

### 验证

- 新增 `TestErrorHandlerUpstreamHidesDetailsAndReturnsRequestID`（502、`request_id`、响应不含上游 URL/路径/DSN）、`TestErrorHandlerHTTP500HidesMessage`、`TestTaskStatusHidesRawErrorDetails`。
- `go test ./...`、`go vet ./...` 结果见最终回复。

## 2026-12-28（第一百四十二轮：修复 P1-1 前端 401 全局处理与请求超时）

### 背景

全局审查 P1-1：前端 401 无全局处理、统一 Axios 超时 300s（后端 `write_timeout_sec=60`）、角色权限依赖 localStorage 缓存且权限不足无明确提示。

### 实现

- `web/src/api/index.ts`：默认超时改为 `DEFAULT_REQUEST_TIMEOUT = 30_000`；同步长耗时接口（问财查询/订阅立即运行、组合刷新、日记导入导出、可转债回填、清理北交所、补跑覆盖度、删除年度数据）使用 `LONG_REQUEST_TIMEOUT = 65_000`（后端 60s 多留 5s 接收错误响应）；备份 zip 流式下载保持 `timeout: 0`。新增 `setUnauthorizedHandler`，对非 auth 接口的 401 触发全局处理并保留 `status`。
- `web/src/main.ts`：注册全局 401 处理器，清空 auth 状态并跳转 `/login?redirect=...&expired=1`，并发 401 只跳转一次，捕获导航异常；登录/登出/`me` 请求在拦截器中跳过。
- `web/src/views/Login.vue`：展示会话失效提示，跳转目标仅允许站内绝对路径（防开放重定向）。
- `web/src/router.ts`、`web/src/App.vue`：权限不足跳转 `/review?login=1&denied=<path>`，打开切换账号弹窗并明确提示缺少对应页面权限；侧边栏受限菜单点击同样提示；游客带 `login=1` 时清理参数跳转登录页。
- `web/src/auth.ts`：导出 `clearAuthState` 供全局 401 处理。
- 文档：`architecture/overview.md`、`migration/known-issues.md`（K-057）。

### 验证

- `web` 下 `npm run build`（`vue-tsc -b && vite build`）通过。
- 未做浏览器人工验收（401 跳转、会话失效提示、权限不足弹窗）。

## 2026-12-28（第一百四十一轮：默认管理员密码启动告警）

### 背景

全局审查 P0-4：默认管理员密码 `admin123` 可直接用于新部署，启动时无告警。用户明确要求只在启动时如果仍是默认账号密码则打印告警日志提示修改，不做拒绝启动。

### 实现

- `modules/auth/service.go`：新增 `DefaultAdminPasswordInUse(ctx)`，扫描启用中的 `super_admin`，对实际密码哈希校验 `DefaultAdminPassword`（避免管理员已改密但配置仍为默认值时误报）。
- `bootstrap/app.go`：`authSvc.Init` 后调用 `warnDefaultAdminPassword`，命中时输出 `WARN`「检测到超级管理员仍在使用默认密码，请立即修改默认管理员账号密码」；检测失败仅记录告警日志，不阻断启动；不输出密码明文。
- 测试：`TestDefaultAdminPasswordInUse`（默认初始化命中、改密后不再命中、强密码初始化不命中）、`TestWarnDefaultAdminPassword`（日志出现且不含默认密码明文、改密后不再告警）。
- 文档：`architecture/backend.md`、`migration/known-issues.md`（K-056）。

### 验证

- `go test ./internal/modules/auth ./internal/bootstrap -run 'TestDefaultAdminPasswordInUse|TestWarnDefaultAdminPassword' -v` 通过。
- `gofmt -l internal cmd migrations` 无输出；`go vet ./...` 通过；`go test ./...` 全部通过。

## 2026-12-28（第一百四十轮：修复 P0-1 第三方代理/iframe/登录令牌存储）

### 背景

全局审查 P0-1：全网热度列表经本站同源代理加载第三方 JS、iframe 未设 sandbox、登录令牌存 localStorage。热度列表 iframe 与代理在上一阶段已停用，本轮补齐剩余的 Cookie 会话、CSRF 防护、匿名白名单清理与 iframe sandbox。

### 实现

- **认证迁移为 HttpOnly Cookie**：登录 Handler 将 token 写入 `ffs_session` Cookie（`HttpOnly`、`SameSite=Lax`、`Path=/`、7 天；TLS/`X-Forwarded-Proto: https` 或 `[auth].cookie_secure`/`AUTH_COOKIE_SECURE` 时 `Secure`），响应 DTO `token` 改为 `omitempty` 且 HTTP 清空；`TokenFromRequest` 优先 Bearer、否则 Cookie；Me/Logout/RequireUser/RequirePermission 全部接入；登出清除 Cookie 并吊销会话。
- **CSRF 与 CORS**：新增 `auth.CSRFGuard` 全局中间件，Cookie 写请求必须同源 Origin/Referer 或显式 CORS 白名单；显式 Bearer 与安全方法放行。CORS 显式配置时开启 `AllowCredentials`（Echo 拒绝 `*` 与凭证混用）。
- **热度代理**：保留 410 墓碑响应但移出匿名白名单，并移除 `wzslinker.top` HTTP 客户端装配。
- **前端**：`api` 停止读取 localStorage token，启用 `withCredentials`；`auth.ts` 启动清理旧 token/身份缓存，仅通过 `/api/auth/me` 以 Cookie 校验身份；路由守卫首次导航必校验；登出立即清 UI 并请求后端清 Cookie。
- **iframe**：`EmChartModal`（东方财富）与 `Cloud`（大盘云图）第三方 iframe 增加 `sandbox="allow-scripts allow-same-origin"`。
- **文档/配置**：`api.md`、`architecture/backend.md`、`architecture/beijing-exchange-exclusion.md`、`known-issues.md`（K-055）、`configs/config.toml`。

### 验证

- `go test ./internal/transport/http/handlers/auth ./internal/transport/http ./internal/bootstrap` 通过（新增 Cookie 属性/HTTPS Secure/登出清 Cookie、CSRF 9 个用例、23 个业务端点权限测试）。
- `gofmt -l internal cmd migrations` 无输出；`go vet ./...` 通过；`go test ./...` 全部通过；`web` 下 `npm run build` 通过。

## 2026-12-28（第一百三十九轮：补齐自选观察与复盘日记路由权限校验）

### 背景

全局审查报告 P0-2 指出：自选观察（`/api/watchlist/*`）与复盘日记（`/api/diary/*`）只经过全站登录校验，未校验 `watchlist:write` / `diary:write`，只读账号绕过前端后可直接读写甚至清空数据。

### 修复

- `handlers/watchlist/routes.go`、`handlers/diary/routes.go`：`Register` 增加可变参数 `mw ...echo.MiddlewareFunc`，在 `/watchlist`、`/diary` 分组上统一挂载（整组含 GET 均受保护），避免单个路由遗忘。
- `bootstrap/wire_modules.go`：为日记路由注入 `RequirePermission(in.auth, auth.PermDiary)`；把 `watchlistMW`（`RequirePermission(in.auth, auth.PermWatchlist)`）提前到自选路由装配前并传入自选路由组，继续复用给 `zengzt/pool`。
- `bootstrap/app_test.go`：`TestWiringEndToEnd` 扩展现有端到端装配测试，覆盖自选 13 个、日记 10 个端点：未登录 401、viewer 403、admin 与 super_admin 不被权限拦截；并验证具备权限时自选列表/日记情绪接口返回 200。
- 文档：更新 `architecture/backend.md`、`migration/feature-matrix.md`、`migration/known-issues.md`（K-054）。

### 验证

- `go test ./internal/bootstrap -run TestWiringEndToEnd -v` 通过。
- `gofmt -l internal cmd migrations` 无输出；`go vet ./...` 通过；`go test ./...` 全部通过。

## 2026-12-28（第一百三十八轮：数据管理新增“清理北交所”线上物理清理入口）

### 背景

用户要求在「数据管理 → 本地状态」的“数据备份”按钮右侧新增“清理北交所”按钮，将北交所/北证/新三板数据的物理移除逻辑放到该入口，便于线上直接执行清理。

### 实现摘要

- Store：新增 `PurgeBeijingData(ctx)`（`backend/internal/store/purge_bse.go`）与单测；动态读取三方言 schema，单事务按子表优先清理游戏/跟踪/自选/问财子表后删主表，再按代码列与文本列通用清理；板块表与可转债观察表按领涨股/正股清理；跳过用户私有内容与账本汇总表；提交后重算 `kline_year_stat`/`kline_year_code_cnt`、竞价日统计（分组写回，兼容 MySQL）与 `pick_perf_snapshot` 计数。
- dataadmin：Store 接口新增 `PurgeBeijingData`；Service 新增 `PurgeBeijing` 并在成功后失效 `api:` 缓存；HTTP 新增 `POST /api/data/purge-beijing`（`adminMW` 超级管理员，与备份一致）。
- 前端：`DataManage.vue` 在“本地状态”面板“数据备份”右侧新增“清理北交所”按钮（仅超级管理员显示），点击二次确认并提示先备份；新增 `api.purgeBeijing()` 与结果类型；成功后展示清理条数、涉及表分布并刷新本地状态；清理期间禁用备份/清理按钮。
- 文档：更新 `architecture/beijing-exchange-exclusion.md`、`migration/decisions.md`（D-036 补充）、`migration/known-issues.md`（K-053）、`migration/feature-matrix.md`。

### 验证

- `go test ./internal/store -run TestPurgeBeijingData -v` 通过；`go test ./internal/modules/dataadmin ./internal/store` 通过；`go build ./...` 通过。
- `web` 下 `npm run build`（`vue-tsc -b && vite build`）通过。
- 未做：未在真实生产库执行物理清理（需操作者线上点击确认并先备份）；未在浏览器人工验收按钮。

## 2026-12-28（第一百三十七轮：全系统硬性排除北交所/北证/新三板）

### 背景

用户提出硬性规定：整个系统不要处理任何涉及北交所股票的数据，也不要处理北交所/北证/新三板内容，优先处理。

### 实现摘要

- 新增 `backend/internal/shared/stockcode`（统一代码/市场/文本识别与 SQL 谓词）及 `backend/internal/store/stock_scope.go`（Store 读写过滤助手），覆盖全部 Store 查询/计数/汇总与写入。
- 数据源层过滤：东财涨停/炸板/跌停池、自由流通股本、资金流排行，腾讯行情/分时/日 K，同花顺热股/异动，通达信代码表/行情/日 K/指数成交额/复权事件（bj 交易所不再支持），thsweb 可转债正股，klinefill 补线拒绝北交所。
- 业务层过滤/拒绝：策略入口与各策略出口、问财问句与结果、收藏/订阅/盘后执行/至今表现、组合交易/搜索/行情/公司行动、自选、模拟游戏、跟踪池、国家队同步与历史回溯/分析、集合竞价采集与快照/验证、回测、指数白名单、玄学、资金流、全网热榜/异动/电报、曾涨停、可转债观察。
- 问财前端校验：`stockScope.ts` 与 `wencaiQuestion.ts` 增加北交所文本识别，`WencaiPick` / `WencaiFavorites` / `WencaiSubscriptions` 提交前直接提示；`Game` / `Watchlist` / `Portfolio` 代码输入同步拦截；A 股类型提示改为“沪深上市公司（不含北交所/北证/新三板）”。
- 原第三方全网热度列表 iframe 及同源代理停用：`HotRank.vue` 移除入口与 iframe，`heatlist_proxy.go` 返回 410（新增/更新单测验证不再请求上游）。
- 文档：新增 `docs/architecture/beijing-exchange-exclusion.md`，并更新 `architecture/overview.md`、`migration/data-lineage.md`、`migration/decisions.md`（D-036）、`migration/known-issues.md`（K-053）、`migration/feature-matrix.md`。

### 验证

- 后端：`go build ./...`、`go vet ./...`、`gofmt` 检查无输出；`go test ./...` 全部通过（含新增 `stockcode` 单测、停用代理测试、指数白名单测试、数据源/热榜/竞价/国家队等更新后的既有测试）。
- 前端：`npm run build`（`vue-tsc -b && vite build`）通过。
- 未做：生产历史库北交所数据物理清理（需用户批准），浏览器人工逐页验收。

### 备注

- 当前工作区原有复权/组合/国家队等未提交改动与本轮改动均未提交、未推送、未发布；未执行 `git reset/checkout/clean` 或覆盖用户改动。

## 2026-12-28（国家队 K-051 深度补齐 · 第五阶段）

### 已完成

- 迁移 `0006_nationaltm_history_cost_v2.sql`（三方言）：`nt_history_cost` 新增 `basis_date VARCHAR(16)`、`calc_version INTEGER NOT NULL DEFAULT 1`；不新增表（仍 56 张）。
- `nationaltm/adjust.go`：重构为 `CalcSingleHolderSeries` 按披露期重建状态：送转自动加股不计成本；配股按披露股数增量推定参与比例（0~1），被动股数单列 `PassiveDelta/BonusShares/RightsShares`，超出足额配股部分才归主动增持、低于仅送转部分归主动减持；现金分红按机构类型简化税后冲减净成本；主动增持按报告期 90 日 VWAP×0.95、减持按移动平均净成本结转；>180 天重置持有段；首期缺行情标记 `CostKnown=false`；同一报告期 `TOP10/TOP10_FLOAT` 去重优先 `TOP10`。
- `nationaltm/historytrace.go` + `store/nationaltm.go`：`NTHistoryCostRows/NTHistoryCosts` 读取 v2 字段；`UpsertNTHistoryCost` 改为 `store.NTHistoryCostRecord`；`RunHistoryTrace` 写入实际披露股数/名义净成本/`basis_date`/`calc_version=2`；增量考古目标纳入 `calc_version<2` 旧档案。
- `nationaltm/engine.go`：`RunAnalysis` 自动回填/升级缺失、旧版或落后于最新披露的 `nt_history_cost`，并用当期披露序列重建 `nt_positions_analysis`；成本/当前价换算按持有人视角事件（税后分红、按参与比例缩放配股）；`generateChangeAnalysis` 剥离送转/配股被动变化，纯被动不再误报增持/减持，被动与主动抵消/叠加分别列示；`RepairAnalysis` 改为直接全量重建。
- 前端：`NtHistoryCost` 接口补 `basis_date/calc_version`；`NationalTm.vue` 历史成本表头改为“回溯净成本/最新披露持股(万股)/净成本投入(万)/口径基准”。
- 测试：更新原有跨除权断言（送转后成本 4.75、实际股数 200、净投入 950 万元；跨除权盈亏 15.79%；修复 profit_opt 21.88%）；新增 `k051_test.go` 覆盖配股未参与/半额/足额/超额主动增持、红利税（0%/10%）、TOP10 与 TOP10_FLOAT 去重、变动文案主动/被动拆分；`adjust_test.go` 增加旧 `nt_history_cost` 自动回填与重复披露只生成一条分析结果断言。
- 文档：D-035、K-051、D-033、feature-matrix、data-lineage、migrations README。

### 已知边界（公开披露数据限制）

- 披露数据只有报告期期末持股，无法还原区间内每笔主动买卖的精确时点；按“区间持续持有 + 除权日顺序模拟”拆分，主动增减归集到报告期，配股与主动买卖同区间时参与比例只能推定。
- 红利税为简化假设：长期国家队机构 0%、其他机构 10%，不构成税务意见；不处理持股期限分档、红利税递延到卖出等细则。
- `nt_history_cost` 自动回填基于本地 `nt_shareholders` 可见披露；更早的完整历史仍需 `RunHistoryTrace(full)` 全量考古，增量考古会自动重试旧版本档案。
- `nt_positions_analysis.curr_price` 仍为原始最新价，跨除权日不可直接与复权盈亏率相减核对。

### 验证

- 后端：`gofmt -l internal` 无输出；`go vet ./...`、`go build ./...`、`go test ./...` 全部通过（`internal/modules/nationaltm` 全量测试通过，含新增 K-051 配股/红利税/去重/文案/自动回填用例；数据库迁移三方言集成测试通过，表数仍为 56）。
- 前端：`web` 下 `npm run build`（含 `vue-tsc -b`）通过。

## 2026-12-28（组合 portfolio 公司行动账本 · 第四阶段）

### 已完成

- 迁移 `0005_portfolio_corporate_actions.sql`（三方言）：`portfolio_position.opened_at` 记录当前持仓段首次买入日；新增 `portfolio_corporate_action` 幂等账本（唯一键 `portfolio_id+code+ex_date`），记录事件快照、股数/成本/现金变动、状态与说明；新库 56 张表。
- `store/portfolio.go`：`UpsertPortfolioPosition` 写入/保留 `opened_at`；新增 `ApplyPortfolioCorporateAction`（事务：查重 -> 更新持仓并清空旧价 -> 更新组合现金/已实现 -> 写流水）、`PortfolioCorporateActions`、`PortfolioDividendIncome`；`DeletePortfolio` 同步清理流水。
- `modules/portfolio/corporate.go` + `service.go`：
  - `applyCorporateActions` 懒结算：送转加股摊薄成本、现金分红（含税简化）入现金与已实现、配股默认自动足额参与（现金不足整笔放弃并记 `partial`/`skipped` 原因），事件按除权日排序；`ex_date > opened_at` 判断享权，除权日当天买入不享权。
  - `Trade` 成交前先结算至成交日再按原始价撮合；`Detail/snapshot`、`Refresh`、`RefreshAll`（盘后 `portfolio_refresh`）自动补记；`adjust_factors` 日更顺序在组合刷新之前。
  - 组合指标新增 `dividend_income`，`realized` = 卖出已实现 + 累计分红；详情响应新增 `corporate_actions`。
- 前端 `Portfolio.vue` + `api/index.ts`：新增“公司行动”流水表（除权日、方案说明、股数/现金变动、成本、状态）与“累计分红”展示。
- 测试：新增 `modules/portfolio/corporate_test.go` 覆盖送转+派息、配股足额/不足/部分、除权日买入不享权、除权日卖出先结算，以及重复查询/刷新幂等。
- 文档：`docs/architecture/corporate-action-ledger.md` 更新为组合已实施/模交未实施；D-034、K-052、K-050、feature-matrix、data-lineage、migrations README。

### 已知边界（K-052）

- 不做历史交易全量重放：旧库 `opened_at` 迁移按最早买入交易回填，旧持仓若曾在除权日前后部分买卖需人工核对；旧 `portfolio_trade.pnl` / 历史 `portfolio_nav` 不回溯重算。
- 补录早于已处理除权日的交易不会回溯调整，建议按时间顺序录入或重建组合。
- 现金分红按含税不扣红利税；配股默认自动足额参与，不支持逐事件选择参与/放弃；送转/配股股数四舍五入取整，不考虑碎股/停牌特殊规则。
- 模拟交易 `game` 仍按用户确认维持原样。

### 验证

- `gofmt -l internal` 无输出；`go vet ./...`、`go build ./...`、`go test ./...` 全部通过（含新增 `TestCorporateAction*` 与迁移表数 56 断言）。
- 前端 `npm run build`（含 `vue-tsc -b`）通过。

## 2026-12-28（国家队持仓复权口径补齐 · 第三阶段）

### 已完成

- `shared/klineadjust`：新增 `ShareMultiplier(fromDate,toDate,events)`（区间送转/配股股数倍率）、`PriceToBasis(price,baseDate,date,events)`（任意日原始价换算到指定基准，date 早/晚于基准分别走 QFQ/InBasis）、`VolumeToBasis(volume,baseDate,date,events)`（成交量按股数倍率折算到基准股本），并补跨除权单测。
- `nationaltm` 核心计算改复权口径：
  - 新增 `nationaltm/adjust.go`：`windowVWAPInBasis` 对窗口内每日原始 VWAP（`amount/(volume*100)`）和成交量都换算到基准日再加权；无除权事件时退化为原 `SUM(amount)/(SUM(volume)*100)`，结果与改造前完全一致。
  - `CalcSingleHolder` 保留旧签名转调 `CalcSingleHolderAdjusted`：连续持有段以 `first_buy_date` 为基准，90 日买入 VWAP 按基准复权，买入/卖出股数按 `ShareMultiplier` 折算到基准股本，返回成本/股数/投入均为基准口径；`RunHistoryTrace` 读取 `adjust_factor` 后调用，写回 `nt_history_cost`。
  - `engine.RunAnalysis` / `RepairAnalysis`：读取 `NTLatestDates`（每票最新交易日）和 `adjust_factor`；30/60/90 日 VWAP 换算到报告期 `end_date` 基准；原始最新价保留写入 `curr_price` 供展示与市值计算，但盈亏率/状态/`change_analysis` 用「折算到报告期基准的现价」对比同基准的成本；`nt_history_cost` 的历史成本按 `first_buy_date -> end_date` 换算后再对比。
  - `store/nationaltm.go` + `ports.go`：新增 `AdjustEvents` / `AdjustEventsMany`、`NTMarketRowsRange`、`NTLatestDates`。
- 测试：新增 `nationaltm/adjust_test.go` 覆盖 `CalcSingleHolderAdjusted` 跨 10 转 10、`RunAnalysis`/`RepairAnalysis` 跨除权（原始现价 5.5 展示、复权盈亏 10%、修复 `profit_rate_opt=0.1579`）、`RunHistoryTrace` 从 `adjust_factor` 读取事件（cost 9.5 / shares 150 / invest 1425）。
- 文档：`decisions.md`（D-033）、`known-issues.md`（K-050、新增 K-051）、`feature-matrix.md`、`data-lineage.md`。

### 已知边界（复杂规则，只记录不实现）

- 东财股东披露股数变化不剥离送转/配股导致的被动增减：`diff>0` 仍按「买入」、`diff<0` 仍按「卖出」处理；送转后披露股数增加会被当作买入，按 `ShareMultiplier` 折算为基准股本，因此基准股数不完全等于实际披露股数，`total_shares`/`total_invest` 为基准口径。
- 未处理配股是否参与、现金红利税、股东报告期与实际除权日之间的精确对应/买入时点拆分。
- 历史 `nt_history_cost` 旧数据不会自动回溯；需重新执行 `RunHistoryTrace(full)`（UI 历史追溯全量模式）才会按新口径重算。旧 `nt_positions_analysis` 需重跑 `RunAnalysis` 或修复分析后刷新。
- `nt_positions_analysis` 的 `curr_price` 仍为原始最新价（展示/市值不变）；`profit_rate`/成本区间为复权口径，两者跨除权日不可直接相减核对。

### 验证

- `gofmt -l internal` 无输出；`go vet ./...`、`go build ./...`、`go test ./...` 全部通过（含新增跨除权测试）。
- 前端 `npm run build` 通过。

## 2026-12-28（复权口径全量审计：收益/回测/策略/跟踪统一 · 第二阶段）

### 已完成

- `shared/klineadjust`：新增 `InBasis(price, baseDate, date, events)`（把 date 原始价换算回 baseDate 原始价轴，局部后复权）与逆变换 `FromBasis`；`AdjustRows` 同步调整 `vwap`。
- 收益与回测：
  - `strategy/pickperf_run.go`：买卖价按买入日基准换算，`open_2/close_2/r_oo/r_oc/r_co/r_cc/n_*` 全部复权口径；封死涨停判断仍用原始 `pre_close`；新增跨除权单测（10 转 10 后 `r_cc≈2.83%`）。
  - `backtest/service.go`：T+1 竞价缺口用除权参考昨收，T+2 卖出价用 `InBasis` 回到买入日基准；T 日昨收优先读原始日线收盘（`sig.Price` 来自策略复权序列，不能直接当原始价），仅缺失时回退信号价；新增跨除权单测（T+1 除权，gap=5%，pnl≈2.86%）与 `rawSignalClose` 回归测试。
  - `auction/validation.go`：T+1 跌停判断用 `ReferenceClose`，退出收益率与 MFE/MAE 日线用 `InBasis`；新增跨除权单测（000001 10 转 10 后平均净收益≈2.528%）。
- 策略与指标：
  - 新增 `strategy/adjusted_store.go`：为所有策略提供以查询末日为基准的前复权日线，并注入 `day_pct`（原始收盘相对除权参考昨收）与复权 `vwap`；5 个策略逻辑文件改用 `dayPctOf`（`mabreak/moneyflow/limitup_pullback/zhaban/trendresonance`），避免把除权缺口当成涨停/放量。
  - `store/watchlist.go` `KlineRecentMAPct`：按最新日期为基准前复权后计算均线与区间涨幅；新增跨除权单测。
  - `modules/xuanxue`：`Predict` 昨收用除权参考昨收，`techMetrics`/`Settlement`/`kline5d` 使用前复权序列；新增 `kline5d` 跨除权单测（5 日涨幅应为 +9.0% 而非 -45.5%）。
- 涨停跟踪：
  - 新增 `track/adjust.go`（`rowsToBaseForward` / `rowsToBaseBackward` / `fromBasisAny`）；建池前历史日线 QFQ 到 `zt_date`，后续日线 `InBasis` 回基准。
  - `RefreshOne`/`RefreshEntered` 按 `basis_date` 计算均线、支撑、回撤、止损/止盈/移动止盈；`Confirm` 把涨停日基准的 `entry_price/entry_stop` 换算到入场最新日原始价并同步写顶层字段；`Exit` 把退出价换算回 `basis_date` 基准。
  - 新增 `RefreshEntered` 跨除权（不触发假止损，peak 正确）与 `Confirm/Exit` 跨除权专项单测。
- 文档：`decisions.md`（D-033）、`known-issues.md`（K-050）、`feature-matrix.md`、`data-lineage.md`；新增 `docs/architecture/corporate-action-ledger.md`（组合/模拟交易账本调研存档，**暂不实施**）。

### 已知边界

- 组合 `portfolio` 与模拟交易 `game` 经用户确认（2026-12-28）**维持原样**：直接记录，暂不考虑送转调整持股数、配股扣款、现金分红入账这些因素，不做代码改动，也不作为待办。
- 历史已写入的 `picked` 表现与 `track_daily` 行不自动回溯重算；旧 `track_pool` 无 `basis_date` 的记录继续走原始价逻辑（不做历史迁移）。
- `xuanxue` 的成交量比等量能指标未做送转股本体量调整。

### 验证

```
go test ./internal/shared/klineadjust       通过
go test ./internal/modules/strategy         通过
go test ./internal/modules/backtest         通过
go test ./internal/modules/auction          通过
go test ./internal/modules/watchlist        通过
go test ./internal/modules/xuanxue          通过
go test ./internal/modules/track            通过
```

## 2026-12-28（复权因子体系：原始日线 + GBBQ 因子 + 前复权自绘 K 线）

### 已完成

- 新增迁移 `0004_adjust_factor.sql`（SQLite/MySQL/PostgreSQL 三方言）：
  - `adjust_factor(code,date,fenhong,peigujia,songzhuangu,peigu,qfq_mul,qfq_add,source,updated_at)`
    按除权除息日保存通达信 GBBQ XRXD 事件；`daily_kline` 保持不复权原始价不动；
  - `adjust_factor_sync` 记录 `code='*'` 全市场同步与单只按需同步时间，避免重复抓取；
  - 迁移后新库 55 张表。
- 新增 `shared/klineadjust`：按「每 10 股」口径的仿射复权（现金分红/送转/配股精确），
  提供 `qfq`、`hfq`、`none` 以及 `pre_close`（除权参考昨收）计算；单测覆盖送转、分红、配股、多事件复合。
- 数据源与同步：
  - `tdx.Provider.AllAdjustEvents` 每日 HTTPS 下载一次 `gbbq.zip`（约 6MB、6.9 万条 XRXD），
    `AdjustEvents(code)` 通过 `GetGbbq` 单只兜底；
  - `klinefill.FactorSyncer`：`SyncAll` 原子全量替换；`EnsureCode` 按 24h TTL 单只兜底；
  - 日更重活组新增 `adjust_factors` 步骤（全市场日线更新之后执行）；
  - `klinefill.Ensurer` 在补线写入或命中缓存时顺带确保因子最新（失败仅告警不阻断 K 线）。
- `GET /api/stock/:code/kline` 新增 `adjust=qfq|hfq|none`（缺省 `qfq`）：
  - 返回 `kline` 复权序列 + `raw_kline` 原始序列（带 `pre_close` 除权参考昨收）、`adjust`、`factor_count`；
  - 非法 `adjust` 返回 422；涨停判断仍用原始价，不拿复权价硬比。
- `KlineModal.vue` 展示默认前复权，涨停标注改读 `raw_kline` + `pre_close`，标注价跟随复权价格轴；
  区间统计使用复权序列；`api.kline` 默认 `adjust=qfq` 并补充类型。
- 问财策略订阅「选出后至今表现」：入选价按区间除权事件折算到最新基准后计算收益，
  避免除权日造成假亏损（例如 603596 除权后应约 +2.3%，不是 -28%）。
- 文档：`migrations/README.md`、`decisions.md`（D-032）、`known-issues.md`（K-049）、`feature-matrix.md`。

### 验证

```
gofmt -l internal                      无输出
go build ./...                       通过
go test ./internal/...               全部通过
go vet ./...                         通过
cd web && npm run build              vue-tsc + vite build 通过
真实 GBBQ 同步（临时库）              69,803 条事件；603596 qfq 27.11→19.0915、hfq 19.53→59.5689
```

未完成/说明：MySQL/PostgreSQL 真实库迁移仍依赖 CI `db-matrix`；本地无 PG/MySQL 实例未实跑。

## 2026-12-28（后端整体扫描修复：日历语义、交易并发、小游戏双盲与问财串行化）

### 已完成

- 交易日历：`store.IsTradingDay` 按年度覆盖区间判定——精确行优先，区间内缺行返回休市，区间外/整年无数据返回未知；`NextOpenDays`/`NextOpenDaysMap` 改为直接查询开市日；日历抓取后复查年份覆盖；问财跨年无日历按“不跳过”处理。
- 组合：新增 `store.PortfolioTradeRequest` 与单事务 `ExecutePortfolioTrade`；service 按组合加锁，`Trade`/`Refresh`/`RefreshAll`/`snapshot`/`Rename`/`Delete` 串行；公司行动 claim 冲突重读重算最多 3 次；卖出支持一次性零股清仓。
- 小游戏：`Action` 按 session 串行；双盲脱敏 `session.code/name`；提前结束按可见最后一根 bar 结算并持久化持仓/现金/成本；已完成局使用已保存指标。
- 问财：手动/定时运行按订阅串行，锁内复查当日运行记录与重试规则。
- 其他：auth 用户更新/删除加锁保护最后超级管理员；watchlist/nationaltm 补 `rows.Err()`；dataadmin 日线任务记录股票列表读取失败；`dialect.go` 注释同步三方言。
- 测试：新增组合事务回滚/并发买入/送转派息/零股卖出、小游戏提前结算与并发 Action、问财跨年无日历与并发手动运行、日历缺行与下一交易日测试；修正部分旧夹具以提供完整年度日历覆盖。

### 验证

- `go vet ./...`、`go build ./...` 通过。
- `go test ./... -count=1` 通过。
- `go test -race ./internal/store ./internal/transport/http/handlers/calendar ./internal/transport/http/handlers/wencai ./internal/jobs ./internal/modules/wencai ./internal/modules/portfolio ./internal/modules/game ./internal/modules/auth ./internal/modules/dataadmin ./internal/modules/xuanxue ./internal/platform/database -count=1` 通过。

### 边界

- 并发保护为单实例进程内锁，与 K-013 单实例部署一致；多副本需数据库锁/分布式锁。
- 交易日历数据未覆盖的日期返回未知并沿用调用方降级逻辑，不臆造休市结论。
- 文档已同步 K-067 / D-045。

## 2026-12-28（集合竞价历史验证：收盘后预计算持久化与异步刷新）

### 已完成

- 后端服务：新增 `ValidationResult.generated_at/max_dates`；`Service.ComputeAndSaveValidation` 写入 meta（`auction:validation:v1:<max_dates>`）；`Service.ValidationCached` 只读缓存，未生成返回 `ErrValidationNotReady`。
- 定时任务：新增 `jobs.AuctionValidationJob`（交易日 17:35 后，成功幂等、失败 15 分钟冷却最多 3 次），在 `wireJobs` 注册，预计算默认 120 日。
- HTTP：`GET /api/auction/validation` 只读持久化结果；新增 `POST /api/auction/validation/refresh`（`data:write`，返回 task_id，同参数运行中复用）与 `GET /api/auction/validation/task/:tid`（data:read）；`force` 查询参数移除。
- 性能：验证循环不再逐日重复查询 `CallAuctionDates` / `CallAuctionRowsForDates`，改为一次预取验证日 + 各日前 5 个快照日，并通过 `assembleItemsWithHistory` 复用；逐日检查 context 取消。
- 前端：`AuctionValidationModal` 只读缓存；重新计算提交异步任务并每 2 秒轮询，完成自动加载；显示生成时间；无 `data:write` 权限隐藏按钮；组件卸载时停止轮询。
- 契约/文档：OpenAPI 重新生成；路由权限矩阵、OpenAPI 契约测试更新；新增 K-068、D-046。

### 验证

- `go test ./internal/modules/auction ./internal/jobs ./internal/transport/http/handlers/auction ./internal/bootstrap -count=1` 通过。
- `go test ./... -count=1` 通过。
- `npm run build` 通过。

### 边界

- 首次部署后需等到下一个交易日 17:35 自动预计算，或由具备 `data:write` 的用户点击“重新计算”；未生成时接口返回 404 可读提示。
- 任务状态为 queued/running/done/error，不提供百分比进度；完整日志记录在调度任务/任务池中。

## 2026-12-28（集合竞价快照精简字段与缓存瘦身）

### 已完成

- 新增 `backend/internal/modules/auction/snapshot_fields.go`：50 字段白名单（截图 17 列及前端本地筛选、表头排序、悬停说明、AQS 候选标记依赖字段）；`buildSnapshot` 在 `assembleItems` 之后裁剪，历史验证仍使用完整字段计算。
- 缓存：`auction:day:v2:<date>` 与 `auction:snap:v2:<date>:<sort>:<dir>:<limit>` 均保存精简条目；v2 key 直接旁路旧版完整字段缓存；60 秒响应缓存提前到当日快照读取之前，显式 `date` 时不再查询 `CallAuctionDates`；采集成功同时失效当日 day 与 snap 缓存。
- 排序：`sortKeys` 收敛为白名单子集（移除 `amount_ffmv_pct/volume_ratio`，补充 `ret_3d/ret_10d/volatility_20d`），单测校验排序键均存在于白名单。
- 前端：`web/src/api/index.ts` 的 `AuctionItem` 收窄为同一白名单；`Auction.vue` 本地筛选/排序逻辑保持不变。
- 测试：`snapshot_fields_test.go` 覆盖排序键白名单约束、day/snap 缓存与响应均无未精简字段、采集后响应缓存失效；`service_test.go` 更新快照断言。
- 文档：新增 D-047、K-069，更新本节进度。

### 验证

- `go test ./internal/modules/auction -count=1` 通过。
- `go vet ./...`、`go build ./...`、`go test ./... -count=1` 通过。
- `web npm run build`、`web npm run test`（35 项）通过。

### 边界

- 需部署后实测线上响应体积与 TTFB；`limit=300` 仍仅作为前端渲染条数上限，请求固定 `FULL_LIMIT=6000` 以保持本地筛选/排序。
- 已随 2026-12-28 发布提交并入 v1.0.0。


## 2026-12-29（线上日更超时/历史验证内存压力与自选/代理池修复）

### 已完成

- 集合竞价历史验证：只处理最近 30 个自然日（以最新验证快照日为基准，含当日）在 `limit_up_pool` 有涨停记录的股票（`store.LimitUpCodes`，继续排除北交所等）；其余股票不加载、不处理。快照改为按验证日逐日读取，仅保留验证股票池与当前验证窗口及前 5 个快照日的行；日 K、复权事件、行业映射也只按过滤后的股票池加载。补过滤与 30 天边界测试。
- 定时任务重试元数据：日更与历史验证在 `run(ctx)` 超时/取消后，attempts/retry/完成标记改用独立的 3 秒 context 写入，修复元数据丢失导致的无限重试；保留 15 分钟冷却、最多 3 次、次日恢复。补 context 超时测试。
- 日更日 K：`RefreshIncremental` 默认 8 个 worker 并发拉取、串行写库；TDX 日 K 使用 `WithContext` 响应取消/超时；失败达到 20 只且占比 ≥10% 返回错误，避免全市场失败被吞成成功；日更步骤日志增加 `duration_ms`。补并发与失败阈值测试。
- 自选行情：`Quote` 改用 JSON 缓存路径并按 `map[string]Quote` 反序列化，修复 Redis 命中返回空行情；`Watchlist.vue` 仅在「自选观察」页签且交易时段轮询，切换页签/午休/收盘自动停止。
- 代理池：刷新/复用节点时清理不在新列表的代理客户端并关闭空闲连接；移除已 404 的默认 ProxyClean 源（默认禁用自动拉取，仅复用 Redis/内存节点，可通过 `Options.SourceURL` 配置）。
- 文档：`known-issues.md` 新增 K-070~K-074；`architecture/marketdata-capabilities.md` 更新代理源说明。

### 验证

- `gofmt -l .` 无输出；`go vet ./...`、`go build ./...` 通过。
- `go test -race ./... -count=1` 全部通过。
- `cd web && npm test`（35 项）与 `npm run build`（vue-tsc + vite build）通过。

### 边界

- 历史验证默认结果只在有涨停股票池时才有数据；`SnapshotsTotal` 为过滤后的快照行数。
- 日更失败阈值容忍少量停牌/退市代码失败；达到阈值才让日更步骤失败以便重试。
- 生产环境是否 OOM 尚未通过服务器 `docker inspect OOMKilled` / `dmesg` 验证；本次为代码侧内存与超时风险修复。
- 已提交 `a544c99`；未部署。


## 2026-12-29（前端全站轮询治理：按数据类型与交易日历门控）

### 已完成

- 新增共享交易日会话 `web/src/composables/useCnTradingSession.ts`：复用 `/api/trading-day`，按东八区自然日缓存、次日刷新、失败 5 分钟重试并 fail-closed；App 顶栏、所有页面与 `localAlerts` 共用同一状态，移除 App 重复请求/本地时区判断逻辑。
- 新增纯时间工具 `web/src/utils/marketSession.ts`：A 股交易时段（9:15-11:30、13:00-15:00，左闭右开）、午休、盘后 18:00-23:00 窗口、竞价 9:25-9:31 窗口、夜间 23:00-07:00、纽约交易日 9:30-16:00（自动 EST/EDT）。
- 增强 `usePoll`：新增 `when` 门控、`wakeInterval`、响应式条件 `watch` 立即启停；门控关闭时只做本地唤醒检查不发请求，保留隐藏暂停/恢复补拉、在途防重入、卸载清理。
- 页面策略：
  - 自选 5s/复盘指数 10s/资金流实时 10s/成交额排行 60s/创业板指 300s/盘面异动 5s：仅交易日交易时段轮询，午休、收盘、节假日停止；首屏仍加载一次最后快照。
  - 可转债放量池/曾涨停池：首屏加载 + 手动刷新；仅交易日 18:00-23:00 每 5 分钟低频检查；现价 5s 仅交易时段。
  - 市场情绪日序列：交易日白天 30 分钟，夜间及非交易日停止。
  - 电报：盘中 15s、其他白天 120s、23:00-07:00 停止；昨日涨停：白天 5 分钟、夜间 30 分钟；热榜：盘中 5 分钟、其他白天 30 分钟、夜间停止。
  - 盘面动态/复盘/资金流状态标签与语音触发改用共享交易日会话，避免节假日显示“交易中”。
  - 美股：纽约交易日 9:30-16:00 每 15s，非美股时段停止，首屏加载一次；加密保持 24h 15s。
  - 集合竞价：由手写 `setInterval` 改为 `usePoll` + 交易日 9:25-9:31 窗口。
  - 任务进度（`DataManage`、`AuctionValidationModal`、`useTaskPoll` 调用方）审计确认：仅 queued/running 轮询，终态/错误/卸载停止，不套交易时段。
- 文档：新增详细设计记录 `docs/architecture/frontend-polling.md`；更新 D-048、K-075、功能矩阵与本节。

### 验证

- `cd web && npm test`：6 个测试文件、50 项通过（新增 `marketSession.test.ts` 10 项、`usePoll.test.ts` 5 项）。
- `cd web && npm run build`（`vue-tsc -b && vite build`）通过。
- 本轮未修改后端业务代码；上一轮后端修复与验证结果保持有效。

### 边界

- 未接入美股交易所节假日历：美股页面在纽约工作日时段遇美国法定节假日仍会轮询；其余 A 股页面使用交易日历。
- 后端 `/api/trading-day` 对未收录年份按工作日近似（既有行为）。
- 真实浏览器跨 9:15/11:30/13:00/15:00/18:00/23:00 长时间挂机验收尚未执行。
- 已提交 `6b4595a`（`v1.0.5`）；未部署。


## 2026-12-30（K-027 修订：国家队基本面补齐 PE(TTM)/PB）

### 已完成

- 复核腾讯 `qt.gtimg.cn` 快照字段：字段 39 为 PE(TTM)，字段 46 为 PB；此前 K-027“腾讯快照不提供 PE/PB”的判断不准确，仅 ROE 等财务指标不在实时快照中。
- `marketdata/tencent.Snapshot` 增加 `PE`/`PB`，`Snapshots` 解析字段 39/46，缺失或非法值保持 nil。
- `bootstrap/wire_modules.go` 的 `ntQuotes` 将 `snap.PE`/`snap.PB` 传入 `nationaltm.SpotQuote`。
- `nationaltm.syncFundamentals` 写入 `pe_ttm`/`pb`；不再把 PE(TTM) 同时写入 `pe_dyn`，避免字段语义失真。
- 补测试：腾讯快照 PE/PB 解析、缺失为 nil；`SyncAll` 将 PE/PB 落库可查询。
- 文档：更新 `known-issues.md` K-027（部分解决）、D-049、`data-lineage.md`、`marketdata-capabilities.md`。

### 验证

- `gofmt -l` 无输出；`go test ./internal/platform/marketdata/tencent ./internal/modules/nationaltm` 通过。

### 边界

- ROE、股息率、营收增长、净利增长、毛利率、净利率仍需接入财务指标源；腾讯实时快照不提供。
- `pe_dyn` 暂为空，等待动态 PE 数据源。
- 随 `v1.0.6` 提交发布；未部署。

## 2027-01-01（K-076 修订：Python 共库问财表结构兼容）

### 已完成

- 复现并定位启动报错：Python 最新单租户结构已移除 `wencai_favorite` / `wencai_subscription` 的 `user_id`，但 Go 的 `schema_migrations` 缺少 `0003`，重新执行建索引语句时报 `no such column: user_id`。
- `database.MigrateDialect` 新增 `adoptExistingSchema`：问财四表已存在且主表含 `question_hash` 时登记 `0003`；两主表均无 `user_id` 时登记 `0007`；`nt_history_cost` 已存在 `basis_date` 时只补 `calc_version`。
- `Dialect` 增加 `ColumnExistsQuery`，覆盖 SQLite / MySQL / PostgreSQL。
- 新增回归测试：`TestMigrateSharedPythonSchema`、`TestWencaiLegacySchemaAdoptedThenUpgraded`，覆盖 Python 最新全局结构、旧 `user_id` 结构自动升级、`nt_history_cost` 部分列补齐。
- 文档：更新 `backend/migrations/README.md`、`known-issues.md` K-076。

### 验证

- `go test ./...` 通过。
- `go vet ./...`、`go build ./...` 通过。
