package auction

// snapshotItemFields 是 GET /api/auction/snapshot 返回给前端的条目字段白名单。
//
// 前端保持“一次性加载全量、本地筛选/排序”，所以这里只保留页面实际展示的列，
// 以及本地筛选、表头排序、悬停说明和 AQS 候选标记会用到的字段；DB 原始列
// （pre_close/open/float_mv/free_float_mv/captured_at 等）、中间计算字段
// （aqs_score_raw/aqs_signal_max/...）和展示无关的 AQS 拆项不再下发。
// 快照 day 缓存与排序响应缓存都写入精简后的条目，避免缓存仍是旧的大对象。
//
// 修改字段时同步：web/src/api/index.ts 的 AuctionItem、Auction.vue 的
// SortKey/标题说明，以及本文件的 sortKeys 校验测试。
var snapshotItemFields = []string{
	// 表格列
	"code", "name", "price", "gap_pct", "vol", "amount", "turnover", "amount_mv_pct",
	"vol_vs5", "vol_chg_pct", "amount_chg_pct", "gap_chg_pp", "prev_gap_pct",
	"ret_5d", "ret_20d", "industry_gap_pct", "board_gap_pct", "aqs_score", "aqs_pct",
	// 本地排序 / 高开/量比/板块提示
	"ret_3d", "ret_10d", "excess_ret_5d", "dist_20d_high", "volatility_20d",
	"gap_norm_pct", "industry",
	"vol_vs5_n", "vol_vs5_prior", "vol_vs5_shrunk", "vol_vs5_low_conf",
	// AQS 候选/可交易筛选与得分悬停说明
	"aqs_signal", "aqs_history", "aqs_risk",
	"aqs_risk_overheat", "aqs_risk_limitup", "aqs_risk_volatility", "aqs_risk_weakness",
	"aqs_coverage", "aqs_max", "aqs_filled_weight", "aqs_missing_dims",
	"aqs_rankable", "aqs_liquidity_ok", "aqs_tradable",
	"aqs_overheat_consensus", "aqs_overheat_reasons",
	"aqs_candidate", "aqs_candidate_blockers", "aqs_decile", "aqs_rank",
}

var snapshotItemFieldSet = func() map[string]bool {
	m := make(map[string]bool, len(snapshotItemFields))
	for _, k := range snapshotItemFields {
		m[k] = true
	}
	return m
}()

// slimSnapshotItems 返回只含白名单字段的条目副本，避免修改 assembleItems 的原始结果
// （历史验证仍共用完整字段计算口径）。
func slimSnapshotItems(items []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		slim := make(map[string]any, len(snapshotItemFields))
		for _, k := range snapshotItemFields {
			if v, ok := it[k]; ok {
				slim[k] = v
			}
		}
		out = append(out, slim)
	}
	return out
}
