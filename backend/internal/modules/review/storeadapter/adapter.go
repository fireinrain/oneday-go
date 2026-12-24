// Package storeadapter 把共享 store.Store 适配为 modules/review 定义的 Repository。
//
// 这样 review.Service 只依赖自己的小接口，不依赖整个 *store.Store；
// 适配器位于独立子包，review 主包本身不导入 store，store 也不导入业务模块。
package storeadapter

import (
	"context"
	"fmt"

	"github.com/fireinrain/oneday-go/backend/internal/modules/review"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Source 是适配器需要的最小数据源能力。
// *store.Store 以及各业务模块定义的 Store 小接口（只要包含这三个方法）都满足。
type Source interface {
	PoolDates(ctx context.Context) ([]string, error)
	GetPool(ctx context.Context, kind store.PoolKind, start, end string) ([]map[string]any, error)
	MarketAmountRange(ctx context.Context, start, end string) (map[string]store.MarketAmount, error)
}

// Repo 是基于 Source 的 review.Repository 实现。
type Repo struct {
	st Source
}

// New 创建基于 *store.Store 的适配器。
func New(st *store.Store) *Repo { return &Repo{st: st} }

// NewFromSource 创建基于窄接口 Source 的适配器（供其它业务模块的 Store 小接口使用）。
func NewFromSource(src Source) *Repo { return &Repo{st: src} }

var _ review.Repository = (*Repo)(nil)

// PoolDates 返回有涨停池数据的交易日（升序）。
func (r *Repo) PoolDates(ctx context.Context) ([]string, error) {
	return r.st.PoolDates(ctx)
}

// PoolRows 返回 [start, end] 区间某个池的记录。
func (r *Repo) PoolRows(ctx context.Context, kind review.PoolKind, start, end string) ([]review.PoolStock, error) {
	var k store.PoolKind
	switch kind {
	case review.PoolLimitUp:
		k = store.PoolLimitUp
	case review.PoolBreak:
		k = store.PoolBreak
	case review.PoolLimitDown:
		k = store.PoolLimitDown
	default:
		return nil, fmt.Errorf("未知的池类型 %q", kind)
	}
	rows, err := r.st.GetPool(ctx, k, start, end)
	if err != nil {
		return nil, err
	}
	out := make([]review.PoolStock, 0, len(rows))
	for _, row := range rows {
		out = append(out, review.PoolStock(row))
	}
	return out, nil
}

// MarketAmounts 返回 [start, end] 区间按日期的两市成交额。
func (r *Repo) MarketAmounts(ctx context.Context, start, end string) (map[string]review.MarketAmount, error) {
	rows, err := r.st.MarketAmountRange(ctx, start, end)
	if err != nil {
		return nil, err
	}
	out := make(map[string]review.MarketAmount, len(rows))
	for date, a := range rows {
		out[date] = review.MarketAmount{TotalAmount: a.TotalAmount}
	}
	return out, nil
}
