package nationaltm

import (
	"context"
	"math"
	"math/rand"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

var mockHolders = []string{
	"中央汇金资产管理有限责任公司", "中国证券金融股份有限公司",
	"全国社保基金一一一组合", "全国社保基金四九组合",
	"基本养老保险基金一六零三组合", "基本养老保险基金一零零二组合",
	"国新投资有限公司", "国家集成电路产业投资基金",
}

var mockStocks = []struct{ Code, Name string }{
	{"600000", "浦发银行"}, {"601398", "工商银行"}, {"601288", "农业银行"},
	{"601939", "建设银行"}, {"601857", "中国石油"}, {"600028", "中国石化"},
	{"600036", "招商银行"}, {"601318", "中国平安"}, {"600519", "贵州茅台"},
	{"000001", "平安银行"}, {"000858", "五粮液"}, {"000333", "美的集团"},
	{"300750", "宁德时代"}, {"688599", "天合光能"}, {"600900", "长江电力"},
}

// GenerateTestData 生成合成数据（股东/日K/基本面）并重跑分析，无需网络。
func (s *Service) GenerateTestData(ctx context.Context) (map[string]any, error) {
	rng := rand.New(rand.NewSource(s.now().UnixNano()))
	today := s.now().In(timeutil.CN)
	codes := make([]string, 0, len(mockStocks))
	for _, st := range mockStocks {
		codes = append(codes, st.Code)
	}

	shareholders := mockShareholders(rng, codes)
	if _, err := s.store.UpsertNTShareholders(ctx, shareholders); err != nil {
		return nil, err
	}
	klines := mockMarketData(rng, codes, today)
	if _, err := s.store.UpsertNTMarketData(ctx, klines); err != nil {
		return nil, err
	}
	fundamentals := mockFundamentals(rng, codes, today)
	if _, err := s.store.UpsertNTFundamentals(ctx, fundamentals); err != nil {
		return nil, err
	}
	if _, err := s.RunAnalysis(ctx); err != nil {
		return nil, err
	}
	return map[string]any{
		"date": today.Format(timeutil.DateLayout), "mode": "test",
		"stock_count": len(codes), "shareholder_rows": len(shareholders),
		"kline_rows": len(klines), "fund_rows": len(fundamentals),
	}, nil
}

func mockShareholders(rng *rand.Rand, codes []string) []map[string]any {
	periods := []string{"20241231", "20250331", "20250630", "20250930", "20251231"}
	annMap := map[string]string{
		"20241231": "20250328", "20250331": "20250425",
		"20250630": "20250728", "20250930": "20251025", "20251231": "20260327",
	}
	rows := make([]map[string]any, 0, 128)
	limit := len(codes)
	if limit > 12 {
		limit = 12
	}
	for _, code := range codes[:limit] {
		n := rng.Intn(min(4, len(mockHolders))) + 1
		perm := rng.Perm(len(mockHolders))[:n]
		for _, pi := range perm {
			holder := mockHolders[pi]
			prevHold := 0.0
			for _, period := range periods {
				hold := math.Round((100+rng.Float64()*4900)*100) / 100
				chg := math.Round(hold*100) / 100
				if prevHold > 0 {
					chg = math.Round((hold-prevHold)*100) / 100
				}
				ratio := math.Round(hold/(50000+rng.Float64()*150000)*100*10000) / 10000
				rank := rng.Intn(10) + 1
				for _, reportType := range []string{"TOP10", "TOP10_FLOAT"} {
					rows = append(rows, map[string]any{
						"ts_code": code, "ann_date": annMap[period], "end_date": period,
						"report_type": reportType, "holder_name": holder,
						"hold_amount": hold, "hold_ratio": ratio, "chg_amount": chg, "rank": rank,
					})
				}
				prevHold = hold
			}
		}
	}
	return rows
}

func mockMarketData(rng *rand.Rand, codes []string, today time.Time) []map[string]any {
	rows := make([]map[string]any, 0, 12000)
	end := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, timeutil.CN)
	for _, code := range codes {
		base := math.Round((5+rng.Float64()*45)*100) / 100
		for d := end.AddDate(-3, 0, 0); d.Before(end); d = d.AddDate(0, 0, 1) {
			if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
				continue
			}
			change := rng.Float64()*0.1 - 0.05
			o := math.Round(base*(1+rng.Float64()*0.04-0.02)*100) / 100
			c := math.Round(base*(1+change)*100) / 100
			h := math.Round(math.Max(o, c)*(1+rng.Float64()*0.02)*100) / 100
			l := math.Round(math.Min(o, c)*(1-rng.Float64()*0.02)*100) / 100
			vol := math.Round(rng.Float64()*99e6 + 1e6)
			amt := math.Round(vol * (8 + rng.Float64()*7))
			rows = append(rows, map[string]any{
				"ts_code": code, "trade_date": d.Format(timeutil.DateLayout),
				"open": o, "close": c, "high": h, "low": l, "volume": vol, "amount": amt,
			})
			base = c
		}
	}
	return rows
}

func mockFundamentals(rng *rand.Rand, codes []string, today time.Time) []map[string]any {
	rows := make([]map[string]any, 0, len(codes))
	updateDate := today.Format(timeutil.DateLayout)
	for _, code := range codes {
		rows = append(rows, map[string]any{
			"ts_code": code, "curr_price": math.Round((5+rng.Float64()*75)*100) / 100,
			"total_mv": math.Round((1e9 + rng.Float64()*1e12)), "pe_ttm": math.Round((5+rng.Float64()*45)*100) / 100,
			"pe_dyn": math.Round((5+rng.Float64()*45)*100) / 100, "pb": math.Round((0.5+rng.Float64()*4.5)*100) / 100,
			"roe": math.Round((5+rng.Float64()*20)*100) / 100, "revenue_growth": math.Round((rng.Float64()*70-20)*100) / 100,
			"net_profit_growth": math.Round((rng.Float64()*90-30)*100) / 100, "gross_margin": math.Round((10+rng.Float64()*50)*100) / 100,
			"net_margin": math.Round((5+rng.Float64()*25)*100) / 100, "div_rate": math.Round(rng.Float64()*5*100) / 100,
			"update_date": updateDate,
		})
	}
	return rows
}
