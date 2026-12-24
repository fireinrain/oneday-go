package review

import (
	"context"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
)

// PoolKind 是复盘使用的池数据类型。
type PoolKind string

const (
	// PoolLimitUp 是涨停池。
	PoolLimitUp PoolKind = "limit_up"
	// PoolBreak 是炸板池。
	PoolBreak PoolKind = "break"
	// PoolLimitDown 是跌停池。
	PoolLimitDown PoolKind = "limit_down"
)

// PoolStock 是池中的一条记录（来自数据库的原始列）。
//
// 复盘接口沿用原 Python `dict(row)` 的透传语义：返回全部列、保留 NULL 与字段名，
// 因此底层仍以 map 承载动态列；这里提供命名访问器，避免业务代码里散布字符串魔法。
// JSON 序列化结果与裸 map 完全一致。
type PoolStock map[string]any

// Code 返回证券代码。
func (p PoolStock) Code() string { return dbval.String(p, "code") }

// Name 返回证券简称。
func (p PoolStock) Name() string { return dbval.String(p, "name") }

// Industry 返回所属行业。
func (p PoolStock) Industry() string { return dbval.String(p, "industry") }

// Consecutive 返回连板数（缺失或 0 时为 1）。
func (p PoolStock) Consecutive() int {
	n := dbval.Int(p, "consecutive")
	if n == 0 {
		return 1
	}
	return n
}

// MarketAmount 是某交易日的两市成交额（总成交额可空）。
type MarketAmount struct {
	TotalAmount *float64
}

// Repository 是 Review 用例真正需要的数据访问能力（由消费方定义）。
// 具体实现可以是 store adapter，也可以是测试用的 Fake。
type Repository interface {
	// PoolDates 返回有涨停池数据的交易日（升序）。
	PoolDates(ctx context.Context) ([]string, error)
	// PoolRows 返回 [start, end] 区间某个池的记录。
	PoolRows(ctx context.Context, kind PoolKind, start, end string) ([]PoolStock, error)
	// MarketAmounts 返回 [start, end] 区间按日期的两市成交额。
	MarketAmounts(ctx context.Context, start, end string) (map[string]MarketAmount, error)
}
