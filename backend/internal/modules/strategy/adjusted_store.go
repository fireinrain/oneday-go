package strategy

import (
	"context"
	"sync"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
)

// adjustedStore 为策略信号计算提供前复权日线序列。
//
// 原始 daily_kline 保持不复权；策略内部的 MA、区间涨幅、回撤、量价形态等
// 统一使用以“该次查询最后一日”为基准的前复权序列，避免除权日造成假跳空。
// 同时保留每天的真实涨跌幅 day_pct（原始收盘 / 除权参考昨收 - 1），供涨停/
// 跌停阈值判断使用，避免现金分红的仿射变换影响历史涨跌停识别。
//
// 事件缓存只在单次 RunStrategy 调用期间复用，不跨请求共享。
type adjustedStore struct {
	Store
	mu     sync.Mutex
	events map[string][]klineadjust.Event
}

func newAdjustedStore(st Store) Store {
	return &adjustedStore{Store: st, events: make(map[string][]klineadjust.Event)}
}

func (a *adjustedStore) loadEvents(ctx context.Context, codes []string) (map[string][]klineadjust.Event, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	missing := make([]string, 0)
	for _, code := range codes {
		if _, ok := a.events[code]; !ok {
			missing = append(missing, code)
		}
	}
	if len(missing) > 0 {
		got, err := a.Store.AdjustEventsMany(ctx, missing)
		if err != nil {
			return nil, err
		}
		for _, code := range missing {
			a.events[code] = got[code]
		}
	}
	out := make(map[string][]klineadjust.Event, len(codes))
	for _, code := range codes {
		out[code] = a.events[code]
	}
	return out, nil
}

func (a *adjustedStore) KlineRange(ctx context.Context, code string, start string, end string) ([]map[string]any, error) {
	rows, err := a.Store.KlineRange(ctx, code, start, end)
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	ev, err := a.loadEvents(ctx, []string{code})
	if err != nil {
		return nil, err
	}
	return adjustStrategyRows(rows, ev[code]), nil
}

func (a *adjustedStore) KlineSeriesMany(ctx context.Context, codes []string, start string, end string) (map[string][]map[string]any, error) {
	out, err := a.Store.KlineSeriesMany(ctx, codes, start, end)
	if err != nil || len(out) == 0 {
		return out, err
	}
	withRows := make([]string, 0, len(out))
	for code, rows := range out {
		if len(rows) > 0 {
			withRows = append(withRows, code)
		}
	}
	ev, err := a.loadEvents(ctx, withRows)
	if err != nil {
		return nil, err
	}
	res := make(map[string][]map[string]any, len(out))
	for code, rows := range out {
		res[code] = adjustStrategyRows(rows, ev[code])
	}
	return res, nil
}

// adjustStrategyRows 返回策略使用的前复权副本，并补充 vwap / day_pct。
func adjustStrategyRows(rows []map[string]any, events []klineadjust.Event) []map[string]any {
	if len(rows) == 0 {
		return rows
	}
	anchor := ""
	for _, r := range rows {
		if d := dbval.String(r, "date"); d > anchor {
			anchor = d
		}
	}
	withRef := klineadjust.WithReferenceClose(rows, events)
	for i, r := range withRef {
		date := dbval.String(r, "date")
		if i > 0 {
			if c := dbval.Float(r, "close"); c != nil {
				if pc := dbval.Float(r, "pre_close"); pc != nil && *pc > 0 {
					r["day_pct"] = numutil.Round((*c / *pc - 1)*100, 3)
				}
			}
		}
		// VWAP 与 OHLC 同属价格口径，随价格一起换算到前复权基准。
		if dbval.Float(r, "vwap") == nil && date != "" {
			if amount := dbval.Float(r, "amount"); amount != nil {
				if vol := dbval.Float(r, "volume"); vol != nil && *vol > 0 {
					r["vwap"] = *amount / *vol
				}
			}
		}
	}
	return klineadjust.AdjustRows(withRef, events, "qfq", anchor)
}

// dayPctOf 返回策略日线的真实单日涨跌幅（%）。缺省时回退到给定收盘价计算。
func dayPctOf(row map[string]any, curClose, prevClose float64) float64 {
	if v := dbval.Float(row, "day_pct"); v != nil {
		return *v
	}
	if prevClose != 0 {
		return (curClose/prevClose - 1) * 100
	}
	return 0
}
