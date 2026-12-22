package portfolio

import "context"

// NewInput 是新建组合请求。
type NewInput struct {
	Name    string  `json:"name"`
	Capital float64 `json:"capital"`
}

// RenameInput 是改名请求。
type RenameInput struct {
	Name string `json:"name"`
}

// TradeInput 是买卖请求。price/date 与 shares/amount 均可选。
type TradeInput struct {
	Code   string   `json:"code"`
	Date   string   `json:"date"`
	Price  *float64 `json:"price"`
	Shares *int     `json:"shares"`
	Amount *float64 `json:"amount"`
	Side   string   `json:"side"`
}

// SearchItem 是搜索补全结果。
type SearchItem struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// QuoteNamer 用行情取名称（基金等不在股票池的标的）。
type QuoteNamer func(ctx context.Context, code string) string

// SmartboxSearcher 是腾讯智能补全（本地股票池之外的场内标的）。
type SmartboxSearcher func(ctx context.Context, q string, limit int) []SearchItem
