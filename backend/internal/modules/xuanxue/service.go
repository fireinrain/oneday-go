package xuanxue

import (
	"context"
	"strconv"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
)

// Service 是玄学日历业务逻辑。
type Service struct {
	store *store.Store
}

// NewService 创建服务；store 可为 nil（整月接口的涨停数退化为 0）。
func NewService(st *store.Store) *Service {
	return &Service{store: st}
}

// Calendar 返回某日的玄学日历要素。
func (s *Service) Calendar(date string) (map[string]any, error) {
	if !isYMD(date) {
		return nil, apperr.Validation("date: 必须是 8 位日期 YYYYMMDD")
	}
	data, err := Daily(date)
	if err != nil {
		return nil, apperr.BadRequest(err.Error())
	}
	return data, nil
}

// CalendarMonth 返回整月日历（每日要素 + 当日涨停数）。
func (s *Service) CalendarMonth(ctx context.Context, month string) (map[string]any, error) {
	if len(month) != 6 {
		return nil, apperr.Validation("month: 格式应为 YYYYMM")
	}
	y, err1 := strconv.Atoi(month[:4])
	m, err2 := strconv.Atoi(month[4:6])
	if err1 != nil || err2 != nil || m < 1 || m > 12 {
		return nil, apperr.Validation("month: 格式应为 YYYYMM")
	}

	first := time.Date(y, time.Month(m), 1, 0, 0, 0, 0, timeutil.CN)
	start := first.Format(timeutil.DateLayout)
	end := first.AddDate(0, 1, 0).Format(timeutil.DateLayout)

	ztDates := make(map[string]int)
	if s.store != nil {
		rows, err := s.store.GetPool(ctx, store.PoolLimitUp, start, end)
		if err == nil {
			for _, r := range rows {
				if d, ok := r["date"].(string); ok {
					ztDates[d]++
				}
			}
		}
	}

	days := make([]map[string]any, 0, 31)
	for cursor := first; cursor.Month() == first.Month(); cursor = cursor.AddDate(0, 0, 1) {
		d := cursor.Format(timeutil.DateLayout)
		day, err := Daily(d)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		day["zt_count"] = ztDates[d]
		days = append(days, day)
	}
	return map[string]any{"month": month, "days": days}, nil
}

func isYMD(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
