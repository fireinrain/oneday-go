# 已知问题

> 迁移过程中发现的问题与风险。解决后移到「已解决」。

## 未解决

| 编号 | 类别 | 描述 | 状态 |
|---|---|---|---|
| K-001 | 数据源 | `injoyai/tdx` 的行情服务器为公网地址，集成测试不能依赖外网；需 Fake Provider 覆盖业务测试 | 待处理 |
| K-002 | 依赖 | `glebarez/go-sqlite v1.22.0` 依赖较旧 modernc API，而模块图解析到 `modernc.org/sqlite v1.64.0`（由其他依赖提出）。当前基础测试通过，但组合未经上游验证 | 待观察 |
| K-003 | 数据库 | 当前仅实现 SQLite；原项目支持 MySQL / PostgreSQL（`STOCK_DATABASE_URL`） | 已确认继续 SQLite（D-013） |
| K-004 | 业务 | 150+ 端点、47+ 表、9 套策略的业务规则尚未逐模块与原 Python 对照 | 进行中 |
| K-006 | 前端 | Vue 前端尚未迁移（原为 TypeScript，新项目要求 JavaScript） | 待处理 |
| K-008 | 调度 | 7 组后台任务尚未迁移，多实例重复执行问题未设计 | 待处理 |
| K-009 | 缓存 | Redis 缓存层（含熔断与 single-flight）尚未迁移 | 待处理 |
| K-010 | 依赖 | 原项目依赖 thsdk 原生库（glibc），Go 端优先用 tdx 替代，需验证覆盖度 | 待处理 |
| K-011 | 缓存 | 原缓存 key 只含 kwargs，位置参数不入 key，可能串味；Go 端重建时应修复（接受一次缓存全失效） | 待处理 |
| K-012 | 安全 | 原系统 CORS 全开、`POST /api/hot-rank/capture` 无鉴权、公开日 K 补抓只认旧固定 token | 计划在 Go 版修正（D-015） |
| K-013 | 并发 | 后台任务池与 7 组调度都在进程内，多副本部署会重复执行 | 已确认单实例（D-014），多副本时再设计 |
| K-014 | 依赖 | 玄学历法依赖 `lunar-python`，Go 端已改用同作者同版本的 `6tail/lunar-go v1.4.8`，锚点与镜像内 Python 库实测一致 | 已解决 |
| K-015 | 数据 | 生产库存在 `tables.py` 未登记的表（`cls_industry_board_snapshot`），基线需以实际库核对 | 待处理 |
| K-017 | 日历 | `/api/trading-day`、`/api/trade-calendar` 在日历年缺失时只做工作日近似；原系统的 akshare 日历抓取尚未迁移 | 待处理 |
| K-018 | 复盘 | 成交额由腾讯（时间戳校验）→ 东财 → tdx 指数日线补齐；交易所官方源尚未迁移，数值可能比 Python 低约 0.1% | 部分解决 |
| K-019 | 部署 | 两个进程跨 Docker Desktop bind mount 共享同一 SQLite/WAL 会报 `file is not a database`；共用库时必须在同一挂载命名空间（如都跑在容器内共享 volume），或使用独立副本 | 待处理 |
| K-022 | 兼容 | 原 `xuanxue/calendar/month` 的 `zt_count` 因字典推导引用自身而恒为 1；Go 返回真实计数（有意差异，待确认是否保留） | 已确认：保留 Go 正确值（D-022） |
| K-023 | 兼容 | 原国家队分析引擎 `prev_row` 只在最新行更新，变动分析恒为首见；Go 如实复刻 | 已确认：保持复刻（D-023） |
| K-024 | 阻塞 | 外部抓取源：已决策由 Go 重建（D-021）。东财三池抓取已实现，`data/fetch`、`data/today`、`nt/sync*` 端点仍在接入；同花顺独有数据维持 503 | 进行中 |
| K-025 | 兼容 | 原 `history-trace` 把东财大写字段行直接交给读取小写键的成本计算，历史成本永远写不进去；Go 端已归一字段（bug 修复） | 已修复 |
| K-026 | 功能 | `/api/data/today` 尚未补抓全市场快照、未补充财联社涨停原因（`up_reason`） | 已确认：接受现状（D-024） |
| K-027 | 功能 | `nt/sync` 的基本面同步只写入现价与市值；PE/PB/ROE 等衍生字段未迁移（腾讯快照不提供） | 已确认：接受现状（D-025） |
| K-028 | 功能 | `ff/realtime-flow` 未迁移原实现的 socks5 代理池降级链（仅镜像/主站直连） | 已确认：接受直连（D-026） |
| K-021 | 数据源 | tdx 的 `IndexAmount` 在对照时已成功连接真实行情服务器，返回的指数成交额与东财口径一致；尚无专门的集成测试。东财 `push2his` 会间歇不可达 | 部分验证 |
## 已解决

| 编号 | 描述 | 解决方式 |
|---|---|---|
| K-000 | `modernc.org/sqlite` 与 tdx 内置 `glebarez/go-sqlite` 重复注册驱动导致启动 panic | 统一使用 `glebarez/go-sqlite`，见 D-003 |
| K-029 | `RouterDeps` 未传入任务池与带路径的 store，导致 `/api/pick` 503、`db_size` 显示「内存库」 | 交互联调发现；bootstrap 传入 `Tasks` 与 `dataStore` |


| K-033 | 加密观察端点未迁移 | 已实现 CoinLore + Gate.io 快照，并在前端页签联调 |
| K-031 | 集合竞价采集端点未迁移 | 已实现 `POST /api/auction/capture`：9:25~9:29 时间戳窗口、覆盖率 97%、退避重试、质量 meta、缓存失效；自由流通市值见 K-035 |
| K-035 | 竞价采集的 `free_float_mv` 未迁移 | 已实现东财 F10 自由流通股本抓取（分页/最新期/按日缓存），采集时按 `股本 × 竞价价` 写入 |
| K-034 | 竞价 AQS v2 与价格特征未迁移 | 已迁移 `price_features`/`aqs_v2`/批量排名并接入快照；8 组对照测试与 Python 逐值一致 |
| K-032 | 美股观察端点未迁移 | 已实现腾讯美股行情（312 只 + 4 指数）、last_good 兜底，并在前端页签联调 |
| K-030 | `game` 新建训练不支持随机选股与分时模式 | 已实现：tdx 日线补拉 + 落库、腾讯/东财分时；浏览器验证日线随机选股，分时由单测覆盖 |
| K-005 | 认证与用户管理缺失 | 已实现 `modules/auth` 并通过单元/HTTP 测试 |
| K-007 | 缺少迁移执行器与基线 | `platform/database` + `migrations/0001_baseline.sql`，见 D-011 |
| K-020 | 电报 `pages>1` 重复请求同一页 | Go 端写回游标，见 D-017（Python 原系统未改动） |
