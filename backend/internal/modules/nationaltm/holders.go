package nationaltm

import (
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
)

// normalizeHolderDate 把东财 END_DATE（如 "2025-09-30 00:00:00" 或 "20250930"）
// 统一为 YYYYMMDD；非法返回 false。
func normalizeHolderDate(v any) (string, bool) {
	raw := dbval.AsString(v)
	if len(raw) > 10 {
		raw = raw[:10]
	}
	raw = strings.ReplaceAll(raw, "-", "")
	if len(raw) != 8 {
		return "", false
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	return raw, true
}

// holderFloat 解析东财数值字段：缺失、"", "-", "不变" 等均按 0 处理。
func holderFloat(v any) float64 {
	if v == nil {
		return 0
	}
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" || s == "-" || s == "不变" {
			return 0
		}
		v = s
	}
	return dbval.OrZero(dbval.AsFloat(v))
}

// normalizeTraceHolders 把东财历史十大股东原始行标准化为成本计算需要的字段：
//   - HOLDER_NAME：去首尾空白，空名称丢弃；
//   - end_date：YYYYMMDD（东财原始为 "YYYY-MM-DD 00:00:00"）；
//   - hold_amount：万股（东财原始 HOLD_NUM 单位为股，除以 10000）。
//
// 与 Python nationaltm.history_trace._fetch_history_holders 的标准化口径一致。
func normalizeTraceHolders(rows []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		name := strings.TrimSpace(dbval.AsString(r["HOLDER_NAME"]))
		if name == "" {
			continue
		}
		endDate, ok := normalizeHolderDate(r["END_DATE"])
		if !ok {
			continue
		}
		out = append(out, map[string]any{
			"HOLDER_NAME": name,
			"end_date":    endDate,
			"hold_amount": holderFloat(r["HOLD_NUM"]) / 10000.0, // 股 → 万股
		})
	}
	return out
}

// NormalizeShareholderRows 把东财十大股东原始行标准化为 nt_shareholders 行：
//   - end_date / ann_date：YYYYMMDD（东财不单独返回公告日，沿用报告期）；
//   - hold_amount：万股（HOLD_NUM / 10000）；
//   - hold_ratio：原值（缺失按 0）；
//   - chg_amount：万股（HOLD_NUM_CHANGE / 10000，缺失按 0）；
//   - 同一 (ts_code, holder_name, end_date, report_type) 去重，保留首条。
//
// 与 Python nationaltm.fetch.fetch_shareholder_data 的标准化口径一致。
func NormalizeShareholderRows(code string, rows []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		holder := strings.TrimSpace(dbval.AsString(r["HOLDER_NAME"]))
		if holder == "" {
			continue
		}
		endDate, ok := normalizeHolderDate(r["END_DATE"])
		if !ok {
			continue
		}
		reportType := dbval.AsString(r["_report_type"])
		if reportType == "" {
			reportType = "TOP10"
		}
		key := code + "|" + holder + "|" + endDate + "|" + reportType
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, map[string]any{
			"ts_code":     code,
			"ann_date":    endDate,
			"end_date":    endDate,
			"report_type": reportType,
			"holder_name": holder,
			"hold_amount": holderFloat(r["HOLD_NUM"]) / 10000.0,
			"hold_ratio":  holderFloat(r["HOLD_RATIO"]),
			"chg_amount":  holderFloat(r["HOLD_NUM_CHANGE"]) / 10000.0,
			"rank":        0,
		})
	}
	return out
}
