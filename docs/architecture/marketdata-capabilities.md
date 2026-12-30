# 行情数据源能力矩阵

> 维护要求：新增或替换行情源、改变 fallback 条件时同步更新本文档。
> 只有**数据语义一致**的来源才能互相兜底；不同平台口径（资金流、热榜、事件）不混用。
> 实现位置以 `backend/internal/platform/marketdata/` 与 `backend/internal/bootstrap/wire_infra.go` 为准。

## 1. 能力矩阵

| 能力 | 主来源 | 备用/降级来源 | 关键契约 | 实现 |
|---|---|---|---|---|
| 实时个股行情 / 批量报价 | 腾讯 `qt.gtimg.cn` | 无 | 价格单位元；成交量单位为手；带行情时间戳；字段缺失保持 null；PE(TTM)=字段 39、PB=字段 46 | `marketdata/tencent::Snapshots` |
| 个股日 K（区间/历史） | 通达信 tdx（`injoyai/tdx` v2） | 本地 `daily_kline` 读 | 价格元；成交额元；日期 `YYYYMMDD`；前复权口径一致 | `marketdata/tdx`、`marketdata/klinefill` |
| 可转债日 K | 腾讯 `newfqkline` | 无 | 成交额万元 → 元；涨跌幅相邻收盘补算 | `marketdata/tencent::CBKline` |
| 指数分时 / 日 K | 腾讯 `web.ifzq.gtimg.cn` | 无 | 价格元；日期/时间字符串 | `modules/indices` |
| 个股分时 | 腾讯（`marketdata/tencent::Intraday`） | 东方财富（`marketdata/eastmoney::Intraday`） | `IntradayTrend{Date, PrePrice, Points}`；空结果继续降级；参数错误不降级 | `marketdata/coordinator.go`（`IntradayCoordinator`）→ `modules/hotrank` |
| 两市成交额 | 腾讯 `MarketAmount`（带日期校验） | 东方财富指数日线 → 通达信指数成交额 → 交易所官方（SSE/SZSE） | 单位亿元；两市各自独立降级 | `modules/marketamount` |
| 大盘实时资金流分时 | 东方财富 emdatah5 镜像 → push2 直连 | socks5 代理池（仅本数据，直连全部失败后）：默认不自动拉取（原 GitHub ProxyClean 源已 404），可通过 `Options.SourceURL` 配置 `#cn` 节点源；复用 Redis `proxy_pool:socks5_cn` / 内存已有节点；sticky 1h、冷却 120s、最多 6 个候选，刷新时清理旧代理客户端 | 返回东财 `data.klines` 原始行；代理只使用 `urls[0]`（镜像）；其它行情源不经过代理 | `platform/marketdata/proxypool`、`eastmoney.Source.RealtimeCapitalFlow` |
| 三池（涨停/炸板/跌停） | 东方财富 push2ex | 无 | 池字段原样落表 | `marketdata/eastmoney/pool.go` |
| 板块资金流 | 东方财富 clist | 财联社板块资金 | 两套算法口径分开存表，不互相冒充 | `modules/fundflow` |
| 成交额 TOP 榜 | 东方财富 clist | 新浪排行 → 本地最近快照 | 榜单来源与时间可追溯 | `modules/fundflow` |
| 创业板权重 | 中证指数网 | 无 | 成分权重原值 | `marketdata/cnindex`、`modules/fundflow` |
| 盘面异动 / 昨日涨停 | 东方财富 push2ex | 无 | 事件类型、原始发布时间 | `modules/live` |
| 财联社电报 | 财联社 | 无 | 原始发布时间 | `modules/live/telegraph.go` |
| 同花顺异动 / 人气榜 | 同花顺官方 `hithink` API | 无（未配置 Key 返回 503） | 官方 `{code,message,data}` 信封；`X-api-key` | `marketdata/hithink`、`modules/live` |
| 交易日历 | 新浪 `klc_td_sh` 位流 | 本地 `trade_calendar` | 原始位流解码，按年按需落库 | `marketdata/sina/calendar.go` |
| 加密观察 | CoinLore（榜单/元数据）+ Gate.io（实时价） | `crypto:last_good` 缓存（7d） | 来源与时间标记 | `modules/crypto` |
| 美股观察 | 腾讯美股行情 | 无 | 价格/涨跌幅字段原值 | `modules/usmarket` |
| 市场情绪指数 | AShareHub 公开页 | 旧缓存 | 抓取失败回退 stale | `modules/sentiment` |
| 可转债列表 | 东方财富 clist → datacenter | 同花顺网页端点 `thsweb` | 代码/正股映射字段一致 | `modules/cbvolume`、`bootstrap/wire_modules.go` |
| 集合竞价行情 | 腾讯批量报价（9:25~9:29 窗口） | 无 | 只接受窗口内时间戳；自由流通股本 × 竞价价 计算自由流通市值 | `modules/auction` |
| 每日报告 | 本地 `stock-report/` | GitHub API | 本地目录为空时回退 | `modules/report` |
| 市场数据转储 | hithink `market-dumps/*` | 无 | 预签名 URL 5 分钟有效 | `marketdata/hithink/dumps.go` |

## 2. 统一策略（`marketdata.IntradayCoordinator`）

用于分时能力的优先级编排（`internal/platform/marketdata/coordinator.go`）：

- **Priority**：按 `NamedIntradaySource` 顺序尝试。
- **Timeout**：由调用方 `context.Context` 控制（HTTP 请求 + 各 Provider 内部 `http.Client.Timeout`）。
- **FallbackOn**：来源返回错误或空结果时降级；空代码返回 `ErrInvalidParam`，不调用任何来源。
- **Empty vs Error**：全部为空且无错误时返回 `ErrNoData`；否则返回最后一个错误。
- **SourceMeta**：成功结果附带 `Provider`、`FetchedAt`、`DataAt`（由分时日期解析，保留东八区）。
- **Log**：每次调用输出结构化日志 `行情源调用`，字段包括
  `capability=intraday`、`provider`、`code`、`duration_ms`、`success`、
  `fallback_used`、`data_at`、`error_class`（`empty` / `timeout` / `canceled` / `invalid_param` / `network` / `error`）与截断后的 `error`。
  不记录任何密钥或完整 URL。

试点接入：热榜分时 `hotrank.Service.WithIntradayCoordinator`
（`internal/bootstrap/wire_modules.go`），主来源 `tencent`，备来源 `eastmoney`。
`hotrank.Service.WithIntraday(fn1, fn2)` 保留用于测试，来源名依次为 `source-1`、`source-2`。

## 3. 已知细项

- 同花顺原生 SDK 独有数据（历史涨停事件、龙虎榜异动等）不可用，
  官方 `hithink` 已覆盖其公开 REST 部分（见 `docs/migration/known-issues.md` K-010）。
- 不同平台资金流/热榜/事件口径不做交叉 fallback。
- Provider 的创建全部在 `internal/bootstrap/wire_infra.go`，生命周期由 `App.Shutdown` 统一管理。
