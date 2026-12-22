package watchlist

import "context"

// Quote 是前端使用的行情字段（键名与原实现一致）。
type Quote struct {
	Name     string   `json:"name"`
	Price    *float64 `json:"price"`
	Pct      *float64 `json:"pct"`
	Change   *float64 `json:"change"`
	YC       *float64 `json:"yc"`
	Open     *float64 `json:"open"`
	High     *float64 `json:"high"`
	Low      *float64 `json:"low"`
	Time     string   `json:"time"`
	Amount   *float64 `json:"amount"`
	Turnover *float64 `json:"turnover"`
	FloatMV  *float64 `json:"float_mv"`
	TotalMV  *float64 `json:"total_mv"`
}

// QuoteProvider 批量获取行情。
type QuoteProvider func(ctx context.Context, codes []string) (map[string]Quote, error)

// AddInput 是添加自选请求。
type AddInput struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// BatchRemoveInput 是批量删除请求。
type BatchRemoveInput struct {
	IDs []int64 `json:"ids"`
}

// AlertsInput 是提醒阈值请求。
type AlertsInput struct {
	PctUp     *float64 `json:"alert_pct_up"`
	PctDown   *float64 `json:"alert_pct_down"`
	Price     *float64 `json:"alert_price"`
	PriceDown *float64 `json:"alert_price_down"`
	MA        *int     `json:"alert_ma"`
	MADir     *string  `json:"alert_ma_dir"`
}

// GroupCreateInput 是新建分组请求。
type GroupCreateInput struct {
	Name string `json:"name"`
}

// GroupUpdateInput 是修改分组请求。
type GroupUpdateInput struct {
	Name      *string `json:"name"`
	SortOrder *int    `json:"sort_order"`
}

// GroupItemInput 是分组条目请求。
type GroupItemInput struct {
	WatchlistID int64 `json:"watchlist_id"`
}

// ImportStockInput 是导入的一只证券。
type ImportStockInput struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// ImportGroupInput 是导入的一个分组。
type ImportGroupInput struct {
	Name   string             `json:"name"`
	Stocks []ImportStockInput `json:"stocks"`
}

// ImportInput 是批量导入请求。
type ImportInput struct {
	Groups  []ImportGroupInput `json:"groups"`
	Rows    []ImportStockInput `json:"rows"`
	GroupID *int64             `json:"group_id"`
}
