// Package timeutil 统一项目的时区与日期格式。
//
// A 股业务时间固定为东八区（Asia/Shanghai），不依赖进程本地时区。
package timeutil

import "time"

// CN 是东八区固定时区。
var CN = time.FixedZone("CST", 8*3600)

// 常用格式，与旧系统保持一致。
const (
	DateLayout     = "20060102" // 20260105
	DateTimeLayout = "2006-01-02 15:04:05"
)

// Now 返回东八区当前时间。
func Now() time.Time { return time.Now().In(CN) }

// FormatDate 把时间格式化为 YYYYMMDD（东八区）。
func FormatDate(t time.Time) string { return t.In(CN).Format(DateLayout) }

// ParseDate 解析 YYYYMMDD（按东八区）。
func ParseDate(s string) (time.Time, error) {
	return time.ParseInLocation(DateLayout, s, CN)
}
