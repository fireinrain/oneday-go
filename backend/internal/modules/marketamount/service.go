// Package marketamount 抓取并补齐两市成交额。
//
// 降级链与原 Python 实现一致（交易所官方源暂未迁移）：
//  1. 腾讯当日收盘行情（带日期/时间戳校验）；
//  2. 东方财富指数日线 f57。
//
// 两市各自独立降级；只有两市都拿不到才算失败。
package marketamount

import (
	"context"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata"
	"github.com/fireinrain/fight-for-stock/backend/internal/store"
)

// TencentFetcher 返回腾讯源的两市成交额。
type TencentFetcher func(ctx context.Context, date string) (marketdata.MarketAmount, error)

// EastmoneyFetcher 返回东财源单个指数的成交额（亿元）。
type EastmoneyFetcher func(ctx context.Context, date, secid string) (*float64, error)

// IndexAmountFetcher 返回 tdx 等第三源的指数成交额（亿元）。
type IndexAmountFetcher func(ctx context.Context, date, symbol string) (*float64, error)

// OfficialFetcher 返回交易所官方成交额（亿元）。market 为 sh / sz。
type OfficialFetcher func(ctx context.Context, date, market string) (*float64, error)

// Service 负责成交额抓取、落库与补抓。
type Service struct {
	store       *store.Store
	tencent     TencentFetcher
	eastmoney   EastmoneyFetcher
	indexAmount IndexAmountFetcher
	official    OfficialFetcher
}

// WithOfficialFetcher 注入交易所官方成交额（最后的降级源）。
func (s *Service) WithOfficialFetcher(f OfficialFetcher) *Service {
	s.official = f
	return s
}

// NewService 创建服务；fetcher 可为 nil（测试或未配置时）。
func NewService(st *store.Store, tx TencentFetcher, em EastmoneyFetcher, idx IndexAmountFetcher) *Service {
	return &Service{store: st, tencent: tx, eastmoney: em, indexAmount: idx}
}

// Fetch 抓取某日两市成交额：腾讯优先，缺失的市场退东财。
func (s *Service) Fetch(ctx context.Context, date string) (marketdata.MarketAmount, error) {
	var out marketdata.MarketAmount
	if s.tencent != nil {
		if tx, err := s.tencent(ctx, date); err == nil {
			out = tx
		}
	}
	for _, item := range []struct {
		dst    **float64
		secid  string
		symbol string
		market string
	}{
		{&out.SH, "1.000001", "sh000001", "sh"},
		{&out.SZ, "0.399001", "sz399106", "sz"},
	} {
		if *item.dst != nil {
			continue
		}
		if s.eastmoney != nil {
			if v, err := s.eastmoney(ctx, date, item.secid); err == nil && v != nil {
				*item.dst = v
				continue
			}
		}
		if s.indexAmount != nil {
			if v, err := s.indexAmount(ctx, date, item.symbol); err == nil && v != nil {
				*item.dst = v
				continue
			}
		}
		// 最后降级：交易所官方口径。
		if s.official != nil {
			if v, err := s.official(ctx, date, item.market); err == nil && v != nil {
				*item.dst = v
			}
		}
	}
	return out, nil
}

// Ensure 保证某日成交额已落库。
//
// 返回状态：cached（已有 total）、ok（已保存）、failed（两市都拿不到）。
func (s *Service) Ensure(ctx context.Context, date string) (string, error) {
	existing, err := s.store.MarketAmountRange(ctx, date, date)
	if err != nil {
		return "", err
	}
	if a, ok := existing[date]; ok && a.TotalAmount != nil {
		return "cached", nil
	}

	res, err := s.Fetch(ctx, date)
	if err != nil {
		return "", err
	}
	if res.SH == nil && res.SZ == nil {
		return "failed", nil
	}
	if err := s.store.SaveMarketAmount(ctx, date, res.SH, res.SZ); err != nil {
		return "", err
	}
	return "ok", nil
}

// Backfill 补齐最近 days 个交易日缺失的成交额（自愈、幂等）。
func (s *Service) Backfill(ctx context.Context, days int) (filled, failed []string, err error) {
	dates, err := s.store.PoolDates(ctx)
	if err != nil {
		return nil, nil, err
	}
	if days > 0 && len(dates) > days {
		dates = dates[len(dates)-days:]
	}
	for _, d := range dates {
		existing, err := s.store.MarketAmountRange(ctx, d, d)
		if err != nil {
			return filled, failed, err
		}
		if a, ok := existing[d]; ok && a.TotalAmount != nil {
			continue
		}
		res, err := s.Fetch(ctx, d)
		if err != nil || (res.SH == nil && res.SZ == nil) {
			failed = append(failed, d)
			continue
		}
		if err := s.store.SaveMarketAmount(ctx, d, res.SH, res.SZ); err != nil {
			failed = append(failed, d)
			continue
		}
		filled = append(filled, d)
	}
	return filled, failed, nil
}
