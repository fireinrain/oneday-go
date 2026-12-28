package store

import (
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
)

// notExcludedSQL 返回统一的北交所/北证/新三板代码排除谓词。
func notExcludedSQL(column string) string {
	return stockcode.SQLNotExcluded(column)
}

// filterExcludedStockRows 过滤结果集中属于北交所/北证/新三板的行。
// column 默认使用 "code"；ts_code 等列可显式传入。
func filterExcludedStockRows(rows []map[string]any, column string) []map[string]any {
	if len(rows) == 0 {
		return rows
	}
	if column == "" {
		column = "code"
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if stockcode.IsExcludedCode(dbval.AsString(row[column])) {
			continue
		}
		out = append(out, row)
	}
	return out
}

// isExcludedCodeValue 判断股票代码字符串是否属于北交所/北证/新三板。
func isExcludedCodeValue(code string) bool {
	return stockcode.IsExcludedCode(code)
}

// isExcludedRowCode 判断行内 code 列是否属于北交所/北证/新三板。
func isExcludedRowCode(row map[string]any) bool {
	if row == nil {
		return false
	}
	return stockcode.IsExcludedCode(dbval.AsString(row["code"]))
}
