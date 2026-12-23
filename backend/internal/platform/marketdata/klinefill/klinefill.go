// Package klinefill 按需补齐个股日线（覆盖不足时从行情源增量拉取并落库）。
package klinefill

import (
	"context"
	"errors"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
)

// Ensurer 负责按需补齐日线。
type Ensurer struct {
	store *store.Store
	src   marketdata.KlineRangeProvider
}

// New 创建补线器；src 可为 nil（此时 Ensure 返回错误）。
func New(st *store.Store, src marketdata.KlineRangeProvider) *Ensurer {
	return &Ensurer{store: st, src: src}
}

// Ensure 确保 [start, end] 的日线已入库。
// 本地最新日期已覆盖 end 时直接返回；否则从数据源拉取并幂等写入。
func (e *Ensurer) Ensure(ctx context.Context, code, start, end string) error {
	if e == nil || e.store == nil {
		return errors.New("日线补全未配置")
	}
	if e.src == nil {
		return errors.New("日线数据源未配置")
	}
	latest, err := e.store.LatestKline(ctx, code)
	if err == nil && latest != nil && dbval.AsString(latest["date"]) >= end {
		return nil
	}
	return e.fetch(ctx, code, start, end)
}

// Refetch 无视本地最新日期，重新拉取 [start, end] 并幂等写入。
// 用于发现中间空洞等「最新日期已覆盖但数据不完整」的情况。
func (e *Ensurer) Refetch(ctx context.Context, code, start, end string) error {
	if e == nil || e.store == nil {
		return errors.New("日线补全未配置")
	}
	if e.src == nil {
		return errors.New("日线数据源未配置")
	}
	return e.fetch(ctx, code, start, end)
}

func (e *Ensurer) fetch(ctx context.Context, code, start, end string) error {
	bars, err := e.src.DailyKlineRange(ctx, code, start, end)
	if err != nil {
		return err
	}
	if len(bars) == 0 {
		return nil
	}
	_, err = e.store.SaveDailyKline(ctx, Rows(code, bars))
	return err
}

// Rows 把行情转换为 daily_kline 行（供补线与按年回补共用）。
func Rows(code string, bars []marketdata.DailyBar) []map[string]any {
	rows := make([]map[string]any, 0, len(bars))
	for _, b := range bars {
		rows = append(rows, map[string]any{
			"code": code, "date": b.Time.In(timeutil.CN).Format(timeutil.DateLayout),
			"open": b.Open, "high": b.High, "low": b.Low, "close": b.Close,
			"volume": b.Volume, "amount": b.Amount,
		})
	}
	return rows
}
