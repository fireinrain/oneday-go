// Package marketdata 定义行情数据源抽象。
//
// 迁移原则：首选 github.com/injoyai/tdx（通达信协议）作为数据源，
// 其他数据源（akshare、东财、腾讯等）只在 tdx 不覆盖或不可用时兜底。
// 业务模块只依赖本包的 Provider 接口，不直接依赖具体数据源，
// 以便替换、降级与测试。
package marketdata

import (
	"context"
	"time"
)

// Exchange 是交易所标识，取值与通达信一致（sh/sz/bj）。
type Exchange string

const (
	ExchangeSH Exchange = "sh"
	ExchangeSZ Exchange = "sz"
	ExchangeBJ Exchange = "bj"
)

// Security 是证券基础信息。
type Security struct {
	Code     string
	Name     string
	Exchange Exchange
}

// Quote 是实时盘口快照（价格单位：元）。
type Quote struct {
	Code   string
	Last   float64
	Open   float64
	High   float64
	Low    float64
	Close  float64 // 昨收
	Volume int64   // 成交量（手）
	Amount float64 // 成交额（元）
	Time   time.Time
}

// DailyBar 是一根日 K 线（价格单位：元）。
type DailyBar struct {
	Code   string
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume int64
	Amount float64
}

// QuoteProvider 提供实时盘口。
type QuoteProvider interface {
	Quotes(ctx context.Context, codes ...string) ([]Quote, error)
}

// KlineProvider 提供日 K 线。
type KlineProvider interface {
	DailyKline(ctx context.Context, code string, start, count int) ([]DailyBar, error)
}

// InstrumentProvider 提供证券代码表。
type InstrumentProvider interface {
	Codes(ctx context.Context, ex Exchange) ([]Security, error)
}

// Closer 释放数据源连接。
type Closer interface {
	Close() error
}

// MarketAmount 是两市成交额（亿元）；nil 表示该市场缺失。
type MarketAmount struct {
	SH *float64
	SZ *float64
}

// MarketAmountProvider 提供某交易日两市成交额。
type MarketAmountProvider interface {
	MarketAmount(ctx context.Context, date string) (MarketAmount, error)
}

// IntradayPoint 是分时中的一个分钟点。nil 表示该字段缺失。
type IntradayPoint struct {
	Time   string
	Open   *float64
	Price  *float64
	High   *float64
	Low    *float64
	Volume *float64
	Amount *float64
	Avg    *float64
}

// IntradayTrend 是某只股票最近交易日的分时。
type IntradayTrend struct {
	Date     string
	PrePrice *float64
	Points   []IntradayPoint
}

// KlineRangeProvider 按日期区间提供日 K 线。
type KlineRangeProvider interface {
	DailyKlineRange(ctx context.Context, code, startDate, endDate string) ([]DailyBar, error)
}

// IntradayProvider 提供个股分时。
type IntradayProvider interface {
	Intraday(ctx context.Context, code string) (IntradayTrend, error)
}

// IndexAmountProvider 提供指数某日成交额（单位：元）。
// 找不到该日数据时返回 (nil, nil)。
type IndexAmountProvider interface {
	IndexAmount(ctx context.Context, code, date string) (*float64, error)
}

// AdjustEvent 是一次除权除息事件（数值单位：每 10 股，与通达信 GBBQ XRXD 一致）。
type AdjustEvent struct {
	Code        string
	Date        string // YYYYMMDD 除权除息日
	Fenhong     float64
	Peigujia    float64
	Songzhuangu float64
	Peigu       float64
}

// AdjustEventProvider 提供除权除息事件。
// AllAdjustEvents 用于每日全市场刷新；AdjustEvents 用于单只股票按需兜底。
type AdjustEventProvider interface {
	AllAdjustEvents(ctx context.Context) ([]AdjustEvent, error)
	AdjustEvents(ctx context.Context, code string) ([]AdjustEvent, error)
}
