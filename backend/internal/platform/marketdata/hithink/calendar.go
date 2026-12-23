package hithink

import "context"

// TradingDay 是交易日条目。
type TradingDay struct {
	DateMS int64  `json:"date_ms"`
	Date   string `json:"date"` // yyyyMMdd
}

// TradingDays 返回 A 股近一年交易日序列（固定窗口 [今日-1年, 今日]）。
func (c *Client) TradingDays(ctx context.Context) ([]TradingDay, int64, error) {
	var data struct {
		Timestamp int64        `json:"timestamp"`
		Item      []TradingDay `json:"item"`
	}
	if err := c.get(ctx, "/api/a-share/calendar/trading-days", nil, &data); err != nil {
		return nil, 0, err
	}
	return data.Item, data.Timestamp, nil
}
