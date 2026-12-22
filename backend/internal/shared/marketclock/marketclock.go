// Package marketclock 统一 A 股市场状态判断。
package marketclock

import (
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// Status 返回 open / lunch / closed（东八区）。
//
// 盘中：周一至周五 9:15-11:30、13:00-15:00；午休：11:30-13:00；其余收盘。
func Status(now time.Time) string {
	t := now.In(timeutil.CN)
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return "closed"
	}
	hm := t.Hour()*100 + t.Minute()
	switch {
	case (hm >= 915 && hm <= 1130) || (hm >= 1300 && hm <= 1500):
		return "open"
	case hm > 1130 && hm < 1300:
		return "lunch"
	default:
		return "closed"
	}
}
