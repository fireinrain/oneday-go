package http

import "strings"

// routeAccess 描述一个 API 路由的认证与权限契约，用于生成 OpenAPI 文档。
// 真实权限仍由 bootstrap 装配的中间件执行；route_permissions_test 会把写路由的
// 实际权限矩阵与这里的声明做一致性校验，防止文档与实现漂移。
type routeAccess struct {
	Permission         string // public / authenticated / 权限点
	OptionalPermission string
}

// routeAccessFor 返回路由的权限声明。路径使用 Echo 风格（:param）。
// 未识别的新路由会返回 unclassified，由契约测试阻止其悄悄进入文档。
func routeAccessFor(method, path string) routeAccess {
	if isPublicAPIPath(path) {
		return routeAccess{Permission: "public"}
	}
	switch path {
	case "/api/trading-day", "/api/trade-calendar":
		return routeAccess{Permission: "authenticated"}
	case "/api/stock/:code/kline":
		// 任意登录用户可读；拥有 data:write 时可触发补抓并写库。
		return routeAccess{Permission: "authenticated", OptionalPermission: "data:write"}
	}

	switch {
	case strings.HasPrefix(path, "/api/users"):
		return routeAccess{Permission: "user:manage"}
	case strings.HasPrefix(path, "/api/data/backup"),
		strings.HasPrefix(path, "/api/data/purge-beijing"):
		return routeAccess{Permission: "user:manage"}
	case strings.HasPrefix(path, "/api/data/"):
		if method == "GET" {
			return routeAccess{Permission: "data:read"}
		}
		return routeAccess{Permission: "data:write"}
	case strings.HasPrefix(path, "/api/admin/backfill"):
		return routeAccess{Permission: "data:write"}
	case strings.HasPrefix(path, "/api/review"),
		strings.HasPrefix(path, "/api/indices"),
		strings.HasPrefix(path, "/api/live"),
		strings.HasPrefix(path, "/api/us-market"),
		strings.HasPrefix(path, "/api/crypto"),
		strings.HasPrefix(path, "/api/xuanxue"),
		strings.HasPrefix(path, "/api/sentiment"):
		return routeAccess{Permission: "data:read"}
	case strings.HasPrefix(path, "/api/track"),
		strings.HasPrefix(path, "/api/ff"),
		strings.HasPrefix(path, "/api/auction"),
		strings.HasPrefix(path, "/api/hot-rank"),
		strings.HasPrefix(path, "/api/nt"):
		if method == "GET" {
			return routeAccess{Permission: "data:read"}
		}
		return routeAccess{Permission: "data:write"}
	case strings.HasPrefix(path, "/api/diary"):
		return routeAccess{Permission: "diary:write"}
	case strings.HasPrefix(path, "/api/watchlist"),
		strings.HasPrefix(path, "/api/zengzt"),
		strings.HasPrefix(path, "/api/cb-volume"):
		return routeAccess{Permission: "watchlist:write"}
	case strings.HasPrefix(path, "/api/portfolio"):
		return routeAccess{Permission: "portfolio:write"}
	case strings.HasPrefix(path, "/api/game"):
		return routeAccess{Permission: "game:play"}
	case path == "/api/strategies",
		strings.HasPrefix(path, "/api/pick"),
		strings.HasPrefix(path, "/api/backtest"),
		strings.HasPrefix(path, "/api/wencai"):
		return routeAccess{Permission: "pick:run"}
	case strings.HasPrefix(path, "/api/reports"):
		return routeAccess{Permission: "reports:read"}
	}
	return routeAccess{Permission: "unclassified"}
}

// requestSchemaRefs 把有 JSON 请求体的写路由映射到 components.schemas 中的模型。
// 键为 "METHOD Echo路径"；未列入这里、也未列入 noRequestBody 的写路由会退回
// JsonObject 占位模型，并由 OpenAPI 契约测试报出来，要求补充模型。
var requestSchemaRefs = map[string]string{
	"POST /api/auth/login":                   "LoginRequest",
	"POST /api/users":                        "CreateUserRequest",
	"PUT /api/users/:uid":                    "UpdateUserRequest",
	"PUT /api/users/:uid/password":           "PasswordResetRequest",
	"POST /api/data/fetch":                   "KlineRangeRequest",
	"POST /api/data/kline/backfill":          "KlineRangeRequest",
	"POST /api/admin/backfill":               "BackfillControlRequest",
	"POST /api/admin/backfill/delete":        "BackfillDeleteRequest",
	"POST /api/admin/backfill/market-amount": "BackfillMarketAmountRequest",
	"POST /api/portfolio/new":                "PortfolioNewRequest",
	"PUT /api/portfolio/:pid":                "PortfolioRenameRequest",
	"POST /api/portfolio/:pid/trade":         "PortfolioTradeRequest",
	"POST /api/game/new":                     "GameNewRequest",
	"POST /api/game/:sid/action":             "GameActionRequest",
	"POST /api/pick":                         "PickRequest",
	"POST /api/backtest":                     "BacktestRequest",
	"POST /api/wencai/query":                 "WencaiQueryRequest",
	"POST /api/wencai/favorites":             "WencaiFavoriteRequest",
	"POST /api/wencai/subscriptions":         "WencaiSubscriptionRequest",
	"PUT /api/wencai/subscriptions/:sid":     "WencaiSubscriptionUpdateRequest",
	"POST /api/watchlist":                    "WatchlistAddRequest",
	"POST /api/watchlist/import":             "WatchlistImportRequest",
	"DELETE /api/watchlist":                  "IDListRequest",
	"PUT /api/watchlist/:wid/alerts":         "WatchlistAlertsRequest",
	"POST /api/watchlist/groups":             "WatchlistGroupRequest",
	"PUT /api/watchlist/groups/:gid":         "WatchlistGroupUpdateRequest",
	"POST /api/watchlist/groups/:gid/items":  "WatchlistGroupItemRequest",
	"POST /api/diary":                        "DiarySaveRequest",
	"POST /api/diary/auto-fill":              "DiaryAutoFillRequest",
	"POST /api/diary/import":                 "DiaryImportRequest",
	"DELETE /api/track/pool":                 "IDListRequest",
	"POST /api/track/add":                    "TrackAddRequest",
	"POST /api/ff/import":                    "RowsDataRequest",
}

// noRequestBody 列出不读取 JSON 请求体的写路由（参数走 path/query）。
var noRequestBody = map[string]bool{
	"POST /api/auth/logout":                        true,
	"DELETE /api/users/:uid":                       true,
	"POST /api/data/fetch/job/:job_id/cancel":      true,
	"POST /api/data/today":                         true,
	"POST /api/data/backup":                        true,
	"POST /api/data/backup/:task_id/cancel":        true,
	"POST /api/data/purge-beijing":                 true,
	"POST /api/admin/backfill/rebuild-coverage":    true,
	"POST /api/admin/backfill/daily-run":           true,
	"POST /api/nt/reanalyze":                       true,
	"POST /api/nt/repair":                          true,
	"POST /api/nt/sync-test-data":                  true,
	"POST /api/nt/history-trace":                   true,
	"POST /api/nt/sync":                            true,
	"POST /api/nt/sync-incremental":                true,
	"POST /api/hot-rank/capture":                   true,
	"POST /api/auction/capture":                    true,
	"POST /api/auction/validation/refresh":         true,
	"POST /api/ff/fetch":                           true,
	"POST /api/portfolio/:pid/refresh":             true,
	"DELETE /api/portfolio/:pid":                   true,
	"POST /api/game/:sid/action":                   false, // 有请求体，见 requestSchemaRefs
	"DELETE /api/game/:sid":                        true,
	"POST /api/pick-perf/run":                      true,
	"POST /api/wencai/subscriptions/:sid/run":      true,
	"DELETE /api/wencai/favorites/:fid":            true,
	"DELETE /api/wencai/subscriptions/:sid":        true,
	"DELETE /api/diary/entry/:date":                true,
	"DELETE /api/diary":                            true,
	"DELETE /api/watchlist/:wid":                   true,
	"DELETE /api/watchlist/groups/:gid":            true,
	"DELETE /api/watchlist/groups/:gid/items/:wid": true,
	"DELETE /api/track/pool/:tid":                  true,
	"POST /api/track/pool/:tid/confirm":            true,
	"POST /api/track/pool/:tid/exit":               true,
	"POST /api/track/purge":                        true,
	"POST /api/track/pool-from/:date":              true,
	"POST /api/track/refresh":                      true,
	"POST /api/track/catch-up":                     true,
	"POST /api/cb-volume/backfill":                 true,
}

// requestSchemaFor 返回写路由的请求体 schema 引用；空字符串表示无需请求体。
func requestSchemaFor(method, path string) string {
	key := method + " " + path
	if name, ok := requestSchemaRefs[key]; ok {
		return "#/components/schemas/" + name
	}
	if noRequestBody[key] {
		return ""
	}
	return "#/components/schemas/JsonObject"
}

func openAPISchemas() map[string]any {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	num := func(desc string) map[string]any { return map[string]any{"type": "number", "description": desc} }
	integer := func(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
	boolean := func(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }
	enum := func(desc string, values ...string) map[string]any {
		return map[string]any{"type": "string", "description": desc, "enum": values}
	}
	obj := func(props map[string]any, required ...string) map[string]any {
		s := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	}
	object := func(desc string) map[string]any {
		return map[string]any{"type": "object", "description": desc, "additionalProperties": true}
	}
	arrayOf := func(items map[string]any) map[string]any {
		return map[string]any{"type": "array", "items": items}
	}

	filter := func() map[string]any {
		return obj(map[string]any{
			"start": str("开始日期 YYYY-MM-DD"), "end": str("结束日期 YYYY-MM-DD"),
			"strategy": str("策略标识"), "signal_date": str("信号日 YYYY-MM-DD"),
			"include_avoid": boolean("是否包含避雷项，默认 true"),
			"page":          integer("页码，从 1 开始"), "page_size": integer("每页条数，最大 200"),
		})
	}
	_ = filter

	return map[string]any{
		"Envelope": map[string]any{
			"type":        "object",
			"description": "成功响应信封；data 的具体结构由各业务接口定义。",
			"required":    []string{"code", "message", "data"},
			"properties": map[string]any{
				"code":    integer("业务码，成功为 0"),
				"message": str("提示信息，成功为 ok"),
				"data":    map[string]any{"description": "业务数据；分页接口为 items + pagination", "nullable": true},
			},
		},
		"ErrorEnvelope": map[string]any{
			"type":        "object",
			"description": "失败响应信封；data 恒为 null，request_id 取自 X-Request-ID 便于日志排查。",
			"required":    []string{"code", "message", "data", "request_id"},
			"properties": map[string]any{
				"code":       integer("业务错误码，默认等于 HTTP 状态码"),
				"message":    str("可安全展示的中文错误提示"),
				"data":       map[string]any{"description": "恒为 null", "nullable": true},
				"request_id": str("请求追踪 ID"),
			},
		},
		"Pagination": obj(map[string]any{
			"page": integer("当前页"), "page_size": integer("每页条数"),
			"total": integer("总条数"), "pages": integer("总页数"),
		}, "page", "page_size", "total", "pages"),
		"JsonObject": object("未单独建模的 JSON 请求体；字段见对应 handler 绑定结构。"),
		"IDListRequest": obj(map[string]any{
			"ids": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "待操作 ID 列表"},
		}, "ids"),
		"RowsDataRequest": obj(map[string]any{
			"rows": arrayOf(object("数据行")), "data": arrayOf(object("数据行（rows 的兼容别名）")),
		}),
		"LoginRequest": obj(map[string]any{
			"email": str("邮箱账号"), "username": str("用户名（与 email 二选一）"), "password": str("密码"),
		}, "password"),
		"CreateUserRequest": obj(map[string]any{
			"username": str("用户名"), "email": str("邮箱"),
			"password": map[string]any{"type": "string", "description": "初始密码，至少 6 位", "minLength": 6},
			"role":     enum("角色，缺省为 viewer", "super_admin", "admin", "viewer"), "display_name": str("显示名"),
		}, "username", "email", "password"),
		"UpdateUserRequest": obj(map[string]any{
			"email": str("邮箱"), "role": enum("角色", "super_admin", "admin", "viewer"),
			"status": enum("状态", "active", "disabled"), "display_name": str("显示名"),
		}),
		"PasswordResetRequest": obj(map[string]any{"password": str("新密码")}, "password"),
		"KlineRangeRequest": obj(map[string]any{
			"start": str("开始日期 YYYYMMDD"), "end": str("结束日期 YYYYMMDD"),
			"codes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "指定证券代码；空表示全市场"},
		}, "start", "end"),
		"BackfillControlRequest": obj(map[string]any{
			"action": enum("控制动作", "start", "stop"), "year_from": integer("起始年份"),
			"year_to": integer("结束年份"), "force": boolean("强制重跑"), "auto": boolean("自动检测未完成年份"),
		}, "action"),
		"BackfillDeleteRequest": obj(map[string]any{
			"year": integer("待删除年份"), "confirm": boolean("二次确认"),
		}, "year"),
		"BackfillMarketAmountRequest": obj(map[string]any{
			"rows": arrayOf(object("市场成交额行")),
		}, "rows"),
		"PortfolioNewRequest": obj(map[string]any{
			"name": str("组合名称，空时默认“我的组合”"), "capital": num("初始资金，小于 1000 时按 1000 处理"),
		}),
		"PortfolioRenameRequest": obj(map[string]any{"name": str("新名称")}, "name"),
		"PortfolioTradeRequest": obj(map[string]any{
			"code": str("证券代码"), "date": str("交易日期 YYYY-MM-DD"),
			"price": num("成交价"), "shares": integer("股数"), "amount": num("成交金额"),
			"side": enum("买卖方向", "buy", "sell"),
		}, "code", "side"),
		"GameNewRequest": obj(map[string]any{
			"mode": str("游戏模式"), "style": str("风格"), "days": integer("交易日数"),
			"warm_start": integer("预热根数"), "blind": boolean("是否盲 K"), "code": str("指定证券代码"),
			"capital": num("初始资金"),
		}),
		"GameActionRequest": obj(map[string]any{
			"action": str("操作类型"), "predict": str("涨跌预测"), "trade": str("交易动作"),
		}, "action"),
		"PickRequest": obj(map[string]any{
			"strategy": str("策略标识，默认 stock-skill"), "date": str("选股日期 YYYY-MM-DD"),
			"buy_timing": str("买入时点"), "params": object("策略参数"),
			"include_avoid": boolean("是否包含避雷项"), "top_n": integer("返回条数"),
		}),
		"BacktestRequest": obj(map[string]any{
			"strategy": str("策略标识"), "start": str("开始日期"), "end": str("结束日期"),
			"params": object("策略参数"), "buy_rule": str("买入规则"), "hold_days": integer("持有天数"),
		}, "strategy", "start", "end"),
		"WencaiQueryRequest": obj(map[string]any{
			"question":   str("问财问句（必填）"),
			"query_type": enum("问句类型", "stock", "fund", "bond", "other"),
			"page":       integer("页码"), "per_page": integer("每页条数"),
			"sort_key": str("排序字段"), "sort_order": str("排序方向"),
			"refresh": boolean("是否跳过缓存"),
		}, "question"),
		"WencaiFavoriteRequest": obj(map[string]any{
			"question": str("问句"), "query_type": str("问句类型"), "note": str("备注"),
		}, "question"),
		"WencaiSubscriptionRequest": obj(map[string]any{
			"name": str("订阅名称"), "question": str("问句"), "query_type": str("问句类型"), "enabled": boolean("是否启用"),
		}, "question"),
		"WencaiSubscriptionUpdateRequest": obj(map[string]any{
			"name": str("订阅名称"), "question": str("问句"), "query_type": str("问句类型"), "enabled": boolean("是否启用"),
		}),
		"WatchlistAddRequest": obj(map[string]any{
			"code": str("证券代码"), "name": str("名称"), "kind": str("类别"),
		}, "code"),
		"WatchlistImportRequest": obj(map[string]any{
			"rows":     arrayOf(obj(map[string]any{"code": str("代码"), "name": str("名称")})),
			"groups":   arrayOf(object("导入分组")),
			"group_id": integer("目标分组 ID"),
		}),
		"WatchlistAlertsRequest": obj(map[string]any{
			"alert_pct_up": num("涨幅提醒阈值"), "alert_pct_down": num("跌幅提醒阈值"),
			"alert_price": num("价格上限提醒"), "alert_price_down": num("价格下限提醒"),
			"alert_ma": integer("均线周期"), "alert_ma_dir": str("均线方向"),
		}),
		"WatchlistGroupRequest": obj(map[string]any{"name": str("分组名称")}, "name"),
		"WatchlistGroupUpdateRequest": obj(map[string]any{
			"name": str("分组名称"), "sort_order": integer("排序值"),
		}),
		"WatchlistGroupItemRequest": obj(map[string]any{
			"watchlist_id": integer("自选记录 ID"),
		}, "watchlist_id"),
		"DiarySaveRequest": obj(map[string]any{
			"date": str("日期 YYYY-MM-DD"), "mood": str("情绪"),
			"rating": integer("评分"), "market_note": str("市场记录"),
			"trade_note": str("交易记录"), "reflect": str("反思"), "plan": str("计划"),
			"tags": str("标签"), "profit_pct": num("当日收益率（%），可为数字、null 或空字符串"),
		}, "date"),
		"DiaryAutoFillRequest": obj(map[string]any{"date": str("日期 YYYY-MM-DD")}, "date"),
		"DiaryImportRequest": obj(map[string]any{
			"rows": arrayOf(object("日记行或 {_raw,_fmt} 文本片段")),
		}, "rows"),
		"TrackAddRequest": obj(map[string]any{
			"code": str("证券代码"), "zt_date": str("涨停日期 YYYYMMDD"),
		}, "code", "zt_date"),
	}
}
