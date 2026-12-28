// Package klinefill 按需补齐个股日线（覆盖不足时从行情源增量拉取并落库）。
package klinefill

import (
	"context"
	"errors"
	"log/slog"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// FactorEnsurer 在补线/查询时确保复权因子已同步（失败不阻断 K 线返回）。
type FactorEnsurer interface {
	EnsureCode(ctx context.Context, code string) error
}

// Ensurer 负责按需补齐日线。
type Ensurer struct {
	store   *store.Store
	src     marketdata.KlineRangeProvider
	factors FactorEnsurer
}

// New 创建补线器；src 可为 nil（此时 Ensure 返回错误）。
func New(st *store.Store, src marketdata.KlineRangeProvider) *Ensurer {
	return &Ensurer{store: st, src: src}
}

// WithFactors 注入复权因子同步器：补线或命中缓存时都会顺带确保因子最新。
func (e *Ensurer) WithFactors(f FactorEnsurer) *Ensurer {
	e.factors = f
	return e
}

func (e *Ensurer) ensureFactors(ctx context.Context, code string) {
	if e == nil || e.factors == nil {
		return
	}
	if err := e.factors.EnsureCode(ctx, code); err != nil {
		slog.Default().Warn("日线补全: 复权因子同步失败", "code", code, "error", err)
	}
}

// Ensure 确保 [start, end] 的日线已入库。
// 本地最新日期已覆盖 end 时直接返回；否则从数据源拉取并幂等写入。
func (e *Ensurer) Ensure(ctx context.Context, code, start, end string) error {
	if stockcode.IsExcludedCode(code) {
		return errors.New("已按规则排除北交所/北证/新三板股票")
	}
	if e == nil || e.store == nil {
		return errors.New("日线补全未配置")
	}
	if e.src == nil {
		return errors.New("日线数据源未配置")
	}
	latest, err := e.store.LatestKline(ctx, code)
	if err == nil && latest != nil && dbval.AsString(latest["date"]) >= end {
		e.ensureFactors(ctx, code)
		return nil
	}
	return e.fetch(ctx, code, start, end)
}

// Refetch 无视本地最新日期，重新拉取 [start, end] 并幂等写入。
// 用于发现中间空洞等「最新日期已覆盖但数据不完整」的情况。
func (e *Ensurer) Refetch(ctx context.Context, code, start, end string) error {
	if stockcode.IsExcludedCode(code) {
		return errors.New("已按规则排除北交所/北证/新三板股票")
	}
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
	if _, err = e.store.SaveDailyKline(ctx, Rows(code, bars)); err != nil {
		return err
	}
	e.ensureFactors(ctx, code)
	return nil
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
