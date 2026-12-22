package nationaltm

import (
	"context"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/dbval"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// KlineBar 是同步所需的日线字段。
type KlineBar struct {
	Date                   string
	Open, High, Low, Close float64
	Volume, Amount         float64
}

// KlineBarFetcher 拉取某票区间日线。
type KlineBarFetcher func(ctx context.Context, code, start, end string) ([]KlineBar, error)

// SpotQuote 是基本面同步所需的行情字段（缺失为 nil）。
type SpotQuote struct {
	Price   *float64
	TotalMV *float64
	FloatMV *float64
	PE      *float64
	PB      *float64
}

// SpotFetcher 批量获取行情。
type SpotFetcher func(ctx context.Context, codes []string) (map[string]SpotQuote, error)

// WithKlineFetcher 注入日线抓取器。
func (s *Service) WithKlineFetcher(f KlineBarFetcher) *Service {
	s.fetchKlines = f
	return s
}

// WithSpotFetcher 注入行情抓取器。
func (s *Service) WithSpotFetcher(f SpotFetcher) *Service {
	s.fetchQuotes = f
	return s
}

// SyncAll 全量同步：股东 → 日线 → 基本面 → 分析引擎。
func (s *Service) SyncAll(ctx context.Context) (map[string]any, error) {
	now := s.now().In(timeutil.CN)
	codes, err := s.store.StockCodes(ctx)
	if err != nil {
		return nil, err
	}
	ntHit, err := s.syncShareholders(ctx, codes)
	if err != nil {
		return nil, err
	}
	target, err := s.store.NTTargetCodesFromShareholders(ctx)
	if err != nil {
		return nil, err
	}
	klineOK, err := s.syncMarketData(ctx, target)
	if err != nil {
		return nil, err
	}
	fundOK, err := s.syncFundamentals(ctx, target)
	if err != nil {
		return nil, err
	}
	if _, err := s.RunAnalysis(ctx); err != nil {
		return nil, err
	}
	return map[string]any{
		"date": now.Format(timeutil.DateLayout), "target_codes": len(codes),
		"nt_hit": ntHit, "kline_ok": klineOK, "fund_ok": fundOK,
	}, nil
}

// SyncIncremental 增量同步：不重抓股东，只更新日线/基本面并重跑分析。
func (s *Service) SyncIncremental(ctx context.Context) (map[string]any, error) {
	target, err := s.store.NTTargetCodesFromShareholders(ctx)
	if err != nil {
		return nil, err
	}
	if len(target) == 0 {
		return map[string]any{"skipped": true, "reason": "无国家队持仓股票"}, nil
	}
	klineOK, err := s.syncMarketData(ctx, target)
	if err != nil {
		return nil, err
	}
	fundOK, err := s.syncFundamentals(ctx, target)
	if err != nil {
		return nil, err
	}
	if _, err := s.RunAnalysis(ctx); err != nil {
		return nil, err
	}
	return map[string]any{
		"date":     s.now().In(timeutil.CN).Format(timeutil.DateLayout),
		"kline_ok": klineOK, "fund_ok": fundOK, "total_codes": len(target),
	}, nil
}

// syncShareholders 逐票抓取股东数据并写入；返回命中的股票数。
func (s *Service) syncShareholders(ctx context.Context, codes []string) (int, error) {
	if s.fetchHolders == nil {
		return 0, nil
	}
	hit := 0
	for _, code := range codes {
		rows, err := s.fetchHolders(ctx, Secucode(code))
		if err != nil || len(rows) == 0 {
			continue
		}
		mapped := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			holder := dbval.AsString(r["HOLDER_NAME"])
			endDate := dbval.AsString(r["END_DATE"])
			if holder == "" || endDate == "" {
				continue
			}
			reportType := dbval.AsString(r["_report_type"])
			if reportType == "" {
				reportType = "TOP10"
			}
			mapped = append(mapped, map[string]any{
				"ts_code": code, "end_date": endDate, "report_type": reportType,
				"holder_name": holder,
				"hold_amount": numOrNil(r["HOLD_NUM"]),
				"hold_ratio":  numOrNil(r["HOLD_RATIO"]),
				"chg_amount":  numOrNil(r["HOLD_NUM_CHANGE"]),
			})
		}
		if len(mapped) == 0 {
			continue
		}
		if _, err := s.store.UpsertNTShareholders(ctx, mapped); err != nil {
			continue
		}
		hit++
	}
	return hit, nil
}

// syncMarketData 为每票拉取近 400 天日线并写入；返回成功的股票数。
func (s *Service) syncMarketData(ctx context.Context, codes []string) (int, error) {
	if s.fetchKlines == nil {
		return 0, nil
	}
	now := s.now().In(timeutil.CN)
	end := now.Format(timeutil.DateLayout)
	start := now.AddDate(0, 0, -400).Format(timeutil.DateLayout)

	ok := 0
	for _, code := range codes {
		bars, err := s.fetchKlines(ctx, code, start, end)
		if err != nil || len(bars) == 0 {
			continue
		}
		rows := make([]map[string]any, 0, len(bars))
		for _, b := range bars {
			rows = append(rows, map[string]any{
				"ts_code": code, "trade_date": b.Date,
				"open": b.Open, "close": b.Close, "high": b.High, "low": b.Low,
				"volume": b.Volume, "amount": b.Amount,
			})
		}
		if _, err := s.store.UpsertNTMarketData(ctx, rows); err != nil {
			continue
		}
		ok++
	}
	return ok, nil
}

// syncFundamentals 批量获取行情并写入基本面；返回写入行数。
func (s *Service) syncFundamentals(ctx context.Context, codes []string) (int, error) {
	if s.fetchQuotes == nil {
		return 0, nil
	}
	quotes, err := s.fetchQuotes(ctx, codes)
	if err != nil {
		return 0, nil
	}
	today := s.now().In(timeutil.CN).Format(timeutil.DateLayout)
	rows := make([]map[string]any, 0, len(quotes))
	for code, q := range quotes {
		totalMV := q.TotalMV
		if totalMV == nil {
			totalMV = q.FloatMV
		}
		rows = append(rows, map[string]any{
			"ts_code": code, "curr_price": q.Price, "total_mv": totalMV,
			"pe_ttm": q.PE, "pe_dyn": q.PE, "pb": q.PB, "update_date": today,
		})
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return s.store.UpsertNTFundamentals(ctx, rows)
}

func numOrNil(v any) any {
	if f := dbval.AsFloat(v); f != nil {
		return *f
	}
	return nil
}
