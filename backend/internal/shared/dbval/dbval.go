// Package dbval 处理 database/sql 动态行的值转换。
//
// 原 Python 系统直接使用 dict 行的动态类型；Go 侧统一在这里转换，
// 避免每个模块各写一份 str/float/int 断言。
package dbval

import "strconv"

// AsString 把数据库值转为字符串；nil 或未知类型返回空串。
func AsString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return ""
	}
}

// AsFloat 把数据库值转为 float64 指针；nil/非法返回 nil。
func AsFloat(v any) *float64 {
	switch x := v.(type) {
	case float64:
		return &x
	case *float64:
		return x
	case int64:
		f := float64(x)
		return &f
	case int:
		f := float64(x)
		return &f
	case string:
		f, err := strconv.ParseFloat(x, 64)
		if err != nil {
			return nil
		}
		return &f
	default:
		return nil
	}
}

// AsInt 把数据库值转为 int；nil/非法返回 0。
func AsInt(v any) int {
	switch x := v.(type) {
	case int64:
		return int(x)
	case int:
		return x
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	default:
		return 0
	}
}

// String 读取行中的字符串列。
func String(row map[string]any, key string) string { return AsString(row[key]) }

// Float 读取行中的数值列。
func Float(row map[string]any, key string) *float64 { return AsFloat(row[key]) }

// Int 读取行中的整数列。
func Int(row map[string]any, key string) int { return AsInt(row[key]) }

// OrZero 解引用可空数值。
func OrZero(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}
