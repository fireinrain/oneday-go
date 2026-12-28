# oneday-go 后端与前端全局审查报告



* 日期：2026-12-28

* 范围：`backend/`（Go / Echo v5，约 5.4 万行非测试代码、93 个包）与 `web/`（Vue 3 / TypeScript，约 2.96 万行、24 个页面）

* 方式：静态代码审查 + 路由 / 权限核对 + 依赖与构建产物检查 + `go test -cover` + `go vet` + `npm run build`；未修改业务代码

* 说明：工作区包含此前复权、组合账本、国家队 K-051 等未提交改动，本报告以当前工作区代码为准

> **修复进展同步（2026-12-28 收尾）**：下文是审查当时的原始记录，保留作为证据、不回改；当前处置状态以下表为准，
> 详细决策与验证见 [decisions.md](../migration/decisions.md)（D-037~D-044）、[known-issues.md](../migration/known-issues.md)（K-054~K-066）与 [status.md](../migration/status.md)。
>
> | 审查项 | 当前状态 | 说明 |
> |---|---|---|
> | P0-1 第三方代理 / iframe sandbox / localStorage 令牌 | 已修复 | K-055：热度代理停用（410）、iframe 加 sandbox、Cookie 会话 + CSRF |
> | P0-2 自选/日记路由权限 | 已修复 | K-054：整组路由挂 `watchlist:write` / `diary:write` 并补权限矩阵测试 |
> | P0-3 限流 IP 伪造 | 已修复 | 登录限流按受信代理链解析真实 IP；Nginx 改为覆盖 `X-Forwarded-For` |
> | P0-4 默认管理员密码 | 已处理（仅告警） | K-056：按用户要求只做启动 WARN，不阻断启动 |
> | P1-1 前端 401 / 超时 / 403 | 已修复 | K-057：30s 默认超时、65s 长接口、全局 401 跳转、403 明确提示 |
> | P1-2 错误响应泄露内部细节 | 已修复 | K-058：`apperr` 统一稳定文案 + `request_id`，各模块去除 `err.Error()` |
> | P1-3 数据隔离与权限边界 | 已修复 | K-059/K-060：问财收藏/订阅全局共享；角色/权限分层与按钮隐藏 |
> | P1-4 静态资源缓存 / 404 / Go gzip / 大包告警 | 已修复（不含 ECharts 拆分） | K-061：ETag/304/immutable/no-cache、缺失资源 404、Go gzip、移除 2000 阈值；按用户要求不做 ECharts 异步加载/vendor 拆分 |
> | P1-5 轮询 / 监听 / 定时器泄漏 | 已修复 | K-062：任务轮询 `pollTask`+abort，全局监听成对清理，防抖定时器与在途回调守卫 |
> | P1-6 关键 store 集成、路由权限、并发边界、覆盖率门禁 | 已修复（仅后端） | K-063：auth/wencai/watchlist/diary/portfolio/nationaltm 跨方言集成、写路由权限矩阵、race 与覆盖率阈值；前端 P1-6 按用户要求不处理 |
> | P1-7 安全响应头 / pprof 暴露面 | 不处理 | 按用户要求保持原样（登记为边界） |
> | P1-8 报告 Markdown 无消毒 | 已修复 | K-064：`reportMarkdown.ts`（Marked 原始 HTML 转义 + DOMPurify + 外链 `noopener noreferrer`）与 Vitest/jsdom 断言 |
> | P2-1 API 契约与文档漂移 | 已修复 | K-065：自动生成 `docs/api/openapi.yaml`、契约测试、权限/请求体建模；清理过时 README/状态文档 |
> | P2-2 动态类型与巨型文件 | 不处理 | 按用户要求保持原样 |
> | P2-3 / P2-4 / P2-5 | 不处理 | 按用户要求保持原样；P2-4 的单实例约束已在 `deployment.md`/K-013 中如实记录，不新增实现 |
> | P2-6 弹窗键盘/焦点、`aria-label`、API 错误提示 | 已修复 | K-066 / D-044：`useDialog` 弹窗栈与焦点圈定、全弹窗接入、`describeApiError` 前端兜底；HotRank 第三方外链按用户要求不改 HTTPS/代理 |


## 一、总体结论

整体架构基础是好的：`internal/bootstrap` 作为唯一装配入口、模块端口化、Echo v5 分层、静态依赖守卫 `archtest`、三方言迁移与集成测试、请求 Context 传递、缓存 singleflight、任务池上限与优雅关闭都已具备，`go vet ./...`、`go test ./...`、`npm run build` 均通过。

但当前仍有 **4 个应优先处理的安全问题**，且前端工程质量门禁明显弱于后端：



| 级别 | 问题                                                                  | 影响                                       |
| -- | ------------------------------------------------------------------- | ---------------------------------------- |
| P0 | 全网热度列表通过本站同源代理加载第三方 JS，iframe 未设 sandbox，登录令牌存 localStorage         | 第三方页面脚本可读取本站令牌并以当前用户身份调用全部 API，属于账号接管级风险 |
| P0 | 自选观察、复盘日记路由只要求登录，未校验 `watchlist:write` / `diary:write`              | 只读账号绕过前端限制后可直接写入、导入甚至清空数据                |
| P0 | 登录失败限流使用客户端可伪造的 `X-Forwarded-For`，Nginx 又采用追加写法                     | 攻击者每次更换伪造 IP 即可绕过登录暴力破解限流                |
| P0 | 默认管理员密码 `admin123` 可被直接用于新部署，启动时无告警或拒绝                              | 全新部署若未改配置，直接暴露超级管理员账号                    |
| P1 | 前端无自动化测试、无 lint；后端 store 覆盖率仅 12.5%，PostgreSQL/MySQL 矩阵未覆盖 store 查询 | 回归风险集中在数据层和交互层，CI 无法兜底                   |
| P1 | 401 无全局处理、全局 5 分钟超时、静态资源无缓存策略、部分页面定时器不清理                            | 会话过期体验差，静态资源重复下载，离页后仍轮询                  |
| P1 | 多处 502 直接拼接 `err.Error()` 返回前端；多账号业务数据隔离不一致                         | 泄露上游 / 内部错误细节；管理员之间可互相修改共享数据             |

## 二、P0：立即处理的安全问题

### P0-1 同源第三方代理 + 无 sandbox iframe + localStorage 令牌

**证据**



* 后端公开代理：`backend/internal/transport/http/handlers/hotrank/heatlist_proxy.go:40-47` 注册 `GET /heat-list` 与 `ANY /heat-proxy/*`；`:161-165` 允许 `/companys/`、`/js/` 等路径；`:141-143`、`:178-185` 会把 HTML/CSS/JS 中的 `/companys/`、`/js/` 改写到本站代理前缀；`router.go:100-102` 将该代理放入免登录白名单。

* 实测目标页面包含多个外部脚本（`theme-controller.js`、`anti-theft.js`、`jquery.min.js`、`crypto-js.min.js` 等），经过重写后全部由本站同源提供。

* 前端 iframe 未设置 `sandbox`：`web/src/views/HotRank.vue:520-526`。

* 登录令牌及角色权限长期保存在 localStorage：`web/src/api/index.ts:6-9`、`web/src/auth.ts:12-18`；请求拦截器自动从 localStorage 取 token 加 `Authorization`。

**风险**

同源 iframe 中的第三方脚本可以访问 `window.parent`、`parent.localStorage`，读取 `ffs-token`，再以当前登录用户身份调用任意 API。即使只把它当作展示页，页面里的 JS 也天然运行在应用同源权限下。另一方面，该代理完全公开且可读 12 MiB 响应、可 POST，存在被当作免费带宽 / CPU 代理的风险。

**建议**



1. 立即给 iframe 加 `sandbox`，且**不要**加 `allow-same-origin`；按页面实际需求最小化 `allow-scripts`、`allow-forms`、`allow-popups`，并逐项验证主题切换、数据接口是否仍工作。

2. 更彻底的方案：代理端只返回白名单 JSON 数据，由本站自绘页面；不要代理第三方 HTML/JS/CSS 到应用同源下。若必须保留整页，放在独立域名 / 独立源，不与主站共享 Cookie/localStorage。

3. 给该代理加登录态或短期签名 URL + 限流；至少限制响应大小、QPS 和缓存。

4. 中长期把令牌迁移到 `HttpOnly + Secure + SameSite` Cookie，并配套 CSRF 防护（当前 Bearer Header 方式可降低 CSRF，但无法防 XSS 窃取 localStorage）。

5. 配置 CSP，至少禁止未经允许的内联脚本与第三方源。

### P0-2 自选观察、复盘日记缺少后端权限校验

**证据**



* 权限点已定义：`backend/internal/modules/auth/model.go:16-25`；`viewer` 仅有 `data:read`、`reports:read`（`:55-58`）。

* 前端按权限隐藏入口：`web/src/auth.ts:37-47` 要求 `/watchlist` 具有 `watchlist:write`、`/diary` 具有 `diary:write`。

* 但自选观察路由直接注册到全局 `/api` 组，只受全局 `RequireUser` 保护：`backend/internal/transport/http/handlers/watchlist/routes.go:9-23`，装配处 `backend/internal/bootstrap/wire_modules.go:374-378` 未传任何权限中间件。

* 复盘日记同样如此：`handlers/diary/routes.go:9-19`，装配处 `wire_modules.go:127-144` 未传 `diary:write`。

**风险**

任何已登录账号（包括只读观察员）只要直接调用接口，就可以新增 / 修改 / 删除自选、导入自选、删除或清空复盘日记。前端隐藏按钮不构成权限控制。

**建议**



* 为两组路由挂载 `RequirePermission(in.auth, auth.PermWatchlist)` 与 `RequirePermission(in.auth, auth.PermDiary)`；若将来要把 “只读查看” 与 “写入” 拆开，再细化到方法级别。

* 给每个受保护路由组补 401/403 测试，至少覆盖 `viewer`、`admin`、`super_admin` 三种角色。

* 当前 `handlers/watchlist`、`handlers/diary` 单测覆盖率均为 0%，本次权限修复应同步补路由级测试。

### P0-3 登录限流可被 `X-Forwarded-For` 伪造绕过

**证据**



* `backend/internal/transport/http/handlers/auth/handler.go:42-56` 的 `ClientIP` 直接取 `X-Forwarded-For` 第一段，其次 `X-Real-IP`，不校验来源是否为可信代理。

* `deploy/nginx.conf:57` 使用 `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`，会保留客户端自带的 XFF 并追加真实地址；Go 取第一段，正好是攻击者可控值。

* 登录限流以 `(IP, 账号)` 与 `IP` 两个维度计数：`modules/auth/login_guard.go`。

**风险**

攻击者每次请求换一个伪造 XFF 第一段，就会命中新的 `(IP, 账号)` 桶，5 次失败限制失效；若服务直接暴露 8080 同样可伪造。

**建议**



* 受信任 Nginx 部署下改为 `proxy_set_header X-Forwarded-For $remote_addr;`（或让后端直接使用 `RemoteAddr`），不要信任客户端传入值。

* Go 侧只对配置的可信代理列表解析转发头，并取最右侧可信跳数，而不是无条件取第一段。

* 增加测试：带伪造 `X-Forwarded-For` 的连续失败仍应触发 429。

* 如未来多实例部署，登录失败计数需迁移到共享缓存。

### P0-4 默认管理员密码无强制保护

**证据**



* 默认值：`backend/internal/config/config.go:174-177`、`backend/configs/config.toml:24-27`、`backend/internal/modules/auth/service.go:35-36`，均为 `admin@admin.com / admin123`。

* `auth.Service.Init` 在首次无用户时直接创建超级管理员：`backend/internal/modules/auth/service.go:124-149`，没有检测是否仍为默认密码，也没有启动告警。

* 仓库配置默认 `allow_legacy_token = false` 是正确的，但默认账号密码本身仍是高风险入口。

**建议**



* 生产模式检测到默认密码时直接拒绝启动（仅在显式 `APP_ENV=dev` 时允许并打印醒目告警）。

* 通过环境变量 / Secret 注入管理员初始密码，README 和部署脚本同步说明；首次登录可要求强制改密。

* 检查现有部署是否仍在使用默认密码，必要时轮换并清空现有会话。

## 三、P1：近期应处理的问题

### P1-1 前端 401 会话失效没有全局处理，且默认请求超时过长

**证据**



* `web/src/api/index.ts:3-27` 响应拦截器只解包 envelope 和构造错误，没有监听 401 清空登录态或跳转登录页。

* 全局 `timeout: 300000`（5 分钟），普通接口失败时用户会长时间等待；后端 `write_timeout_sec = 60`（`backend/configs/config.toml:8`），前后端超时不一致。

* 页面权限与角色来自 localStorage 缓存（`auth.ts:12-18`），token 过期后前端仍显示管理员界面，直到手动刷新或调用 `verify`。

**建议**



* 拦截 401：清空 token / 权限缓存、跳转 `/login?next=...`；对登录请求本身跳过，避免循环。

* 按请求类型设置超时：普通查询 15–30 秒，导出 / 备份等长任务单独设置；长任务优先走任务轮询而不是拉长单次 HTTP 超时。

* 统一由 `auth.verify()` 处理角色变化，路由守卫在权限不足时给出明确提示。

### P1-2 多个 502 响应直接泄露上游 / 内部错误文本

**证据（示例）**



* `backend/internal/modules/indices/service.go:122`：`"指数日K暂不可用："+err.Error()`

* `backend/internal/modules/hotrank/service.go:117`：`"分时拉取失败: "+err.Error()`

* `backend/internal/modules/sentiment/service.go:50,53`：缓存降级和 502 均拼接 `err.Error()`

* `backend/internal/modules/nationaltm/engine.go:324`：`RepairAnalysis` 失败时把 `err.Error()` 放进返回 JSON

* `backend/internal/modules/dataadmin/backup.go:248` 等处把文件系统错误原文写入任务状态

这与 `docs/api/response-standard.md` 中 “不返回第三方原始错误 / 内部细节” 的约定不一致，可能暴露上游 URL、状态码、文件路径或数据库错误；前端拦截器又会把这些 message 直接展示给用户。

**建议**



* 对外统一返回稳定文案 + request ID，原始错误只写服务端日志；任务状态接口也遵循同一规则。

* 抽一个 `apperr.Upstream("行情数据源暂不可用", err)` 之类的助手，避免各模块重复拼接。

* 为错误处理补契约测试，断言响应体不含上游 URL / 文件路径 / DSN。

### P1-3 多账号数据隔离不一致

**证据**



* 迁移中带 `user_id` 的业务表只有 `wencai_favorite` / `wencai_subscription`（`backend/migrations/0003_wencai_subscriptions.sql:6,18`），其余表只有 `auth_session` 带 `user_id`，自选观察、复盘日记、组合模拟、游戏等均为全局共享表。

* 问财收藏 / 订阅已经按当前用户过滤，但 `viewer` 被上述 P0-2 的权限缺口影响则可写共享日记 / 自选。

**判断**

这既可能是 “团队共享工作台” 的有意设计，也可能是多账号功能上线后的遗漏，需要产品层面确认，不能直接按 bug 改表。

**建议**



* 明确数据归属：个人数据（日记、自选、组合、游戏）按 `user_id` 隔离；共享数据（行情、复盘、报告）保持全局。若确定为共享，写入 README 和功能矩阵，避免后续误判。

* 若决定隔离：逐表加 `user_id`、迁移历史数据归属、所有查询 / 删除校验 owner；超级管理员是否可查看全部需单独定义并加审计。

* 无论是否隔离，都应先修复 P0-2 的权限中间件，防止只读账号写入。

### P1-4 静态资源无缓存策略、缺失资源回退 index.html、前端主包偏大

**证据**



* `backend/internal/transport/http/spa.go:24-36`：每个请求 `fs.ReadFile` 整个文件；任何未命中路径（包括 `/assets/xxx.js`）都回退 `index.html` 且返回 200；没有 `Cache-Control`、`ETag`、`Last-Modified`。

* 本次 `npm run build`：`index-B7ZAjAkP.js` 919.32 kB（gzip 317.12 kB）、`index-DIyzB9yW.js` 312.46 kB（gzip 142.46 kB）；`web/vite.config.ts:17` 把 `chunkSizeWarningLimit` 调到 2000，隐藏了大包告警。

* Nginx 配置了 gzip（`deploy/nginx.conf:25-37`），但 Go 单二进制直接服务时无压缩。

**影响**



* 哈希资源没有 `immutable` 缓存，重复访问 / 发版后无法可靠复用缓存；`index.html` 未设 `no-cache`，存在旧壳引用旧资源的风险。

* 缺失 chunk 返回 HTML 200，浏览器会报 MIME / 解析错误而非清晰 404，线上排障困难。

* 919 kB 的 ECharts 共享包在进入首个图表页时加载，移动网络体验较差。

**建议**



* `assets/*`：`Cache-Control: public, max-age=31536000, immutable`；`index.html`：`no-cache`；静态文件预读或使用 `http.FileServer` 提供 ETag。

* `assets/` 下未命中直接 404，只有无扩展名的前端路由才回退 `index.html`。

* 在 Nginx 或 Go 层启用 gzip/brotli；把 `chunkSizeWarningLimit` 调回合理值。

* 对 ECharts 做按需异步加载（`defineAsyncComponent` + 图表类型动态 import），或把图表库拆成独立 vendor chunk，减少首屏依赖。

### P1-5 部分页面轮询 / 监听未在卸载时清理

**证据**



* `web/src/views/NationalTm.vue:350-393` 使用 `setInterval` 轮询同步 / 修复任务，只在任务结束或报错时 `clearInterval`，页面卸载时没有清理；离开页面后仍每 2 秒请求接口，直到任务结束。

* `web/src/views/Portfolio.vue:442-451` 的 `keydown` 监听在抽屉打开时添加、关闭时移除；若抽屉打开状态下卸载组件不会移除。

* 24 个页面中 18 个没有 `onBeforeUnmount/onUnmounted`，其中多数是纯加载页，但说明生命周期清理没有统一约定。

**建议**



* 任务轮询统一使用现有 `usePoll` / `useTaskPoll` 或抽 `useJobPoll`，内置卸载清理与 AbortController；`NationalTm` 至少补 `onBeforeUnmount` 清除两个 timer。

* 全局监听用 `onMounted/onBeforeUnmount` 成对管理，或封装 composable。

### P1-6 自动化测试与 CI 门禁不足

**本次实测**



* 后端：93 个包中 33 个没有任何测试文件；`internal/store` 覆盖率 12.5%，`handlers/diary` 与 `handlers/watchlist` 为 0.0%，`handlers/auth` 27.1%，`modules/auth` 63.4%，`modules/strategy` 77.0%，`modules/nationaltm` 81.3%。`go vet ./...` 通过、`go test ./...` 通过。

* 前端：`web/package.json:6-11` 只有 `dev`/`build`/`build:only`/`preview`，没有 `lint`、`test`、`typecheck` 独立脚本；`web/src` 未见任何单测 / E2E 文件；`npm run build` 通过。

* CI：`.github/workflows/ci.yml` 前端只做 `npm run build`；`db-matrix` 只运行 `internal/platform/database` 的 PostgreSQL/MySQL 集成测试，不覆盖 `internal/store` 的方言查询；没有 `go test -race`。

**建议**



* 前端引入 ESLint + Vitest + 至少一组 Playwright 冒烟（登录、权限跳转、问财选股、自选、组合、报告、热榜 iframe 返回）；`npm run lint` / `test` 加入 CI。

* 后端把关键 `store` 查询纳入 PostgreSQL/MySQL 集成矩阵（至少 auth、wencai、watchlist、diary、portfolio、nationaltm 的读写路径）；补路由权限测试和并发边界测试。

* CI 增加 `go test -race ./...`（可分批 / 夜间），以及依赖漏洞扫描（`govulncheck`、定期 `npm audit`）。

* 覆盖率不追求全量数字，先给 `store` 与写操作路由设最低阈值。

### P1-7 安全基线缺失：安全响应头、pprof 暴露面

**证据**



* `backend/internal/transport/http/router.go:47-65` 只启用 RequestID、Recover、AccessLog、可选 CORS、BodyLimit、RequireUser；没有 SecureHeaders/CSP。

* `deploy/nginx.conf` 没有 `add_header` 安全头。

* `backend/cmd/server/main.go:17-22` 在设置 `PPROF_ADDR` 时用 `http.ListenAndServe(addr, http.DefaultServeMux)` 启动调试服务，无认证、无超时、不限于回环地址。

**建议**



* 在 Nginx 或 Echo 中间件补 `X-Content-Type-Options: nosniff`、`X-Frame-Options`/`frame-ancestors`、`Referrer-Policy`、HSTS（HTTPS 部署）、基础 CSP；若嵌入第三方 iframe，需单独评估 `frame-ancestors` 策略。

* pprof 仅绑定 `127.0.0.1:6060`，或通过带认证的运维通道访问；增加 `ReadHeaderTimeout` 等超时。

### P1-8 报告页 Markdown 渲染无消毒

**证据**



* `web/src/views/Reports.vue:19-20` 明确以 “只渲染本仓库报告” 为理由不挂 sanitizer，`marked.parse` 结果直接 `v-html`（`:470-473, 826`）。

* 报告来源既可能是本地 `stock-report/`，也可能来自 GitHub API（`backend/internal/modules/report/service.go:404-468`），GitHub 仓库一旦被写入原始 HTML / 脚本，会进入 `v-html`。

**建议**



* 不要依赖 “内容可信” 假设：使用 DOMPurify 对 `marked` 输出消毒，或配置 marked renderer 禁止原始 HTML，只允许安全标签 / 属性；同步给外链处理补 `noopener noreferrer` 的自动化断言。

## 四、P2：结构性优化与已登记技术债

### 1. API 契约与文档漂移



* AGENTS 要求 `docs/api/openapi.yaml` 作为契约来源，但当前不存在；`/api/openapi.json` 由路由动态生成（`backend/internal/transport/http/docs.go`），请求体 schema 只是泛化 `object`，响应和权限也没有逐接口描述。

* `docs/api/api-inventory.md` 仍写 “Go 端目前只实现 `/api/health` 与 `/api/ready`”，与实际 93 个包、全量模块严重不符；README 中测试包数量、部分状态文档也落后于当前代码。

* `backend/internal/config/config.go` 部分注释仍写 “其他方言当前未实现”，但 `platform/database` 已支持 sqlite/mysql/postgres；`docs/migration/status.md` 为 2026-12-24 快照。

**建议**：先建立可自动生成 / 校验的 OpenAPI 或至少契约测试；清理过时 “当前状态” 描述，历史快照保留日期前缀，避免误导。

### 2. 动态类型与巨型文件扩大维护成本



* 后端非测试代码中 `map[string]any` / `map[string]interface{}` 出现约 1567 次（`docs/audit/technical-debt.md` 第 12 条登记时约 120 处，口径为 “map 切片”，数量级已明显扩大）。

* 前端 `web/src` 中 `any` 约 282 次、`catch (...: any)` 约 135 次；`web/src/api/index.ts` 2211 行；`Watchlist.vue` 2010 行、`WencaiPick.vue` 1759 行、`Reports.vue` 1598 行。

* 这导致接口字段名变更无法在编译期发现，前端与后端只能靠人工核对。

**建议**：不要整体重写；优先为写操作和核心公开响应定义命名 DTO（auth、wencai、portfolio、nationaltm 持仓、watchlist），前端按业务域拆分 API 模块并从类型生成或共享 schema；其余动态行情列保留 map 语义。

### 3. 日更全链路串行，存在超时与重试放大风险



* `backend/internal/bootstrap/wire_daily.go` 中轻量 9 步 + 重活 11 步（共 20 步）顺序执行；全市场日 K `RefreshIncremental` 仍为逐只 300ms 间隔的串行循环（`modules/dataadmin/klinejob.go`，已知债务第 15 条）。

* 全市场约 5000 只股票仅固定间隔就约 25 分钟，叠加网络耗时和其他步骤后，与定时任务默认 1 小时超时（`backend/internal/jobs/cron.go:28` 的 `DefaultJobTimeout`）余量有限；失败会在当天触发最多 3 次整批重试，可能重复已完成步骤。

**建议**：先记录各步骤耗时与失败率；按数据依赖分层并行（先池 / 资金流 / 快照，再相关标的 K 线、全市场 K 线、复权因子、组合刷新），保持幂等与可恢复；评估上游限流后再调整并发；为日更任务输出逐步耗时指标。

### 4. 数据层与部署边界



* 当前 SQLite 连接池最大 10 连接、WAL、单写者，适合单实例 / 少量用户；应用内调度器、任务池、登录限流均为进程内状态，意味着**不支持多副本水平扩展**。这与当前单容器部署一致，但应在部署文档中明确，不要假设可直接扩容副本。

* 数据库迁移在启动时自动执行，无独立备份 / 锁步骤；多实例同时启动会有竞争风险，保持单实例或为迁移加数据库锁即可。

### 5. 审计可追溯性不足



* `AccessLog` 只记录 method/path/status/duration/request\_id/remote\_ip（`backend/internal/transport/http/middleware/accesslog.go`），没有用户 ID；写操作没有独立审计表。

* 在固定共用账号场景影响有限，一旦启用多账号，删除组合 / 日记 / 自选等操作无法定位到具体用户。建议至少在访问日志中对已认证请求补 `user_id`（不记录 token），关键写操作增加审计日志。

### 6. 前端交互与可访问性细节



* 24 个页面大量采用表格 + 自定义弹窗，需补键盘 Esc / 焦点圈定 / 按钮 aria-label 的页面级检查；目前只见 `Portfolio` 做 Esc 处理。

* `HotRank.vue:32,47-49` 的 “新窗口打开” 仍指向 `http://wzslinker.top/...`，HTTPS 部署下存在混合内容 / 被拦截风险；应改用 HTTPS 地址或本站代理。

* API 错误提示普遍直接拼接后端 message，需与 P1-2 的后端脱敏一起改，否则会把内部信息透出给最终用户。

## 五、已做得较好的部分



* 依赖方向与 Composition Root 约束明确，`backend/internal/archtest` 有静态守卫，避免 Handler / 模块反向依赖基础设施。

* 生命周期管理基础较好：HTTP 优雅关闭、后台任务随 root Context 取消、任务池有上限、singleflight 共享回源。

* 数据库迁移具备 SQLite/MySQL/PostgreSQL 三方言与集成测试，迁移文件可审计。

* 认证实现细节较好：PBKDF2-SHA256 20 万次迭代、会话只存 token 哈希、7 天过期、legacy token 默认关闭、登录失败有限流框架（问题在 IP 取值）。

* 核心业务测试较强：auth 63.4%、wencai 75.9%、strategy 77.0%、nationaltm 81.3% 覆盖率；`go vet` 干净；前端类型检查与构建通过。

* 代码中已有不少防竞态与降级设计：请求序号守卫、AbortController、缓存回退、备份流式复制、报告路径穿越防护。

## 六、建议执行顺序

### 第 1 批：安全止血（建议 0.5–1 天）



1. 修复 P0-1：iframe sandbox（无 `allow-same-origin`）+ 代理限流 / 鉴权；必要时临时关闭 “新窗口打开” 外链。

2. 修复 P0-2：为 watchlist、diary 挂权限中间件，补 403 路由测试。

3. 修复 P0-3：Nginx 改 `X-Forwarded-For $remote_addr`，后端只信可信代理，补伪造头测试。

4. 修复 P0-4：生产拒绝默认管理员密码，部署脚本 / 文档改为注入 Secret。

### 第 2 批：稳定性与体验（建议 1–2 天）



1. 401 全局拦截与分级超时；统一错误脱敏（P1-2）；`NationalTm` 定时器清理。

2. SPA 静态资源缓存、`/assets/*` 正确 404、gzip/ETag；补安全响应头；pprof 仅回环。

3. 报告 Markdown 消毒；HTTPS 外链修正。

### 第 3 批：质量门禁与契约（建议 1 周内）



1. 前端引入 lint + Vitest + Playwright 冒烟；CI 加入 `go test -race` 与 `govulncheck`。

2. 把 `store` 核心读写纳入 MySQL/PostgreSQL 矩阵；补 watchlist/diary/auth 路由权限与异常路径测试。

3. 明确多账号数据归属；若需隔离，按表迁移 `user_id` 并加 owner 校验。

4. 建立 OpenAPI / 类型契约或至少契约测试，清理过时文档状态。

### 第 4 批：性能与长期可维护性



1. ECharts 异步 / 分包与按需加载；前端 API 文件按域拆分。

2. 日更步骤耗时观测 → 幂等分层并发；`map[string]any` 热点响应逐步 DTO 化。

## 七、本次验证记录与限制

已执行：



* `cd backend && go vet ./...`：通过

* `cd backend && go test ./...`：通过

* `cd backend && go test -cover ...`：记录覆盖率（store 12.5%、auth 63.4%、wencai 75.9%、strategy 77.0%、nationaltm 81.3%、diary/watchlist handler 0%）

* `cd web && npm run build`：通过（vue-tsc + vite build），主包 919.32 kB /gzip 317.12 kB、312.46 kB /gzip 142.46 kB

* 静态检索：路由权限、公开路径、错误拼接、定时器清理、敏感存储、构建与 CI 配置

* 外部页面检查：读取目标全网热度页面 HTML，确认包含多个脚本文件

未执行 / 限制：



* 未做真实浏览器交互回归与攻击复现（本次为只读静态审查）；P0-1/P0-3 的结论来自代码路径与响应头 / 脚本事实，不涉及实际数据破坏。

* 未运行真实 PostgreSQL/MySQL 集成测试（需要 DSN 环境）；覆盖率受测试环境与条件跳过影响。

* 工作区有未提交改动，未对业务代码做任何修改，也未做 Git 提交 / 推送。