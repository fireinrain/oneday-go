package hithink

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHotStockList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-api-key") != "test-key" {
			t.Errorf("X-api-key = %q", r.Header.Get("X-api-key"))
		}
		if r.URL.Path != "/api/a-share/special-data/hot-stock-list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("period") != "hour" || r.URL.Query().Get("limit") != "5" {
			t.Errorf("params = %v", r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","request_id":"x","data":{
			"timestamp":1748102400000,
			"item":[{"thscode":"603822.SH","ticker":"603822","name":"嘉澳环保","rank":1,"heat":"1941909","rank_change":7,"rank_trend":"up"}]
		}}`))
	}))
	defer srv.Close()

	c := New("test-key", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.HotStockList(context.Background(), "hour", 5)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1748102400000 || len(items) != 1 {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
	it := items[0]
	if it.Ticker != "603822" || it.Name != "嘉澳环保" || it.Rank != 1 || it.RankChange != 7 || it.Heat != "1941909" {
		t.Fatalf("item = %+v", it)
	}
}

func TestAnomalyAnalysis(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("begin_date") != "2026-12-03" || r.URL.Query().Get("end_date") != "2026-12-05" {
			t.Errorf("params = %v", r.URL.Query())
		}
		if r.URL.Query().Get("thscode") != "300033.SZ" {
			t.Errorf("thscode = %s", r.URL.Query().Get("thscode"))
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"was_truncated":false,"items":[
			{"analysis_id":"1","domain":"A_SHARE","analysis_content":"异动原因","key_word_list":["a","b"],
			 "anomaly_type":null,"tag_code":"SHARP_RISE","tag_name":"大涨","link_url":"https://x",
			 "create_time":1796218442659,"last_anomaly_time":1796218440051,"first_publish_time":1796222223390}
		]}}`))
	}))
	defer srv.Close()

	c := New("test-key", time.Second)
	c.baseURL = srv.URL
	items, truncated, err := c.AnomalyAnalysis(context.Background(), "2026-12-03", "2026-12-05", "300033.SZ")
	if err != nil {
		t.Fatal(err)
	}
	if truncated || len(items) != 1 {
		t.Fatalf("items = %v truncated=%v", items, truncated)
	}
	it := items[0]
	if it.TagName != "大涨" || len(it.KeyWordList) != 2 || it.LastAnomalyTime != 1796218440051 {
		t.Fatalf("item = %+v", it)
	}
}

func TestErrors(t *testing.T) {
	// 未配置 API Key。
	if _, _, err := New("", time.Second).HotStockList(context.Background(), "day", 1); err == nil {
		t.Fatal("未配置 key 应报错")
	}

	// 429 限流。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":4001,"message":"rate_limited","data":null}`))
	}))
	defer srv.Close()
	c := New("k", time.Second)
	c.baseURL = srv.URL
	_, _, err := c.HotStockList(context.Background(), "day", 1)
	var apiErr *Error
	if !errors.As(err, &apiErr) || !apiErr.RateLimited() || apiErr.Code != 4001 {
		t.Fatalf("err = %v", err)
	}
}

func TestTickersSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/meta/tickers/search" {
			t.Errorf("path = %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("q") != "平安" || q.Get("exchange") != "SSE" || q.Get("asset_type") != "a-share" || q.Get("limit") != "50" {
			t.Errorf("params = %v", q)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"timestamp":1716105600000,
			"item":[{"thscode":"601318.SH","ticker":"601318","name":"中国平安","exchange":"SH","extra":"ignored"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.TickersSearch(context.Background(), "平安", "SSE", "a-share", 100)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1716105600000 || len(items) != 1 || items[0].THSCode != "601318.SH" || items[0].Name != "中国平安" {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
}

func TestTickersList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/meta/tickers/list" || q.Get("asset_type") != "fund-etf,fund-lof" ||
			q.Get("limit") != "1000" || q.Get("offset") != "500" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1,"item":[
			{"thscode":"510300.SH","ticker":"510300","name":"沪深300ETF","exchange":"SH"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, _, err := c.TickersList(context.Background(), "fund-etf,fund-lof", 20000, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Ticker != "510300" {
		t.Fatalf("items = %v", items)
	}
}

func TestTradingDays(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/calendar/trading-days" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1748275200000,"item":[
			{"date_ms":1747929600000,"date":"20250523"},
			{"date_ms":1748188800000,"date":"20250526"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	days, ts, err := c.TradingDays(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1748275200000 || len(days) != 2 || days[0].Date != "20250523" || days[1].DateMS != 1748188800000 {
		t.Fatalf("days = %v ts=%d", days, ts)
	}
}

func TestPriceSnapshots(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/prices/snapshot" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("thscodes"); got != "600519.SH,000001.SZ" {
			t.Errorf("thscodes = %s", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1784275991000,"total":2,"item":[
			{"thscode":"600519.SH","ticker":"600519","volume":3098875,"turnover":3937375200,
			 "last_price":1277.8,"price_change":21.8,"price_change_ratio_pct":1.735669,
			 "open_price":1252.08,"high_price":1282,"low_price":1250.21,"prev_price":1256}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, total, ts, err := c.PriceSnapshots(context.Background(), []string{"600519.SH", "000001.SZ"}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || ts == nil || *ts != 1784275991000 || len(items) != 1 {
		t.Fatalf("items=%v total=%d ts=%v", items, total, ts)
	}
	it := items[0]
	if it.LastPrice != 1277.8 || it.PrevPrice != 1256 || it.Volume != 3098875 || it.PriceChangeRatioPct != 1.735669 {
		t.Fatalf("item = %+v", it)
	}
}

func TestValuationSnapshots(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/valuations/snapshot" ||
			r.URL.Query().Get("thscodes") != "600519.SH,000001.SZ" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1784736000000,"total":2,"item":[
			{"thscode":"600519.SH","ticker":"600519","name":"贵州茅台","pe_ttm":21.3567,
			 "pe_mrq":20.8841,"pb_mrq":7.1532,"ps_ttm":10.3284,"pcf_ttm":19.7716},
			{"thscode":"000001.SZ","ticker":"000001","name":null,"pe_ttm":null,
			 "pe_mrq":null,"pb_mrq":null,"ps_ttm":null,"pcf_ttm":null}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, total, _, err := c.ValuationSnapshots(context.Background(), []string{"600519.SH", "000001.SZ"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("items = %v", items)
	}
	if items[0].Name == nil || *items[0].Name != "贵州茅台" || items[0].PETTM == nil || *items[0].PETTM != 21.3567 {
		t.Fatalf("item0 = %+v", items[0])
	}
	if items[1].Name != nil || items[1].PETTM != nil {
		t.Fatalf("null 字段应保持 nil: %+v", items[1])
	}

	// thscodes 必填。
	if _, _, _, err := c.ValuationSnapshots(context.Background(), nil); err == nil {
		t.Fatal("空 thscodes 应报错")
	}
}

func TestHotStockHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/hot-stock-list-history" || r.URL.Query().Get("date") != "2026-06-21" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"date":"2026-06-21","date_ms":1781971200000,
			"item":[{"thscode":"000725.SZ","ticker":"000725","name":"京东方A","rank":1}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, date, ms, err := c.HotStockHistory(context.Background(), "2026-06-21")
	if err != nil {
		t.Fatal(err)
	}
	if date != "2026-06-21" || ms != 1781971200000 || len(items) != 1 || items[0].Name != "京东方A" || items[0].Rank != 1 {
		t.Fatalf("items=%v date=%s ms=%d", items, date, ms)
	}
}

func TestHotStockRankTrend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/hot-stock-rank-trend" ||
			q.Get("thscode") != "300034.SZ" || q.Get("start_date") != "2026-06-21" || q.Get("end_date") != "2026-07-01" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1781971200000,"item":[
			{"thscode":"300034.SZ","ticker":"300034","date":"2026-06-21","date_ms":1781971200000,"rank":1740}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	points, ts, err := c.HotStockRankTrend(context.Background(), "300034.SZ", "2026-06-21", "2026-07-01")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1781971200000 || len(points) != 1 || points[0].Rank != 1740 || points[0].Ticker != "300034" {
		t.Fatalf("points=%v ts=%d", points, ts)
	}
}

func TestFinancialIndicators(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/financials/indicators" || q.Get("thscode") != "300033.SZ" || q.Get("report") != "2025-1" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"thscode":"300033.SZ","report":"2025-1","abilities":[
			{"ability":"growth","indicators":[{"index_id":"total_assets_growth_ratio","value":"-16.0031"}]},
			{"ability":"profitability","indicators":[
				{"index_id":"sale_gross_margin","value":"89.12000000"},
				{"index_id":"earned_interest_multiple","value":null}]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	rep, err := c.FinancialIndicators(context.Background(), "300033.SZ", "2025-1")
	if err != nil {
		t.Fatal(err)
	}
	if rep.THSCode != "300033.SZ" || rep.Report != "2025-1" || len(rep.Abilities) != 2 {
		t.Fatalf("report = %+v", rep)
	}
	if rep.Abilities[0].Ability != "growth" || rep.Abilities[0].Indicators[0].Value == nil ||
		*rep.Abilities[0].Indicators[0].Value != "-16.0031" {
		t.Fatalf("growth = %+v", rep.Abilities[0])
	}
	if rep.Abilities[1].Indicators[1].Value != nil {
		t.Fatalf("null 指标应保持 nil: %+v", rep.Abilities[1].Indicators[1])
	}
}

func TestAuctionOpportunities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/auction-stock-opportunities" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if q.Get("date") != "2026-10-12" || q.Get("warn_types") != "68710" ||
			q.Get("exclude_st") != "true" || q.Get("page") != "1" || q.Get("size") != "20" {
			t.Errorf("params = %v", q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1791957420099,"trade_date":"2026-10-12","mode":"history",
			"item":[{"thscode":"603190.SH","ticker":"603190","name":"亚通精工","warn_type":"68710",
			 "warn_name":"涨停试盘","warn_timestamp":1791767895000,"bid_price":16.03,"bid_change_ratio":0,
			 "bid_amount":137858,"previous_amount":29087826,"bid_volume":8600,"previous_volume":1847020,
			 "explain":"1.0","grade":null,"related_block":null}],
			"pagination":{"page":1,"size":20,"total":33,"has_next":true}}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.AuctionOpportunities(context.Background(), AuctionQuery{
		Date: "2026-10-12", WarnTypes: "68710", ExcludeST: true, Page: 1, Size: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.TradeDate != "2026-10-12" || res.Mode != "history" || res.Pagination.Total != 33 || !res.Pagination.HasNext {
		t.Fatalf("res = %+v", res)
	}
	if len(res.Item) != 1 {
		t.Fatalf("item = %v", res.Item)
	}
	it := res.Item[0]
	if it.Ticker != "603190" || it.WarnType != "68710" || it.WarnName == nil || *it.WarnName != "涨停试盘" ||
		it.BidPrice == nil || *it.BidPrice != 16.03 || it.Grade != nil || it.RelatedBlock != nil {
		t.Fatalf("item = %+v", it)
	}
}

func TestDragonTigerList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/dragon-tiger-list" || q.Get("board_type") != "org" || q.Get("date") != "2026-12-04" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1796313600000,"board_type":"org","trade_date":"2026-12-04",
			"count":2,"stock_count":1,
			"stock_items":[{"thscode":"002407.SZ","ticker":"002407","name":"多氟多",
				"concept_list":[{"name":"锂电池"}],"change":0.0512,"net_value":12345678.5,
				"net_rate":0.0234,"hot_rank":12}],
			"hot_money_items":[]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.DragonTigerList(context.Background(), "org", "2026-12-04")
	if err != nil {
		t.Fatal(err)
	}
	if res.TradeDate != "2026-12-04" || res.BoardType != "org" || res.StockCount != 1 || len(res.StockItems) != 1 {
		t.Fatalf("res = %+v", res)
	}
	it := res.StockItems[0]
	if it.Ticker != "002407" || it.NetValue != 12345678.5 || len(it.ConceptList) != 1 || it.ConceptList[0].Name != "锂电池" || it.HotRank != 12 {
		t.Fatalf("item = %+v", it)
	}
	if res.HotMoneyItems == nil || len(res.HotMoneyItems) != 0 {
		t.Fatalf("hot_money_items = %v", res.HotMoneyItems)
	}
}

func TestLimitUpStatistics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/limit-up-statistics" || r.URL.Query().Get("date") != "2026-12-04" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1796313600000,"trade_date":"2026-12-04",
			"seal_rate":0.685,"open_stock_count":20,"limit_up_stock_count":54,
			"touched_limit_up_stock_count":79,
			"page_boards":[{"board_level":"one","stock_count":40,"promotion_rate":null},
			               {"board_level":"five_plus","stock_count":3,"promotion_rate":0.25}],
			"exact_boards":[{"board_num":2,"stock_count":8}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.LimitUpStatistics(context.Background(), "2026-12-04")
	if err != nil {
		t.Fatal(err)
	}
	if res.TradeDate != "2026-12-04" || res.SealRate == nil || *res.SealRate != 0.685 ||
		res.LimitUpStockCount != 54 || res.TouchedLimitUpStockCount != 79 {
		t.Fatalf("res = %+v", res)
	}
	if len(res.PageBoards) != 2 || res.PageBoards[0].PromotionRate != nil || *res.PageBoards[1].PromotionRate != 0.25 {
		t.Fatalf("page_boards = %+v", res.PageBoards)
	}
	if len(res.ExactBoards) != 1 || res.ExactBoards[0].BoardNum != 2 {
		t.Fatalf("exact_boards = %+v", res.ExactBoards)
	}
}

func TestIndexCatalog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share-index/catalog/ths-index-list" || r.URL.Query().Get("tag") != "industry" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1748102400000,"item":[
			{"thscode":"886042.TI","name":"白酒概念"},{"thscode":"881101.TI","name":"银行"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.IndexCatalog(context.Background(), "industry")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1748102400000 || len(items) != 2 || items[0].THSCode != "886042.TI" || items[1].Name != "银行" {
		t.Fatalf("items=%v ts=%d", items, ts)
	}
}

func TestIndexConstituents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share-index/constituents/ths-stock-list" || r.URL.Query().Get("thscode") != "000300.SH" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1748102400000,"item":[
			{"thscode":"600519.SH","ticker":"600519","name":"贵州茅台"},
			{"thscode":"000858.SZ","ticker":"000858","name":"五粮液"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, _, err := c.IndexConstituents(context.Background(), "000300.SH")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Ticker != "600519" || items[1].Name != "五粮液" {
		t.Fatalf("items = %v", items)
	}
}

func TestIndexPriceSnapshots(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share-index/prices/snapshot" || r.URL.Query().Get("thscodes") != "000001.SH,399001.SZ" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1784275991000,"total":2,"item":[
			{"thscode":"000001.SH","ticker":"000001","volume":321000000,"turnover":420000000000,
			 "last_price":3388.06,"price_change":12.21,"price_change_ratio_pct":0.3617,
			 "open_price":3370.25,"high_price":3392.18,"low_price":3365.4,"prev_price":3375.85}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, total, ts, err := c.IndexPriceSnapshots(context.Background(), []string{"000001.SH", "399001.SZ"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || ts == nil || len(items) != 1 || items[0].LastPrice != 3388.06 || items[0].Turnover != 420000000000 {
		t.Fatalf("items=%v total=%d ts=%v", items, total, ts)
	}
	if _, _, _, err := c.IndexPriceSnapshots(context.Background(), nil); err == nil {
		t.Fatal("空 thscodes 应报错")
	}
}

func TestIndexHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share-index/prices/historical" || q.Get("thscode") != "000001.SH" ||
			q.Get("interval") != "1d" || q.Get("start") != "1716105600000" || q.Get("end") != "1747641600000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1747584000000,"adjust":null,"item":[
			{"date_ms":1716134400000,"open_price":3108.22,"high_price":3125.74,"low_price":3101.15,
			 "close_price":3120.68,"volume":281000000,"turnover":360000000000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	bars, ts, err := c.IndexHistorical(context.Background(), "000001.SH", 1716105600000, 1747641600000)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1747584000000 || len(bars) != 1 || bars[0].ClosePrice != 3120.68 || bars[0].DateMS != 1716134400000 {
		t.Fatalf("bars=%v ts=%d", bars, ts)
	}
}

func TestFundNavSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/performance/nav-snapshot" || r.URL.Query().Get("thscodes") != "510300.SH,158001.SZ" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"item":[
			{"thscode":"510300.SH","unit_nav":4.1015,"adj_nav":4.3217,"nav_date":1797523200000,
			 "chg_pct":0.69,"chg_pct_date":1797523200000},
			{"thscode":"158001.SZ","unit_nav":1.0463,"adj_nav":1.0463}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, err := c.FundNavSnapshot(context.Background(), []string{"510300.SH", "158001.SZ"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].UnitNAV != 4.1015 || items[0].ChgPct == nil || *items[0].ChgPct != 0.69 {
		t.Fatalf("items = %+v", items)
	}
	if items[1].NavDate != nil || items[1].ChgPct != nil {
		t.Fatalf("缺失日期应保持 nil: %+v", items[1])
	}
	if _, err := c.FundNavSnapshot(context.Background(), nil); err == nil {
		t.Fatal("空 thscodes 应报错")
	}
}

func TestFundHoldings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/portfolio/holdings" || r.URL.Query().Get("thscode") != "025480.OF" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":0,"item":[
			{"thscode":"300750.SZ","ticker":"300750","stock_name":"宁德时代","hold_ratio":4.67,
			 "asset_type":"stock","position_capital":123456789.12,"position_count":1234567,
			 "security_market_value_rate_pct":4.67,"period_increase_rate_pct":0.12,
			 "investment_rank":1,"end_date_ms":1785513600000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, _, err := c.FundHoldings(context.Background(), "025480.OF")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].StockName != "宁德时代" || items[0].AssetType != "stock" ||
		items[0].InvestmentRank != 1 || items[0].PositionCapital != 123456789.12 {
		t.Fatalf("items = %+v", items)
	}
}

func TestFundHolders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/fund/holders/detail":
			if r.URL.Query().Get("thscode") != "161725.SZ" || r.URL.Query().Get("merge_scope") != "merged" {
				t.Errorf("detail params = %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1767110400000,"item":[
				{"merge_scope":"merged","report_date_ms":1609344000000,"ins_position":0.18,
				 "holder_amount":7058156,"avg_holder_share":4819.42,"psnl_rate":99.82,
				 "mgmt_staff_hold_rate":0.0062}]}}`))
		case "/api/fund/holders/top":
			if r.URL.Query().Get("thscode") != "510300.SH" || r.URL.Query().Get("limit") != "10" {
				t.Errorf("top params = %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"limit":10,"item":[
				{"holder_id":"holder-001","holder_code":"H001","holder_name":"示例持有人",
				 "holder_type":"institution","rank":1,"hold_share":125000000,
				 "hold_rate_pct":8.25,"report_date_ms":1785513600000}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	details, _, err := c.FundHoldersDetail(context.Background(), "161725.SZ", "merged")
	if err != nil || len(details) != 1 || details[0].HolderAmount != 7058156 || details[0].MgmtStaffHoldRate != 0.0062 {
		t.Fatalf("details = %+v, %v", details, err)
	}
	tops, _, err := c.FundHoldersTop(context.Background(), "510300.SH", 20)
	if err != nil || len(tops) != 1 || tops[0].HolderName != "示例持有人" || tops[0].Rank != 1 || tops[0].HoldRatePct != 8.25 {
		t.Fatalf("tops = %+v, %v", tops, err)
	}
}

func TestFundNavHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/performance/nav" || q.Get("thscode") != "510300.SH" ||
			q.Get("range") != "year" || q.Get("nav_type") != "unit" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1784131200000,"item":[
			{"nav_date":1752595200000,"unit_nav":4.0713},
			{"nav_date":1752681600000,"unit_nav":4.1015}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	points, ts, err := c.FundNavHistory(context.Background(), "510300.SH", "year", "unit")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1784131200000 || len(points) != 2 || *points[0].UnitNAV != 4.0713 || points[0].AdjNAV != nil {
		t.Fatalf("points = %+v ts=%d", points, ts)
	}
}

func TestFundReturnsAndDrawdowns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/fund/performance/returns":
			if q.Get("thscodes") != "510300.SH,158001.SZ" {
				t.Errorf("returns params = %v", q)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1794967200000,"item":[
				{"thscode":"510300.SH","ret_1m":1.23,"rank_1m":10,"rank_total_1m":500}]}}`))
		case "/api/fund/performance/drawdowns":
			if q.Get("thscode") != "510300.SH" {
				t.Errorf("drawdowns params = %v", q)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1794967200000,"item":[
				{"thscode":"510300.SH","max_drawdown":2.3574}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	rets, _, err := c.FundReturns(context.Background(), "", []string{"510300.SH", "158001.SZ"})
	if err != nil || len(rets) != 1 || rets[0]["ret_1m"] != 1.23 {
		t.Fatalf("returns = %v, %v", rets, err)
	}
	dds, _, err := c.FundDrawdowns(context.Background(), "510300.SH", nil)
	if err != nil || len(dds) != 1 || dds[0]["max_drawdown"] != 2.3574 {
		t.Fatalf("drawdowns = %v, %v", dds, err)
	}

	// 两者同时提供或都缺失 → 错误。
	if _, _, err := c.FundReturns(context.Background(), "510300.SH", []string{"510300.SH"}); err == nil {
		t.Fatal("同时提供应报错")
	}
	if _, _, err := c.FundDrawdowns(context.Background(), "", nil); err == nil {
		t.Fatal("都缺失应报错")
	}
}

func TestFundManagerInfo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("manager_id") != "H000200384" {
			t.Errorf("manager_id = %s", r.URL.Query().Get("manager_id"))
		}
		switch r.URL.Path {
		case "/api/fund/managers/detail":
			_, _ = w.Write([]byte(`{"code":0,"data":{"manager_id":"H000200384","manager_name":"张三","fund_count":3}}`))
		case "/api/fund/managers/performance":
			_, _ = w.Write([]byte(`{"code":0,"data":{"item":[{"year":2025,"return_pct":12.3}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	detail, err := c.FundManagerDetail(context.Background(), "H000200384")
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := detail.(map[string]any); !ok || m["manager_name"] != "张三" {
		t.Fatalf("detail = %#v", detail)
	}
	perf, err := c.FundManagerPerformance(context.Background(), "H000200384")
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := perf.(map[string]any); !ok || m["item"] == nil {
		t.Fatalf("perf = %#v", perf)
	}
	if _, err := c.FundManagerDetail(context.Background(), ""); err == nil {
		t.Fatal("空 manager_id 应报错")
	}
}

func TestFutureContracts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/contracts/list" ||
			r.URL.Query().Get("limit") != "100" || r.URL.Query().Get("offset") != "200" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"total":1,"item":[
			{"thscode":"CU2601.SHF","ticker":"CU2601","name":"沪铜2601","exchange_code":"SHFE",
			 "variety_code":"CU","list_date":"2025-01-01","end_date":"2026-01-15",
			 "last_trade_date":"2026-01-15","last_delivery_date":"2026-01-20"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, total, ts, err := c.FutureContracts(context.Background(), 100, 200)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || ts != 1789036800000 || len(items) != 1 ||
		items[0].THSCode != "CU2601.SHF" || items[0].ExchangeCode != "SHFE" || items[0].VarietyCode != "CU" {
		t.Fatalf("items=%v total=%d ts=%d", items, total, ts)
	}
}

func TestFutureDailyKline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/futures/prices/daily" || q.Get("thscode") != "CU2601.SHF" ||
			q.Get("start") != "1767225600000" || q.Get("end") != "1767916800000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1767922260000,"thscode":"CU2601.SHF","interval":"1d","item":[
			{"timestamp":1767888000000,"open_price":78000,"high_price":78400,"low_price":77800,
			 "close_price":78200,"volume":120000,"turnover":46920000000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	bars, interval, ts, err := c.FutureDailyKline(context.Background(), "CU2601.SHF", 1767225600000, 1767916800000)
	if err != nil {
		t.Fatal(err)
	}
	if interval != "1d" || ts != 1767922260000 || len(bars) != 1 || bars[0].ClosePrice != 78200 || bars[0].Turnover != 46920000000 {
		t.Fatalf("bars=%v interval=%s ts=%d", bars, interval, ts)
	}
}

func TestFutureCompanies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/positions/company-list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"company_id":"1001","company_name":"示例期货"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FutureCompanies(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 1 || items[0].CompanyID != "1001" || items[0].CompanyName != "示例期货" {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
}

func TestFutureIntraday(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/futures/prices/intraday" || q.Get("thscode") != "CU2601.SHF" || q.Get("session") != "intraday" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1767922260000,"thscode":"CU2601.SHF",
			"date":"2026-01-09","session":"intraday","item":[
			{"timestamp":1767922260000,"price":78200,"volume":12,"turnover":4692000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	ticks, date, session, ts, err := c.FutureIntraday(context.Background(), "CU2601.SHF", "intraday")
	if err != nil {
		t.Fatal(err)
	}
	if date != "2026-01-09" || session != "intraday" || ts != 1767922260000 ||
		len(ticks) != 1 || ticks[0].Price != 78200 || ticks[0].Turnover != 4692000 {
		t.Fatalf("ticks=%v date=%s session=%s ts=%d", ticks, date, session, ts)
	}
}

func TestBasisMainContinuousLatest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/basis/main-continuous-latest" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"thscode":"CU.L8","ticker":"CU","name":"沪铜主连","variety_name":"沪铜",
			 "spot_price":78000,"close_price":78200,"settle_price":77900,
			 "close_basis":200,"settle_basis":-100,"close_basis_rate":0.0026}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.BasisMainContinuousLatest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 1 || items[0]["thscode"] != "CU.L8" || items[0]["settle_basis"] != -100.0 {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
}

func TestFuturesVarietyDailyPositions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/positions/variety-daily" || r.URL.Query().Get("date") != "2026-09-10" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"date":"2026-09-10","variety_code":"CU","variety_name":"沪铜","volume":120000,
			 "volume_change":1000,"long_position":80000,"long_position_change":500,
			 "short_position":76000,"short_position_change":-200,"net_position":4000,
			 "net_position_change":700,"twenty_day_avg_price":78000,"change_risk":null,
			 "main_close_price":78200,"index_close_price":78100,"main_settle_price":77900,
			 "main_change_ratio":0.012,"max_funds":null}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, _, err := c.FuturesVarietyDailyPositions(context.Background(), "2026-09-10")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].VarietyCode != "CU" || items[0].NetPosition != 4000 ||
		items[0].ShortPositionChange != -200 || items[0].ChangeRisk != nil {
		t.Fatalf("items = %+v", items)
	}
	if _, _, err := c.FuturesVarietyDailyPositions(context.Background(), ""); err == nil {
		t.Fatal("空 date 应报错")
	}
}

func TestOptionVarieties(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/options/varieties/list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"variety_code":"IO","name":"沪深300股指期权","exchange_code":"CFFEX",
			 "exchange_name":"中国金融期货交易所","has_night_session":false,"margin_rate":null,
			 "trade_amount":100,"price_coefficient":1,"price_unit":"点","trade_unit":"乘数"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.OptionVarieties(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 1 || items[0].VarietyCode != "IO" ||
		items[0].ExchangeCode != "CFFEX" || items[0].MarginRate != nil || items[0].TradeAmount != 100 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestOptionContracts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/options/contracts/list" ||
			r.URL.Query().Get("limit") != "50" || r.URL.Query().Get("offset") != "100" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"total":1,"item":[
			{"thscode":"IO2601-C-4000.CFE","ticker":"IO2601-C-4000","name":"沪深300股指期权",
			 "exchange_code":"CFFEX","variety_code":"IO","list_date":"2026-01-01",
			 "end_date":"2026-01-16","last_trade_date":"2026-01-16","last_delivery_date":"2026-01-16"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, total, _, err := c.OptionContracts(context.Background(), 50, 100)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].THSCode != "IO2601-C-4000.CFE" ||
		items[0].VarietyCode != "IO" || items[0].ExchangeCode != "CFFEX" {
		t.Fatalf("items = %+v total=%d", items, total)
	}
}

func TestOptionDailyKline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/options/prices/daily" || q.Get("thscode") != "IO2701-C-4000.CFE" ||
			q.Get("start") != "1796313600000" || q.Get("end") != "1797408000000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1797419000000,"thscode":"IO2701-C-4000.CFE",
			"interval":"1d","item":[
			{"timestamp":1797350400000,"open_price":53.2,"high_price":68.2,"low_price":49.2,
			 "close_price":59.4,"volume":3894,"turnover":22840260,"open_interest":4663}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	bars, interval, ts, err := c.OptionDailyKline(context.Background(), "IO2701-C-4000.CFE", 1796313600000, 1797408000000)
	if err != nil {
		t.Fatal(err)
	}
	if interval != "1d" || ts != 1797419000000 || len(bars) != 1 ||
		bars[0].ClosePrice != 59.4 || bars[0].OpenInterest != 4663 {
		t.Fatalf("bars=%v interval=%s ts=%d", bars, interval, ts)
	}
}

func TestOptionIntraday(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/options/prices/intraday" || q.Get("thscode") != "IO2601-C-4000.CFE" || q.Get("session") != "intraday" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"thscode":"IO2601-C-4000.CFE",
			"date":"2026-09-10","session":"intraday","item":[
			{"timestamp":1789036860000,"price":35.2,"volume":12,"turnover":42240}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	ticks, date, session, ts, err := c.OptionIntraday(context.Background(), "IO2601-C-4000.CFE", "intraday")
	if err != nil {
		t.Fatal(err)
	}
	if date != "2026-09-10" || session != "intraday" || ts != 1789036800000 ||
		len(ticks) != 1 || ticks[0].Price != 35.2 || ticks[0].Turnover != 42240 {
		t.Fatalf("ticks=%v date=%s session=%s ts=%d", ticks, date, session, ts)
	}
}

func TestNewsFlashList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/news/flash/list" || q.Get("tag_id") != "21103" || q.Get("seq") != "682578572" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[
			{"id":"5833519","seq":"682579071","title":"标题","encoded_url":"https://x",
			 "summary":"摘要","tags":[{"id":21107,"name":"美股"},{"id":21105,"name":"港股"}]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, err := c.NewsFlashList(context.Background(), FlashTagAShare, "682578572")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "5833519" || items[0].Seq != "682579071" ||
		len(items[0].Tags) != 2 || items[0].Tags[0].Name != "美股" {
		t.Fatalf("items = %+v", items)
	}
}

func TestNoticeListAndDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/news/notice/list":
			if q.Get("thscode") != "300033.SZ" || q.Get("ctime") != "0" || q.Get("limit") != "3" || q.Get("classify") != "all" {
				t.Errorf("list params = %v", q)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"next_ctime":"1.79E9","items":[
				{"seq":"60233885","guid":"4614ce997a1a1ae","title":"同花顺：2026年三季度报告",
				 "time":"1.792685248233885E9","date":"2026-10-23","type":null,
				 "pc_url":"http://news.10jqka.com.cn/x.shtml","note_type":"001001001002001"}]}}`))
		case "/api/news/notice/detail":
			if q.Get("seq") != "60233885" {
				t.Errorf("detail params = %v", q)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"seq":"60233885","guid":"4614ce997a1a1ae",
				"title":"同花顺：2026年三季度报告","report_period":"2026Q3",
				"summary":{"notice_type":"FINANCIAL_REPORT","items":[{"title":"业务规模扩张","content":"…"}]},
				"monthly_report_interpretation":null}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	list, err := c.NoticeList(context.Background(), "300033.SZ", "", 3, "all")
	if err != nil {
		t.Fatal(err)
	}
	if list.NextCtime != "1.79E9" || len(list.Items) != 1 || list.Items[0].Seq != "60233885" || list.Items[0].Type != nil {
		t.Fatalf("list = %+v", list)
	}
	detail, err := c.NoticeDetail(context.Background(), "60233885")
	if err != nil {
		t.Fatal(err)
	}
	if detail.ReportPeriod == nil || *detail.ReportPeriod != "2026Q3" || detail.MonthlyReportInterpretation != nil {
		t.Fatalf("detail = %+v", detail)
	}
	if m, ok := detail.Summary.(map[string]any); !ok || m["notice_type"] != "FINANCIAL_REPORT" {
		t.Fatalf("summary = %#v", detail.Summary)
	}
}

func TestWarehouseReceiptsHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/futures/warehouse-receipts/historical" || q.Get("thscode") != "CU2601.SHF" ||
			q.Get("start_date") != "2026-09-01" || q.Get("end_date") != "2026-09-10" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"date":"2026-09-10","amount":12000,"amount_change":300,"equivalent_lots":2400},
			{"date":"2026-09-09","amount":null,"amount_change":null,"equivalent_lots":null}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.WarehouseReceiptsHistorical(context.Background(), "CU2601.SHF", "2026-09-01", "2026-09-10")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 2 || items[0].Amount == nil || *items[0].Amount != 12000 ||
		items[1].Amount != nil {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.WarehouseReceiptsHistorical(context.Background(), "", "x", "y"); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestFundCompanyDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/companies/detail" || r.URL.Query().Get("company_id") != "00089990" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1787140798465,"item":[
			{"company_id":"00089990","company_name":"华泰柏瑞基金管理有限公司",
			 "company_type":"基金管理公司","established_date_ms":1100707200000,
			 "fund_count":356,"scale":621043562116.96}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundCompanyDetail(context.Background(), "00089990")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1787140798465 || len(items) != 1 || items[0].FundCount != 356 ||
		items[0].Scale == nil || *items[0].Scale != 621043562116.96 || items[0].EstablishedDateMS != 1100707200000 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.FundCompanyDetail(context.Background(), ""); err == nil {
		t.Fatal("空 company_id 应报错")
	}
}

func TestFundFinancialIndicators(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/financials/indicators" || r.URL.Query().Get("thscode") != "510300.SH" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"start_date_ms":1751328000000,"end_date_ms":1759190400000,"publish_date_ms":1760054400000,
			 "distribution_profit":1250000000.5,"current_profit":1180000000.2,
			 "share_nav":4.753,"nav_rate":3.21}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundFinancialIndicators(context.Background(), "510300.SH")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0].ShareNAV != 4.753 ||
		items[0].DistributionProfit != 1250000000.5 || items[0].NAVRate != 3.21 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestETFNetInflowHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/etf-flow/net-inflow-historical" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1791957420054,
			"available_start_date":"2026-07-14","available_end_date":"2026-10-13","item":[
			{"date_ms":1783958400000,"net_inflow":11714291730},
			{"date_ms":1784044800000,"net_inflow":null}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, start, end, ts, err := c.ETFNetInflowHistorical(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1791957420054 || start != "2026-07-14" || end != "2026-10-13" || len(items) != 2 {
		t.Fatalf("items=%v start=%s end=%s ts=%d", items, start, end, ts)
	}
	if items[0].NetInflow == nil || *items[0].NetInflow != 11714291730 || items[1].NetInflow != nil {
		t.Fatalf("items = %+v", items)
	}
}

func TestFundBacktestIndicators(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/backtest/indicators" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":[
			{"id":1,"indicator_name":"净值波动","indicator_code":"rsi_pct","type":0,"value_kind":0,
			 "support_operation":">,<","unit":null,"description":null,"state_rules":null,
			 "create_time":"2026-05-27T16:57:32","update_time":"2026-05-27T16:57:32"}]}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, err := c.FundBacktestIndicators(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != 1 || items[0].IndicatorCode != "rsi_pct" ||
		items[0].SupportOperation != ">,<" || items[0].Unit != nil {
		t.Fatalf("items = %+v", items)
	}
}

func TestFundBacktestResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/backtest/result" || q.Get("thscode") != "000001.OF" ||
			q.Get("buy_frequency_type") != "WEEKLY" || q.Get("max_buy_times") != "5" ||
			q.Get("per_buy_amount") != "100" || q.Get("buy_conditions") == "" || q.Get("sell_conditions") == "" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"start_date":"2023-09-08","end_date":"2026-09-08",
			"metrics":{"strategy_return":0.4224,"fund_return":0.4099,"excess_return":0.0125,"win_rate":0,"max_drawdown":0.27},
			"trade_count":726,
			"trades":[{"trade_date":"2023-09-11","type":"BUY","price":5.8066,"amount":100,"shares":17.22,"profit":null}],
			"curve_points":[{"2023-09-08":0}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.FundBacktestResult(context.Background(), FundBacktestQuery{
		THSCode: "000001.OF", BuyConditions: `{"indicator_code":"rsi_pct","operator":">","value":0.5}`,
		SellConditions:   `{"indicator_code":"rsi_pct","operator":"<","value":0.3}`,
		BuyFrequencyType: "WEEKLY", MaxBuyTimes: 5, PerBuyAmount: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.TradeCount != 726 || res.Metrics.StrategyReturn != 0.4224 || len(res.Trades) != 1 ||
		res.Trades[0].Type != "BUY" || res.Trades[0].Profit != nil || len(res.CurvePoints) != 1 {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.FundBacktestResult(context.Background(), FundBacktestQuery{}); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestFutureMainContinuousList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/contracts/main-continuous-list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"thscode":"CU.L8","ticker":"CU","name":"沪铜主连","variety_code":"CU",
			 "variety_name":"沪铜","exchange_code":"SHFE","minute_visit_count":1200,
			 "kline_visit_count":300,"statistics_date":"2026-09-10"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FutureMainContinuousList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 1 || items[0].THSCode != "CU.L8" ||
		items[0].VarietyName != "沪铜" || items[0].KlineVisitCount != 300 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestCapitalFlowSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/capital-flow/snapshot" || r.URL.Query().Get("thscode") != "600519.SH" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1756742400000,
			"super_large":{"inflow_amount":123456789.12,"outflow_amount":100000000.0,"net_amount":23456789.12},
			"large":{"inflow_amount":1,"outflow_amount":2,"net_amount":-1},
			"medium":{"inflow_amount":null,"outflow_amount":null,"net_amount":null},
			"small":{"inflow_amount":5,"outflow_amount":6,"net_amount":-1}}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.CapitalFlowSnapshot(context.Background(), "600519.SH")
	if err != nil {
		t.Fatal(err)
	}
	if res.SuperLarge.NetAmount == nil || *res.SuperLarge.NetAmount != 23456789.12 ||
		res.Medium.InflowAmount != nil || res.Large.NetAmount == nil || *res.Large.NetAmount != -1 {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.CapitalFlowSnapshot(context.Background(), ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestFutureMainLists(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/futures/contracts/main-list":
			_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
				{"thscode":"CU2601.SHF","variety_code":"CU","rank":1}]}}`))
		case "/api/futures/contracts/secondary-main-list":
			_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	main, _, err := c.FutureMainList(context.Background())
	if err != nil || len(main) != 1 || main[0]["thscode"] != "CU2601.SHF" {
		t.Fatalf("main = %v, %v", main, err)
	}
	sec, _, err := c.FutureSecondaryMainList(context.Background())
	if err != nil || sec == nil || len(sec) != 0 {
		t.Fatalf("secondary = %v, %v", sec, err)
	}
}

func TestFutureContractDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/contracts/detail" || r.URL.Query().Get("thscode") != "CU2601.SHF" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"thscode":"CU2601.SHF",
			"ticker":"CU2601","name":"沪铜2601","variety_code":"CU","variety_name":"沪铜",
			"exchange_code":"SHFE","list_date":"2025-01-01","end_date":"2026-01-15",
			"last_trade_date":"2026-01-15","last_delivery_date":"2026-01-20"}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	detail, ts, err := c.FutureContractDetail(context.Background(), "CU2601.SHF")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || detail.THSCode != "CU2601.SHF" || detail.VarietyName != "沪铜" ||
		detail.LastDeliveryDate != "2026-01-20" {
		t.Fatalf("detail = %+v ts=%d", detail, ts)
	}
	if _, _, err := c.FutureContractDetail(context.Background(), ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestFutureCommodityIndexList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/contracts/commodity-index-list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"thscode":"CUFI.WI","ticker":"CUFI","name":"沪铜指数","list_date":"2010-01-01","end_date":null}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FutureCommodityIndexList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 1 || items[0].Ticker != "CUFI" ||
		items[0].Name != "沪铜指数" || items[0].EndDate != nil {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestFundQuotaSummary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/quota/summary" || r.URL.Query().Get("tab") != `["nazhi100"]` {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":[
			{"name":"nazhi100","unlimited":"0","total_limit":"10690.00","total":"25","buy":"25"}]}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, err := c.FundQuotaSummary(context.Background(), []string{"nazhi100"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Name != "nazhi100" || items[0].TotalLimit != "10690.00" || items[0].Buy != "25" {
		t.Fatalf("items = %+v", items)
	}
	if _, err := c.FundQuotaSummary(context.Background(), nil); err == nil {
		t.Fatal("空 tab 应报错")
	}
}

func TestFuturesContractDailyPositions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/futures/positions/contract-daily" || q.Get("thscode") != "CU2601.SHF" ||
			q.Get("variety") != "CU" || q.Get("date") != "2026-09-10" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"date":"2026-09-10",
			"position_item":[{"date":"2026-09-10","thscode":"CU2601.SHF","ticker":"CU2601",
			 "company_name":"示例期货","volume":100,"long_position":10,"short_position":20,
			 "net_position":-10,"long_position_change":1}],
			"average_item":[{"date":"2026-09-10","company_long_avg":78000.5,"company_short_avg":77900.5}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, _, err := c.FuturesContractDailyPositions(context.Background(), "CU2601.SHF", "CU", "2026-09-10")
	if err != nil {
		t.Fatal(err)
	}
	if res.Date == nil || *res.Date != "2026-09-10" || len(res.PositionItems) != 1 ||
		res.PositionItems[0]["company_name"] != "示例期货" || res.PositionItems[0]["net_position"] != -10.0 {
		t.Fatalf("res = %+v", res)
	}
	if len(res.AverageItems) != 1 || res.AverageItems[0]["company_long_avg"] != 78000.5 {
		t.Fatalf("average = %+v", res.AverageItems)
	}
	if _, _, err := c.FuturesContractDailyPositions(context.Background(), "", "CU", "x"); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestFuturesCompanyVarietyDailyPositions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/futures/positions/company-variety-daily" ||
			q.Get("date") != "2026-09-10" || q.Get("varieties") != "CU,AU" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"date":"2026-09-10","variety_code":"CU","company_name":"示例期货","volume":1200,
			 "volume_change":30,"long_position":800,"long_position_change":10,
			 "short_position":700,"short_position_change":-5,"net_position":100,
			 "net_position_change":15,"price_spread_contract":null,"day_profit":null,
			 "year_profit":null,"week_win_rate":null}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FuturesCompanyVarietyDailyPositions(context.Background(), "2026-09-10", []string{"CU", "AU"})
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 1 || items[0].CompanyName != "示例期货" ||
		items[0].NetPosition != 100 || items[0].ShortPositionChange != -5 || items[0].DayProfit != nil {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.FuturesCompanyVarietyDailyPositions(context.Background(), "", nil); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestFuturesContractHistoricalPositions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/futures/positions/contract-historical" || q.Get("thscode") != "CU2601.SHF" ||
			q.Get("variety") != "CU" || q.Get("company") != "示例期货" || q.Get("start_date") != "2026-01-01" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,
			"start_date":"2026-01-01","end_date":"2026-09-10",
			"position_item":[{"date":"2026-09-10","company_name":"示例期货","net_position":10}],
			"average_item":[{"date":"2026-09-10","company_long_avg":78000.5}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, _, err := c.FuturesContractHistoricalPositions(context.Background(), "CU2601.SHF", "CU", "示例期货", "2026-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if res.StartDate == nil || *res.StartDate != "2026-01-01" || res.EndDate == nil || *res.EndDate != "2026-09-10" ||
		len(res.PositionItems) != 1 || res.PositionItems[0]["net_position"] != 10.0 ||
		len(res.AverageItems) != 1 {
		t.Fatalf("res = %+v", res)
	}
	if _, _, err := c.FuturesContractHistoricalPositions(context.Background(), "x", "", "", ""); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestBasisHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/futures/basis/historical" || q.Get("thscode") != "CU2601.SHF" ||
			q.Get("spot_indicator_id") != "SP01" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"date":"2026-09-10","close_basis":200,"settle_basis":-100,"spot_price":78000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.BasisHistorical(context.Background(), "CU2601.SHF", "SP01")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 1 || items[0]["settle_basis"] != -100.0 || items[0]["spot_price"] != 78000.0 {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
	if _, _, err := c.BasisHistorical(context.Background(), "", ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestFundPerformanceIndicatorsHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/performance/indicators-historical" ||
			q.Get("thscode") != "510300.SH" || q.Get("start") != "1735689600000" || q.Get("end") != "1767225599000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1767225599000,"item":[
			{"date_ms":1767139200000,"rsi_pct":53.8,"donchian_channel":0.42}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundPerformanceIndicatorsHistorical(context.Background(), "510300.SH", 1735689600000, 1767225599000)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1767225599000 || len(items) != 1 || items[0]["rsi_pct"] != 53.8 || items[0]["donchian_channel"] != 0.42 {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
	if _, _, err := c.FundPerformanceIndicatorsHistorical(context.Background(), "510300.SH", 0, 0); err == nil {
		t.Fatal("缺时间参数应报错")
	}
}

func TestFundPortfolioStockHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/portfolio/stock-history" || q.Get("thscode") != "510300.SH" ||
			q.Get("report_type") != "quarter" || q.Get("end_date") != "2026-06-30" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"thscode":"600519.SH","ticker":"600519","name":"贵州茅台","asset_type":"stock",
			 "hold_ratio":4.67,"market_value":123456789.12,"period_increase_pct":0.12,
			 "rank":1,"report_type":"quarter","end_date_ms":1782748800000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundPortfolioStockHistory(context.Background(), "510300.SH", "quarter", "2026-06-30")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0].Name != "贵州茅台" ||
		items[0].MarketValue == nil || *items[0].MarketValue != 123456789.12 || items[0].Rank != 1 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.FundPortfolioStockHistory(context.Background(), "", "", ""); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestOptionContractDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/options/contracts/detail" || r.URL.Query().Get("thscode") != "IO2601-C-4000.CFE" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"thscode":"IO2601-C-4000.CFE",
			"ticker":"IO2601-C-4000","display_code":"IO2601-C-4000","name":"沪深300股指期权",
			"variety_code":"IO","pinyin":null,"list_date":"2026-01-01","end_date":"2026-01-16",
			"last_trade_date":"2026-01-16","last_delivery_date":"2026-01-16","margin_rate":null,
			"underlying_code":"IF2601","strike_price":4000,"exercise_style":"european",
			"option_type":"call","trade_amount":100}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	detail, ts, err := c.OptionContractDetail(context.Background(), "IO2601-C-4000.CFE")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || detail.StrikePrice != 4000 || detail.OptionType != "call" ||
		detail.UnderlyingCode != "IF2601" || detail.MarginRate != nil || detail.Pinyin != nil {
		t.Fatalf("detail = %+v ts=%d", detail, ts)
	}
	if _, _, err := c.OptionContractDetail(context.Background(), ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestIndexHistoricalBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share-index/prices/historical-batch" ||
			q.Get("thscodes") != "000001.SH,399001.SZ" || q.Get("interval") != "1d" ||
			q.Get("start") != "1735660800000" || q.Get("end") != "1767196800000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1767196800000,"item":[
			{"thscode":"000001.SH","item":[{"date_ms":1735660800000,"open_price":3300,"close_price":3350}]},
			{"thscode":"399001.SZ","item":[]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	groups, ts, err := c.IndexHistoricalBatch(context.Background(), []string{"000001.SH", "399001.SZ"}, 1735660800000, 1767196800000)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1767196800000 || len(groups) != 2 || groups[0]["thscode"] != "000001.SH" {
		t.Fatalf("groups = %v ts=%d", groups, ts)
	}
	if _, _, err := c.IndexHistoricalBatch(context.Background(), nil, 1, 2); err == nil {
		t.Fatal("空代码应报错")
	}
}

func TestIPOList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/ipo/calendar-list" || q.Get("market") != "bj" || q.Get("status") != "subscribable" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"market":"bj","status":"subscribable","item":[
			{"thscode":"920285.BJ","ticker":"920285","name":"远大健科","subscription_code":"920285",
			 "subscription_date":"2026-10-14","listing_date":null,"issue_price":20.3}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.IPOList(context.Background(), "bj", "subscribable")
	if err != nil {
		t.Fatal(err)
	}
	if res.Market != "bj" || res.Status != "subscribable" || len(res.Items) != 1 ||
		res.Items[0].Name != "远大健科" || res.Items[0].ListingDate != nil ||
		res.Items[0].IssuePrice == nil || *res.Items[0].IssuePrice != 20.3 {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.IPOList(context.Background(), "", ""); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestNewsArticleDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/news/article/detail" || q.Get("client_type") != "WEB" ||
			q.Get("encoded_seq") != "ec85927569519375fa0" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"encoded_seq":"ec85927569519375fa0",
			"title":"标题","author":null,"summary":"摘要","content":"<p>正文</p>",
			"source":"同花顺7x24快讯","publish_time_ms":1796471231000,"is_kuaixun":true}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	art, err := c.NewsArticleDetail(context.Background(), "ec85927569519375fa0", "")
	if err != nil {
		t.Fatal(err)
	}
	if art.Title != "标题" || art.Content != "<p>正文</p>" || art.Author != nil ||
		art.PublishTimeMS != 1796471231000 || !art.IsKuaixun {
		t.Fatalf("art = %+v", art)
	}
	if _, err := c.NewsArticleDetail(context.Background(), "", ""); err == nil {
		t.Fatal("空 encoded_seq 应报错")
	}
}

func TestNewsTopicHotList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/news/topic/hot-list" || q.Get("cursor") != "abc" ||
			q.Get("limit") != "10" || q.Get("important_only") != "true" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[
			{"topic_id":"1","title":"专题","important_flag":1}],"next_cursor":"def","has_more":true}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	page, err := c.NewsTopicHotList(context.Background(), "abc", 20, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0]["title"] != "专题" || page.NextCursor == nil ||
		*page.NextCursor != "def" || !page.HasMore {
		t.Fatalf("page = %+v", page)
	}
}

func TestFundAssetAllocation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/portfolio/asset-allocation" || r.URL.Query().Get("thscode") != "510300.SH" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"report_date_ms":1782748800000,"stock_ratio_pct":82.3,"bond_ratio_pct":5.2,
			 "deposit_ratio_pct":8.1,"other_ratio_pct":4.4}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundAssetAllocation(context.Background(), "510300.SH")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0].StockRatioPct != 82.3 ||
		items[0].BondRatioPct != 5.2 || items[0].ReportDateMS != 1782748800000 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.FundAssetAllocation(context.Background(), ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestFundIndustryAllocation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/portfolio/industry-allocation" || r.URL.Query().Get("thscode") != "510300.SH" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"report_period":"2026Q2","industry_name":"金融","ratio_pct":18.6}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundIndustryAllocation(context.Background(), "510300.SH")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0].IndustryName != "金融" || items[0].RatioPct != 18.6 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.FundIndustryAllocation(context.Background(), ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestFundPortfolioBondHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/portfolio/bond-history" || q.Get("thscode") != "510300.SH" ||
			q.Get("report_type") != "quarter" || q.Get("end_date") != "2026-06-30" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"thscode":"113050.SH","name":"示例转债","hold_ratio":1.23,"market_value":4560000.5}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundPortfolioBondHistory(context.Background(), "510300.SH", "quarter", "2026-06-30")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0]["name"] != "示例转债" || items[0]["hold_ratio"] != 1.23 {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
	if _, _, err := c.FundPortfolioBondHistory(context.Background(), "", "", ""); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestFundStockReportDates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/portfolio/stock-report-dates" || q.Get("thscode") != "510300.SH" ||
			q.Get("report_type") != "quarter" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"report_type":"quarter","report_type_name":"季报","end_date_ms":1782748800000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundStockReportDates(context.Background(), "510300.SH", "quarter")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0]["report_type_name"] != "季报" || items[0]["end_date_ms"] != 1782748800000.0 {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
	if _, _, err := c.FundStockReportDates(context.Background(), "", ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestFundBondReportDates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/portfolio/bond-report-dates" || q.Get("thscode") != "510300.SH" ||
			q.Get("report_type") != "quarter" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"report_type":"quarter","report_type_name":"季报","end_date_ms":1782748800000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundBondReportDates(context.Background(), "510300.SH", "quarter")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0]["report_type_name"] != "季报" {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
	if _, _, err := c.FundBondReportDates(context.Background(), "", ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestNewsStockTimeline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/news/stock/timeline-list" || q.Get("thscode") != "300033.SZ" ||
			q.Get("offset") != "first" || q.Get("size") != "20" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[
			{"id":"1","title":"标题","summary":"摘要","source":"同花顺","jump_url":"https://x"}],
			"offset":"1793592163.347126","has_more":true}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	page, err := c.NewsStockTimeline(context.Background(), "300033.SZ", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Title != "标题" || page.Offset != "1793592163.347126" || !page.HasMore {
		t.Fatalf("page = %+v", page)
	}
	if _, err := c.NewsStockTimeline(context.Background(), "", "", 0); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestIndexCapitalFlowIntraday(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share-index/capital-flow/intraday" || q.Get("thscode") != "000001.SH" ||
			q.Get("interval") != "trend" || q.Get("start") != "1795397400000" || q.Get("end") != "1795397460000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"thscode":"000001.SH","interval":"trend","timestamp":1795397460000,
			"series":{"date_ms":[1795397400000,1795397460000],
			          "super_large":{"inflow":[1,2],"outflow":[3,4]}}}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, ts, err := c.IndexCapitalFlowIntraday(context.Background(), "000001.SH", "trend", 1795397400000, 1795397460000)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1795397460000 || res.Interval != "trend" || res.Series["date_ms"] == nil {
		t.Fatalf("res = %+v ts=%d", res, ts)
	}
	if _, _, err := c.IndexCapitalFlowIntraday(context.Background(), "", "", 0, 0); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestNewsEventsSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/news/events/search" || q.Get("query") != "浙江" ||
			q.Get("search_param") != "event_name" || q.Get("size") != "100" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"total":1,"items":[
			{"event_id":"e1","event_name":"示例产业事件","standard_time":"2026-10-19",
			 "event_grading":{"score":"B","score_num":80}}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	page, err := c.NewsEventsSearch(context.Background(), NewsEventQuery{Query: "浙江", SearchParam: "event_name", Size: 500})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0]["event_name"] != "示例产业事件" {
		t.Fatalf("page = %+v", page)
	}
}

func TestChipShapeDates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/chip-shape-dates" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"latest_date":"2026-10-13",
			"dates":["2026-04-13","2026-10-13"]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	dates, latest, err := c.ChipShapeDates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if latest != "2026-10-13" || len(dates) != 2 || dates[0] != "2026-04-13" {
		t.Fatalf("dates=%v latest=%s", dates, latest)
	}
}

func TestChipShapeStocks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/chip-shape-stocks" || q.Get("shape") != "double_peak" ||
			q.Get("date") != "2026-10-13" || q.Get("page") != "1" || q.Get("size") != "20" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"date":"2026-10-13","shape":"double_peak","item":[
			{"thscode":"600519.SH","ticker":"600519","name":"贵州茅台","close_price":1500.5}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.ChipShapeStocks(context.Background(), "double_peak", "2026-10-13", 1, 99)
	if err != nil {
		t.Fatal(err)
	}
	if res.Date != "2026-10-13" || res.Shape != "double_peak" || len(res.Items) != 1 ||
		res.Items[0]["name"] != "贵州茅台" {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.ChipShapeStocks(context.Background(), "", "", 0, 0); err == nil {
		t.Fatal("空 shape 应报错")
	}
}

func TestHighFrequencyHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/high-frequency/historical" || q.Get("thscode") != "600519.SH" ||
			q.Get("interval") != "1d" || q.Get("start") != "1788883200000" || q.Get("end") != "1788883200000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1788883200000,"item":[
			{"date_ms":1788883200000,"hf_trend":0.42,"hf_participation":0.31}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.HighFrequencyHistorical(context.Background(), "600519.SH", "bad", 1788883200000, 1788883200000)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1788883200000 || len(items) != 1 || items[0]["hf_trend"] != 0.42 {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
	if _, _, err := c.HighFrequencyHistorical(context.Background(), "", "", 0, 0); err == nil {
		t.Fatal("缺参数应报错")
	}
}

func TestAdjustmentFactors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/corporate-actions/adjustment-factors" || q.Get("thscode") != "600519.SH" ||
			q.Get("from") != "2021-01-01" || q.Get("to") != "2026-01-01" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"thscode":"600519.SH","ticker":"600519","item":[
			{"ticker":"600519","ex_date_ms":1766073600000,"dividend_per_share":23.957,"per_share_bonus":0},
			{"ticker":"600519","ex_date_ms":1437062400000,"dividend_per_share":43.74,"per_share_bonus":10}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.AdjustmentFactors(context.Background(), "600519.SH", "2021-01-01", "2026-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if res.Ticker != "600519" || len(res.Items) != 2 ||
		res.Items[0].DividendPerShare != 23.957 || res.Items[1].PerShareBonus != 10 {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.AdjustmentFactors(context.Background(), "", "", ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestAbnormalMonitorList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/abnormal-monitor-list" ||
			q.Get("state") != "history" || q.Get("page") != "1" || q.Get("size") != "30" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"item":[
			{"thscode":"600825.SH","name":"新华传媒","start_date_ms":1791734400000,
			 "end_date_ms":1792684800000,"monitor_type":1,"monitor_label":"严重异动"},
			{"thscode":null,"name":"","start_date_ms":1791734400000,
			 "end_date_ms":null,"monitor_type":9,"monitor_label":"重点监控"}],
			"pagination":{"page":1,"size":30,"total":2,"has_next":false}}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.AbnormalMonitorList(context.Background(), "history", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 || res.Items[0].MonitorLabel != "严重异动" ||
		res.Items[0].EndDateMS == nil || *res.Items[0].EndDateMS != 1792684800000 {
		t.Fatalf("items = %+v", res.Items)
	}
	if res.Items[1].THSCode != nil || res.Items[1].EndDateMS != nil || res.Pagination.Total != 2 {
		t.Fatalf("second = %+v pagination=%+v", res.Items[1], res.Pagination)
	}
}

func TestTurnoverPredictionSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/turnover-prediction-snapshot" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1791957420050,
			"source_updated_at":1791881980000,"predict_turnover":1688900400000,
			"previous_turnover":1550743500000,"predict_turnover_change":138156900000}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	pred, ts, err := c.TurnoverPredictionSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1791957420050 || pred.PredictTurnover == nil || *pred.PredictTurnover != 1688900400000 ||
		pred.PredictTurnoverChange == nil || *pred.PredictTurnoverChange != 138156900000 {
		t.Fatalf("pred = %+v ts=%d", pred, ts)
	}
}

func TestDragonTigerDepartmentHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/dragon-tiger-department-history" ||
			q.Get("department_id") != "Q1218139C1" || q.Get("page") != "1" || q.Get("size") != "30" ||
			q.Get("min_net_buy_amount") != "5000000" || q.Get("sort_field") != "net_buy_amount" || q.Get("sort_dir") != "asc" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"item":[
			{"thscode":"600408.SH","name":"安泰集团","trade_date":"2026-10-12",
			 "change_ratio":0.0512,"net_buy_amount":12345678}],
			"pagination":{"page":1,"size":30,"total":1,"has_next":false}}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.DragonTigerDepartmentHistory(context.Background(), DragonTigerDepartmentQuery{
		DepartmentID: "Q1218139C1", Page: 1, Size: 99, MinNetBuyAmount: 5000000,
		SortField: "net_buy_amount", SortDir: "asc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0]["name"] != "安泰集团" || res.Pagination.Total != 1 {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.DragonTigerDepartmentHistory(context.Background(), DragonTigerDepartmentQuery{}); err == nil {
		t.Fatal("空 department_id 应报错")
	}
}

func TestDragonTigerStockInstitution(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/dragon-tiger-stock-institution" ||
			q.Get("thscode") != "301052.SZ" || q.Get("date") != "2026-10-12" || q.Get("range_days") != "3" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"thscode":"301052.SZ","trade_date":"2026-10-12","item":[
			{"range_days":3,"institution_buy_amount":1000,"institution_sell_amount":200,
			 "institution_net_amount":800,"institution_count":2,"department_name":"机构专用"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	data, err := c.DragonTigerStockInstitution(context.Background(), "301052.SZ", "2026-10-12", 3)
	if err != nil {
		t.Fatal(err)
	}
	items, ok := data["item"].([]any)
	if !ok || len(items) != 1 || data["trade_date"] != "2026-10-12" {
		t.Fatalf("data = %+v", data)
	}
	first := items[0].(map[string]any)
	if first["institution_net_amount"] != 800.0 || first["range_days"] != 3.0 {
		t.Fatalf("item = %+v", first)
	}
	if _, err := c.DragonTigerStockInstitution(context.Background(), "", "", 0); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestNewsFlashRefresh(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/news/flash/refresh" || q.Get("tag_id") != "21103" ||
			q.Get("seq") != "682579051" || q.Get("create_time_ms") != "1796470612000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[
			{"id":"5833520","seq":"682579071","title":"新快讯","encoded_url":"https://x",
			 "summary":"摘要","tags":[{"id":21103,"name":"A股"}]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, err := c.NewsFlashRefresh(context.Background(), FlashTagAShare, "682579051", 1796470612000)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "新快讯" || items[0].Seq != "682579071" {
		t.Fatalf("items = %+v", items)
	}
	if _, err := c.NewsFlashRefresh(context.Background(), 21103, "1", 1500); err == nil {
		t.Fatal("非 1000 整数倍应报错")
	}
	if _, err := c.NewsFlashRefresh(context.Background(), 21103, "", 1000); err == nil {
		t.Fatal("空 seq 应报错")
	}
}

func TestFundDividends(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/corporate-actions/dividends" || r.URL.Query().Get("thscode") != "510300.SH" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"dividend_count":1,
			"dividend_total":0.8,"item":[{"per_ten_cash_before_tax":0.8,"per_ten_cash_after_tax":0.8,
			 "progress":"实施","publish_date_ms":1764547200000,"registration_date_ms":1765152000000,
			 "ex_dividend_date_ms":1765238400000,"payment_date_ms":1765324800000,
			 "reinvestment_date_ms":1765324800000,"profit_base_date_ms":1764460800000,
			 "in_dividend_date_ms":1765324800000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, ts, err := c.FundDividends(context.Background(), "510300.SH")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || res.DividendCount != 1 || res.DividendTotal != 0.8 ||
		len(res.Items) != 1 || res.Items[0].Progress != "实施" ||
		res.Items[0].PerTenCashBeforeTax == nil || *res.Items[0].PerTenCashBeforeTax != 0.8 {
		t.Fatalf("res = %+v ts=%d", res, ts)
	}
}

func TestFundDiagnosticsDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/diagnostics/detail" || r.URL.Query().Get("thscode") != "510300.SH" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"thscode":"510300.SH","score":82,
			"dimensions":[{"name":"收益能力","score":88}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	data, err := c.FundDiagnosticsDetail(context.Background(), "510300.SH")
	if err != nil {
		t.Fatal(err)
	}
	if data["score"] != 82.0 || data["thscode"] != "510300.SH" {
		t.Fatalf("data = %+v", data)
	}
	if _, ok := data["dimensions"].([]any); !ok {
		t.Fatalf("dimensions = %#v", data["dimensions"])
	}
}

func TestFundBalanceSheets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/financials/balance-sheets" || r.URL.Query().Get("thscode") != "510300.SH" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"report_date_ms":1782748800000,"total_assets":123456789.5,
			 "total_liabilities":4567890.5,"net_assets":118888899.0}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundBalanceSheets(context.Background(), "510300.SH")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0]["total_assets"] != 123456789.5 ||
		items[0]["net_assets"] != 118888899.0 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestFundIncomeStatements(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/financials/income-statements" || r.URL.Query().Get("thscode") != "510300.SH" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"report_date_ms":1782748800000,"total_revenue":9876543.21,
			 "total_profit":1234567.89,"net_profit":1000000.0}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundIncomeStatements(context.Background(), "510300.SH")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0]["net_profit"] != 1000000.0 ||
		items[0]["total_revenue"] != 9876543.21 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestFundNavVolatility(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/performance/nav-volatility" ||
			r.URL.Query().Get("thscodes") != "510300.SH,158001.SZ" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"item":[
			{"thscode":"510300.SH","rsi":0.6589},{"thscode":"158001.SZ","rsi":null}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, err := c.FundNavVolatility(context.Background(), []string{"510300.SH", "158001.SZ"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].RSI == nil || *items[0].RSI != 0.6589 || items[1].RSI != nil {
		t.Fatalf("items = %+v", items)
	}
	if _, err := c.FundNavVolatility(context.Background(), nil); err == nil {
		t.Fatal("空代码应报错")
	}
}

func TestAuctionOpportunityDates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/auction-opportunity-dates" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1791957420098,
			"source_updated_at":null,"dates":["2026-10-10","2026-10-13"]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	dates, ts, updated, err := c.AuctionOpportunityDates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1791957420098 || updated != nil || len(dates) != 2 || dates[0] != "2026-10-10" {
		t.Fatalf("dates=%v ts=%d updated=%v", dates, ts, updated)
	}
}

func TestCapitalFlowHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/capital-flow/historical" || q.Get("thscode") != "600519.SH" ||
			q.Get("interval") != "1d" || q.Get("start") != "1725148800000" || q.Get("end") != "1756684800000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1756684800000,"item":[
			{"date_ms":1725148800000,"main_net":1234567.89,"super_large_net":100.5}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.CapitalFlowHistorical(context.Background(), "600519.SH", "1d", 1725148800000, 1756684800000)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1756684800000 || len(items) != 1 || items[0]["main_net"] != 1234567.89 {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
	if _, _, err := c.CapitalFlowHistorical(context.Background(), "600519.SH", "1d", 100, 50); err == nil {
		t.Fatal("end < start 应报错")
	}
}

func TestCapitalFlowIntraday(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/capital-flow/intraday" || q.Get("thscode") != "600519.SH" ||
			q.Get("interval") != "5m" || q.Get("start") != "1795397400000" || q.Get("end") != "1795397460000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1795397460000,"item":[
			{"date_ms":1795397400000,"main_net":1000.5,"super_large_net":300.5}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.CapitalFlowIntraday(context.Background(), "600519.SH", "5m", 1795397400000, 1795397460000)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1795397460000 || len(items) != 1 || items[0]["main_net"] != 1000.5 {
		t.Fatalf("items = %v ts=%d", items, ts)
	}
	if _, _, err := c.CapitalFlowIntraday(context.Background(), "600519.SH", "7m", 1, 2); err == nil {
		t.Fatal("非法 interval 应报错")
	}
}

func TestPriceHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/prices/historical" || q.Get("thscode") != "600519.SH" ||
			q.Get("interval") != "1d" || q.Get("adjust") != "none" ||
			q.Get("start") != "1716105600000" || q.Get("end") != "1747641600000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1747641600000,"item":[
			{"date_ms":1716134400000,"open_price":1680.0,"high_price":1701.2,"low_price":1670.5,
			 "close_price":1695.3,"volume":2810000,"turnover":4760000000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	bars, ts, err := c.PriceHistorical(context.Background(), "600519.SH", 1716105600000, 1747641600000, "none")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1747641600000 || len(bars) != 1 || bars[0].ClosePrice != 1695.3 || bars[0].Turnover != 4760000000 {
		t.Fatalf("bars = %+v ts=%d", bars, ts)
	}
}

func TestPriceHistoricalBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/prices/historical-batch" ||
			q.Get("thscodes") != "600519.SH,000001.SZ" || q.Get("interval") != "1w" ||
			q.Get("adjust") != "backward" || q.Get("start") != "1735660800000" || q.Get("end") != "1767196800000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"interval":"1w","adjust":"backward","item":[
			{"thscode":"600519.SH","timestamp":1767110400000,"item":[
				{"date_ms":1767110400000,"open_price":1611.602,"high_price":1626.602,
				 "low_price":1601.722,"close_price":1602.612,"volume":3142572,"turnover":5401389334.87}]},
			{"thscode":"000001.SZ","timestamp":null,"item":[]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	groups, err := c.PriceHistoricalBatch(context.Background(), []string{"600519.SH", "000001.SZ"}, "1w", 1735660800000, 1767196800000, "backward")
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].THSCode != "600519.SH" || groups[0].Timestamp == nil ||
		*groups[0].Timestamp != 1767110400000 || len(groups[0].Bars) != 1 || groups[0].Bars[0].ClosePrice != 1602.612 {
		t.Fatalf("groups = %+v", groups)
	}
	if groups[1].Timestamp != nil || len(groups[1].Bars) != 0 {
		t.Fatalf("empty group = %+v", groups[1])
	}
	if _, err := c.PriceHistoricalBatch(context.Background(), make([]string, 11), "1d", 0, 1, "forward"); err == nil {
		t.Fatal("超过 10 个代码应报错")
	}
}

func TestHighFrequencyIntraday(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/high-frequency/intraday" ||
			q.Get("thscode") != "886042.TI" || q.Get("date") != "2026-09-09" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1788917400000,"thscode":"886042.TI",
			"interval":"trend","item":[{"date_ms":1788917400000,"hf_direction":-0.03125}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.HighFrequencyIntraday(context.Background(), "886042.TI", "2026-09-09")
	if err != nil {
		t.Fatal(err)
	}
	if res.Timestamp == nil || *res.Timestamp != 1788917400000 || res.Interval != "trend" ||
		len(res.Items) != 1 || res.Items[0]["hf_direction"] != -0.03125 {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.HighFrequencyIntraday(context.Background(), "", ""); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestFundMarketSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/market/snapshot" ||
			r.URL.Query().Get("thscode") != "510300.SH,161725.SZ" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1784210584000,"item":[
			{"thscode":"510300.SH","ticker":"510300","last_price":4.753,"volume":1657822800,
			 "turnover":7909234100,"price_change_ratio_pct":-1.756924}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundMarketSnapshot(context.Background(), []string{"510300.SH", "161725.SZ"})
	if err != nil {
		t.Fatal(err)
	}
	if ts == nil || *ts != 1784210584000 || len(items) != 1 ||
		items[0]["last_price"] != 4.753 || items[0]["thscode"] != "510300.SH" {
		t.Fatalf("items = %+v ts=%v", items, ts)
	}
	if _, _, err := c.FundMarketSnapshot(context.Background(), nil); err == nil {
		t.Fatal("空代码应报错")
	}
}

func TestFundMarketHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/market/historical" || q.Get("thscode") != "510300.SH" ||
			q.Get("interval") != "1d" || q.Get("start") != "1626451200000" || q.Get("end") != "1784217600000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1784131200000,"thscode":"510300.SH",
			"interval":"1d","adjust":null,"item":[{"date_ms":1626624000000,"volume":332046160,
			"turnover":1709347700,"open_price":4.728,"high_price":4.769,"low_price":4.687,"close_price":4.759}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	bars, ts, err := c.FundMarketHistorical(context.Background(), "510300.SH", 1626451200000, 1784217600000)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1784131200000 || len(bars) != 1 || bars[0].ClosePrice != 4.759 || bars[0].Volume != 332046160 {
		t.Fatalf("bars = %+v ts=%d", bars, ts)
	}
	if _, _, err := c.FundMarketHistorical(context.Background(), "510300.SH", 100, 50); err == nil {
		t.Fatal("end < start 应报错")
	}
}

func TestFundMarketHistoricalBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/market/historical-batch" ||
			q.Get("thscodes") != "510300.SH,159915.SZ" || q.Get("interval") != "1d" ||
			q.Get("start") != "1626451200000" || q.Get("end") != "1784217600000" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"interval":"1d","adjust":null,"item":[
			{"thscode":"510300.SH","timestamp":1767110400000,"item":[
				{"date_ms":1767110400000,"volume":332046160,"turnover":1709347700,
				 "open_price":4.728,"high_price":4.769,"low_price":4.687,"close_price":4.759}]},
			{"thscode":"159915.SZ","timestamp":null,"item":[]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	groups, err := c.FundMarketHistoricalBatch(context.Background(), []string{"510300.SH", "159915.SZ"}, 1626451200000, 1784217600000)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].THSCode != "510300.SH" || groups[0].Timestamp == nil ||
		len(groups[0].Bars) != 1 || groups[0].Bars[0].OpenPrice != 4.728 || groups[1].Timestamp != nil {
		t.Fatalf("groups = %+v", groups)
	}
	if _, err := c.FundMarketHistoricalBatch(context.Background(), make([]string, 11), 0, 1); err == nil {
		t.Fatal("超过 10 个代码应报错")
	}
}

func TestFundProfileDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/profile/detail" || r.URL.Query().Get("thscode") != "025480.OF" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1784210313786,"item":[
			{"thscode":"025480.OF","ticker":"025480","fund_name":"沪深300A","estab_date":1767024000000,
			 "mgmt_name":"华夏基金管理有限公司","manager_name":"靖博灵","fund_scale":1234567890.12,
			 "unit_nav":1.2345,"manager_info":[],"main_index_thscode":"000300.SH"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundProfileDetail(context.Background(), "025480.OF")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1784210313786 || len(items) != 1 || items[0]["fund_name"] != "沪深300A" ||
		items[0]["unit_nav"] != 1.2345 || items[0]["estab_date"] != 1767024000000.0 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestFundOfferingsList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fund/offerings/list" || r.URL.Query().Get("subscribe") != "upcoming" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"item":[
			{"thscode":"025480.OF","ticker":"025480",
			 "subscription_start_ms":1786579200000,"subscription_end_ms":1787184000000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FundOfferingsList(context.Background(), "upcoming")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1786690800000 || len(items) != 1 || items[0]["thscode"] != "025480.OF" ||
		items[0]["subscription_end_ms"] != 1787184000000.0 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.FundOfferingsList(context.Background(), "closed"); err == nil {
		t.Fatal("非法 subscribe 应报错")
	}
}

func TestFundQuotaList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/quota/list" || q.Get("tab") != `["remen"]` || q.Get("buy") != "true" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":[{"name":"remen","sub_tab":[
			{"name":"all","fund_list":[{"thscode":"539001.OF","fund_name":"建信纳斯达克100指数(QDII)A人民币",
			 "quota":"10.00","year":"16.21","classify":["A","C","I"]}]}]}]}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	buy := true
	list, err := c.FundQuotaList(context.Background(), []string{"remen"}, &buy)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["name"] != "remen" {
		t.Fatalf("list = %+v", list)
	}
	if _, err := c.FundQuotaList(context.Background(), nil, nil); err == nil {
		t.Fatal("空 tab 应报错")
	}
}

func TestFuturesTradingSchedule(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/futures/calendar/trading-schedule" || q.Get("thscode") != "CU2601.SHF" ||
			q.Get("start_date") != "2026-01-09" || q.Get("end_date") != "2026-01-09" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1767888000000,"thscode":"CU2601.SHF",
			"trade_dates":["2026-01-09"],"regular_schedules":[{"start_date":"2026-01-01","end_date":"2026-12-31",
			"times":[{"start_time":"09:00","end_time":"10:15","offset":0,"trans_day_type":0,"type":"day"}]}],
			"special_schedules":[],"timezone":"Asia/Shanghai","daylight_saving_periods":[]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.FuturesTradingSchedule(context.Background(), "CU2601.SHF", "2026-01-09", "2026-01-09")
	if err != nil {
		t.Fatal(err)
	}
	if res.Timestamp != 1767888000000 || res.Timezone != "Asia/Shanghai" ||
		len(res.TradeDates) != 1 || res.TradeDates[0] != "2026-01-09" ||
		len(res.RegularSchedules) != 1 || len(res.SpecialSchedules) != 0 {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.FuturesTradingSchedule(context.Background(), "CU2601.SHF", "2026-01-10", "2026-01-09"); err == nil {
		t.Fatal("end < start 应报错")
	}
}

func TestOptionsSessionTimeline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/options/calendar/session-timeline" ||
			r.URL.Query().Get("thscode") != "IO2601-C-4000.CFE" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"thscode":"IO2601-C-4000.CFE",
			"trade_date":"2026-09-10","timezone":"Asia/Shanghai",
			"trade_stages":[{"name":"集合竞价","start_time":"09:25","end_time":"09:30"}],
			"exchange_sessions":[{"start_time":"09:30","end_time":"11:30"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.OptionsSessionTimeline(context.Background(), "IO2601-C-4000.CFE")
	if err != nil {
		t.Fatal(err)
	}
	if res.Timestamp != 1789036800000 || res.TradeDate != "2026-09-10" || res.Timezone != "Asia/Shanghai" ||
		len(res.TradeStages) != 1 || len(res.ExchangeSessions) != 1 {
		t.Fatalf("res = %+v", res)
	}
}

func TestASharesBalanceSheets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/financials/balance-sheets" || q.Get("thscode") != "000858.SZ" ||
			q.Get("period") != "quarterly" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		if q.Get("start") != "" {
			if q.Get("start") != "1700000000000" || q.Get("end") != "1735574400000" || q.Get("limit") != "" {
				t.Errorf("区间模式参数错误: %v", q)
			}
		} else if q.Get("limit") != "3" {
			t.Errorf("limit 模式参数错误: %v", q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1735574400000,"item":[
			{"thscode":"000858.SZ","ticker":"000858","period":"quarterly","fiscal_year":2024,
			 "fiscal_period":"Q4","currency":"CNY","assets_total":250000000000,
			 "total_current_assets":200000000000,"holder_equity_total":190000000000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.ASharesBalanceSheets(context.Background(), "000858.SZ", "quarterly", 3, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1735574400000 || len(items) != 1 || items[0]["assets_total"] != 250000000000.0 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.ASharesBalanceSheets(context.Background(), "000858.SZ", "quarterly", 0, 1700000000000, 1735574400000); err != nil {
		t.Fatalf("区间模式报错: %v", err)
	}
	if _, _, err := c.ASharesBalanceSheets(context.Background(), "000858.SZ", "quarterly", 4, 1700000000000, 1735574400000); err == nil {
		t.Fatal("limit 与区间混用应报错")
	}
	if _, _, err := c.ASharesBalanceSheets(context.Background(), "000858.SZ", "annual", 0, 0, 1735574400000); err == nil {
		t.Fatal("仅传 end 应报错")
	}
}

func TestASharesIncomeStatements(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/financials/income-statements" || q.Get("thscode") != "600519.SH" ||
			q.Get("period") != "annual" || q.Get("limit") != "3" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1735574400000,"item":[
			{"thscode":"600519.SH","fiscal_year":2024,"fiscal_period":"Q4","currency":"CNY",
			 "total_revenue":170000000000,"operating_profit":120000000000,"net_profit":86000000000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.ASharesIncomeStatements(context.Background(), "600519.SH", "annual", 3, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1735574400000 || len(items) != 1 || items[0]["net_profit"] != 86000000000.0 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.ASharesIncomeStatements(context.Background(), "600519.SH", "annual", 3, 1, 2); err == nil {
		t.Fatal("limit 与区间混用应报错")
	}
}

func TestASharesCashFlowStatements(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/financials/cash-flow-statements" || q.Get("thscode") != "600519.SH" ||
			q.Get("period") != "quarterly" || q.Get("start") != "1700000000000" || q.Get("end") != "1735574400000" ||
			q.Get("limit") != "" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1735574400000,"item":[
			{"thscode":"600519.SH","fiscal_year":2024,"fiscal_period":"Q4","currency":"CNY",
			 "operating_cash_flow_net":50000000000,"investing_cash_flow_net":-8000000000,
			 "financing_cash_flow_net":-12000000000,"cash_equivalent_increase":30000000000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.ASharesCashFlowStatements(context.Background(), "600519.SH", "quarterly", 0, 1700000000000, 1735574400000)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1735574400000 || len(items) != 1 || items[0]["operating_cash_flow_net"] != 50000000000.0 {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.ASharesCashFlowStatements(context.Background(), "", "annual", 0, 0, 0); err == nil {
		t.Fatal("空 thscode 应报错")
	}
}

func TestASharesBalanceSheetsBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/financials/balance-sheets-batch" ||
			q.Get("thscodes") != "600519.SH,000858.SZ" || q.Get("period") != "annual" || q.Get("limit") != "4" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"item":[
			{"thscode":"600519.SH","timestamp":1735574400000,"item":[
				{"thscode":"600519.SH","fiscal_year":2024,"fiscal_period":"Q4","assets_total":250000000000}]},
			{"thscode":"000858.SZ","timestamp":null,"item":[]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	groups, err := c.ASharesBalanceSheetsBatch(context.Background(), []string{"600519.SH", "000858.SZ"}, "annual", 4, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].Timestamp == nil || *groups[0].Timestamp != 1735574400000 ||
		len(groups[0].Items) != 1 || groups[0].Items[0]["assets_total"] != 250000000000.0 ||
		groups[1].Timestamp != nil || len(groups[1].Items) != 0 {
		t.Fatalf("groups = %+v", groups)
	}
	if _, err := c.ASharesBalanceSheetsBatch(context.Background(), make([]string, 11), "annual", 0, 0, 0); err == nil {
		t.Fatal("超过 10 个代码应报错")
	}
}

func TestASharesIncomeStatementsBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/financials/income-statements-batch" ||
			q.Get("thscodes") != "600519.SH,000858.SZ" || q.Get("period") != "quarterly" ||
			q.Get("start") != "1700000000000" || q.Get("end") != "1735574400000" || q.Get("limit") != "" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"item":[
			{"thscode":"600519.SH","timestamp":1735574400000,"item":[
				{"thscode":"600519.SH","fiscal_year":2024,"fiscal_period":"Q4","net_profit":86000000000}]},
			{"thscode":"000858.SZ","timestamp":null,"item":[]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	groups, err := c.ASharesIncomeStatementsBatch(context.Background(), []string{"600519.SH", "000858.SZ"}, "quarterly", 0, 1700000000000, 1735574400000)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].Timestamp == nil || len(groups[0].Items) != 1 ||
		groups[0].Items[0]["net_profit"] != 86000000000.0 || groups[1].Timestamp != nil {
		t.Fatalf("groups = %+v", groups)
	}
}

func TestNewConcepts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share-index/baseinfo/new-concepts" || q.Get("page") != "2" || q.Get("size") != "15" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"item":[
			{"record_id":38306,"concept_code":"886113","thscode":null,"name":"2026三季报预增","created_at":1791532812000}],
			"pagination":{"page":2,"size":15,"total":60,"has_next":true}}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.NewConcepts(context.Background(), 2, 99)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].Name != "2026三季报预增" || res.Items[0].THSCode != nil ||
		res.Items[0].CreatedAt != 1791532812000 || res.Pagination.Total != 60 || !res.Pagination.HasNext {
		t.Fatalf("res = %+v", res)
	}
}

func TestFundNewsArticleList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/fund/news/article-list" || q.Get("thscode") != "510300.SH" ||
			q.Get("limit") != "20" || q.Get("offset") != "cursor-1" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"limit":20,"offset":"next-page-cursor",
			"has_more":false,"item":[{"id":"article-001","content_type":"news","title":"基金资讯标题",
			"summary":"基金资讯摘要","source":"公开资讯","url":"https://example.com/article-001",
			"image_url":null,"author":"编辑部","publish_time_ms":1786687200000}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.FundNewsArticleList(context.Background(), "510300.SH", 20, "cursor-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Offset != "next-page-cursor" || res.HasMore || res.Limit != 20 ||
		len(res.Items) != 1 || res.Items[0].Title != "基金资讯标题" || res.Items[0].ImageURL != nil ||
		res.Items[0].PublishTimeMS != 1786687200000 {
		t.Fatalf("res = %+v", res)
	}
}

func TestFuturesVarietiesList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/varieties/list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"variety_code":"CU","quote_code":"CU","name":"沪铜","exchange_code":"SHFE",
			 "exchange_name":"上海期货交易所","has_night_session":true,"margin_rate":0.12,
			 "main_contract_thscode":"CU2601.SHF","tick_size":10,"contract_multiplier":5,
			 "capital_flow":null,"trade_sessions":[]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FuturesVarietiesList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 1 || items[0]["name"] != "沪铜" ||
		items[0]["has_night_session"] != true || items[0]["capital_flow"] != nil {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestAuctionSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/auction/snapshot" ||
			q.Get("thscodes") != "600519.SH,000001.SZ" || q.Get("stage") != "live" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786689000000,"auction_phase":"live",
			"data_status":"ready","total":1,"item":[{"thscode":"600519.SH","ticker":"600519",
			"name":"贵州茅台","auction_price":1421.0,"auction_pct":0.35,"auction_volume":12600,
			"auction_amount":17904600,"pre_close_price":1416.04}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.AuctionSnapshot(context.Background(), []string{"600519.SH", "000001.SZ"}, "live")
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.AuctionPhase != "live" || len(res.Items) != 1 ||
		res.Items[0]["auction_price"] != 1421.0 || res.Items[0]["name"] != "贵州茅台" {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.AuctionSnapshot(context.Background(), nil, "final"); err == nil {
		t.Fatal("空代码应报错")
	}
}

func TestLimitUpPool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/limit-up-pool" || q.Get("date_ms") != "1748102400000" ||
			q.Get("page") != "2" || q.Get("size") != "200" || q.Get("sort_field") != "limit_up_time" ||
			q.Get("sort_dir") != "asc" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1748102400000,
			"pagination":{"total":126,"pages":3,"size":200,"page":2},
			"item":[{"thscode":"603986.SH","ticker":"603986","name":"兆易创新","is_st":false,
			 "last_price":118.23,"price_change_ratio_pct":10.0008,"limit_up_time":"09:34",
			 "limit_up_reason":"存储芯片","continue_day_text":"2连板","continue_day_cnt":2}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.LimitUpPool(context.Background(), 1748102400000, 2, 999, "limit_up_time", "asc")
	if err != nil {
		t.Fatal(err)
	}
	if res.Pagination.Total != 126 || res.Pagination.Page != 2 || len(res.Items) != 1 ||
		res.Items[0]["continue_day_cnt"] != 2.0 || res.Items[0]["name"] != "兆易创新" {
		t.Fatalf("res = %+v", res)
	}
}

func TestLimitDownPool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/limit-down-pool" || q.Get("date_ms") != "" ||
			q.Get("page") != "1" || q.Get("size") != "50" ||
			q.Get("sort_field") != "last_limit_time" || q.Get("sort_dir") != "desc" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,
			"pagination":{"total":1,"pages":1,"size":50,"page":1},
			"item":[{"thscode":"600000.SH","ticker":"600000","name":"示例股票",
			 "last_price":9.8,"price_change_ratio_pct":-10.0,"last_limit_time":"14:57"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.LimitDownPool(context.Background(), 0, 0, 0, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Pagination.Total != 1 || len(res.Items) != 1 ||
		res.Items[0]["price_change_ratio_pct"] != -10.0 || res.Items[0]["last_limit_time"] != "14:57" {
		t.Fatalf("res = %+v", res)
	}
}

func TestLimitUpLadder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/limit-up-ladder" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1748102400000,
			"window":{"length":30,"date_list":["20250620","20250619"],
			"board_caps":{"two_board":4,"three_board":4,"seven_over":4}},
			"item":[{"date":"20250620","boards":{"two_board":[
				{"thscode":"603986.SH","ticker":"603986","name":"兆易创新","board_num":2,
				 "seal_nextday":null,"sign_level":1}],
			 "three_board":[],"four_board":[],"five_board":[],"six_board":[],"seven_over":[]}}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.LimitUpLadder(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Window.Length != 30 || res.Window.BoardCaps["two_board"] != 4 || len(res.Items) != 1 ||
		len(res.Items[0].Boards["two_board"]) != 1 || res.Items[0].Boards["two_board"][0].Name != "兆易创新" ||
		res.Items[0].Boards["two_board"][0].SealNextday != nil {
		t.Fatalf("res = %+v", res)
	}
}

func TestAuctionShortTermBenchmark(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/auction/short-term-benchmark" ||
			r.URL.Query().Get("date") != "2026-08-14" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,"date":"2026-08-14",
			"date_ms":1786636800000,"item":[{"thscode":"600519.SH","ticker":"600519","name":"贵州茅台",
			"auction_pct":0.35,"tags":["高开","放量"]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.AuctionShortTermBenchmark(context.Background(), "2026-08-14")
	if err != nil {
		t.Fatal(err)
	}
	if res.Date != "2026-08-14" || res.DateMS != 1786636800000 || len(res.Items) != 1 ||
		res.Items[0].AuctionPct == nil || *res.Items[0].AuctionPct != 0.35 || len(res.Items[0].Tags) != 2 {
		t.Fatalf("res = %+v", res)
	}
}

func TestAnomalyAnalysisList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/anomaly-analysis-list" ||
			r.URL.Query().Get("tag_codes") != "SHARP_RISE,LIMIT_UP" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1751260800000,"item":[
			{"stock_name":"贵州茅台","analysis_content":"公司股价出现异动，相关解读内容以服务端快照为准。",
			 "keyword_list":["白酒","消费"],"thscode":"600519.SH","tag_name":"大涨"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.AnomalyAnalysisList(context.Background(), "SHARP_RISE,LIMIT_UP")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].THSCode != "600519.SH" || res.Items[0].TagName != "大涨" ||
		len(res.Items[0].KeywordList) != 2 {
		t.Fatalf("res = %+v", res)
	}
}

func TestAnomalyAnalysisStock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/anomaly-analysis-stock" ||
			r.URL.Query().Get("thscodes") != "600519.SH,000001.SZ" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1751260800000,"item":[
			{"stock_name":"贵州茅台","analysis_content":"公司股价出现异动。","keyword_list":["白酒"],
			 "thscode":"600519.SH","tag_name":"大涨"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.AnomalyAnalysisStock(context.Background(), []string{"600519.SH", "000001.SZ"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].StockName != "贵州茅台" || res.Items[0].TagName != "大涨" {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.AnomalyAnalysisStock(context.Background(), nil); err == nil {
		t.Fatal("空代码应报错")
	}
}

func TestMarketDumpURLs(t *testing.T) {
	paths := map[string]bool{
		"/api/dump/market-dumps/daily-k/download-url":            false,
		"/api/dump/market-dumps/daily-k-10d/download-url":        false,
		"/api/dump/market-dumps/adjustment-factors/download-url": false,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := paths[r.URL.Path]; !ok {
			t.Errorf("unexpected path = %s", r.URL.Path)
		}
		paths[r.URL.Path] = true
		_, _ = w.Write([]byte(`{"code":0,"data":{"presigned_url":"https://s3.example.com/dump.parquet?x=1",
			"presigned_url_expires_at":"2026-12-23T10:05:00Z"}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	ctx := context.Background()
	for name, fn := range map[string]func(context.Context) (*MarketDumpURL, error){
		"daily-k":            c.MarketDumpDailyKURL,
		"daily-k-10d":        c.MarketDumpDailyK10DURL,
		"adjustment-factors": c.MarketDumpAdjustmentFactorsURL,
	} {
		res, err := fn(ctx)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.PresignedURL != "https://s3.example.com/dump.parquet?x=1" ||
			res.PresignedURLExpiresAt != "2026-12-23T10:05:00Z" {
			t.Fatalf("%s: res = %+v", name, res)
		}
	}
	for p, called := range paths {
		if !called {
			t.Errorf("path 未被调用: %s", p)
		}
	}
}

func TestASharesCashFlowStatementsBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/financials/cash-flow-statements-batch" ||
			q.Get("thscodes") != "600519.SH,000858.SZ" || q.Get("period") != "annual" || q.Get("limit") != "4" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"item":[
			{"thscode":"600519.SH","timestamp":1735574400000,"item":[
				{"thscode":"600519.SH","fiscal_year":2024,"operating_cash_flow_net":50000000000}]},
			{"thscode":"000858.SZ","timestamp":null,"item":[]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	groups, err := c.ASharesCashFlowStatementsBatch(context.Background(), []string{"600519.SH", "000858.SZ"}, "annual", 4, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].Timestamp == nil || len(groups[0].Items) != 1 ||
		groups[0].Items[0]["operating_cash_flow_net"] != 50000000000.0 || groups[1].Timestamp != nil {
		t.Fatalf("groups = %+v", groups)
	}
}

func TestLimitBreakPool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/limit-break-pool" || q.Get("date_ms") != "1786690800000" ||
			q.Get("page") != "1" || q.Get("size") != "50" || q.Get("sort_field") != "open_times" ||
			q.Get("sort_dir") != "desc" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1786690800000,
			"pagination":{"total":1,"pages":1,"size":50,"page":1},
			"item":[{"thscode":"000001.SZ","ticker":"000001","name":"示例股票","last_price":12.5,
			 "price_change_ratio_pct":7.6,"open_times":3,"turnover_ratio_pct":8.1}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.LimitBreakPool(context.Background(), 1786690800000, 0, 0, "open_times", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Pagination.Total != 1 || len(res.Items) != 1 || res.Items[0]["open_times"] != 3.0 {
		t.Fatalf("res = %+v", res)
	}
}

func TestSkyrocketList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/a-share/special-data/skyrocket-list" ||
			q.Get("period") != "hour" || q.Get("limit") != "100" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1748102400000,"item":[
			{"thscode":"603822.SH","ticker":"603822","name":"嘉澳环保","rank":1,
			 "heat":"1941909","rank_change":7,"rank_trend":"up"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.SkyrocketList(context.Background(), "hour", 999)
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1748102400000 || len(items) != 1 || items[0].Name != "嘉澳环保" ||
		items[0].RankChange != 7 || items[0].RankTrend != "up" {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestFuturesSessionTimeline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/calendar/session-timeline" ||
			r.URL.Query().Get("thscode") != "CU2601.SHF" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"thscode":"CU2601.SHF",
			"trade_date":"2026-09-10","timezone":"Asia/Shanghai",
			"trade_stages":[{"trade_period":"day","trade_ranges":[{"begin_time":1789041000000,"end_time":1789044600000}]}],
			"exchange_sessions":[{"trade_phase":"auction","phase_range":[{"begin_time":1789040400000,"end_time":1789041000000}]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.FuturesSessionTimeline(context.Background(), "CU2601.SHF")
	if err != nil {
		t.Fatal(err)
	}
	if res.TradeDate != "2026-09-10" || res.Timezone != "Asia/Shanghai" ||
		len(res.TradeStages) != 1 || len(res.ExchangeSessions) != 1 {
		t.Fatalf("res = %+v", res)
	}
}

func TestFuturesVarietyPlatesList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/futures/variety-plates/list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"variety_code":"CU","name":"沪铜","plate_level":1,"plate_name":"有色金属"},
			{"variety_code":null,"name":"其他","plate_level":2,"plate_name":"综合"}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FuturesVarietyPlatesList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 2 || items[0].VarietyCode == nil ||
		*items[0].VarietyCode != "CU" || items[0].PlateName != "有色金属" ||
		items[1].VarietyCode != nil {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
}

func TestFuturesFundamentalsIndicatorsHistorical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/futures/fundamentals/indicators-historical" ||
			q.Get("indicator_ids") != "2825232,2825233" ||
			q.Get("start_date") != "2026-01-01" || q.Get("end_date") != "2026-09-01" {
			t.Errorf("path=%s params=%v", r.URL.Path, q)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"timestamp":1789036800000,"item":[
			{"indicator_id":"2825232","observations":[{"date":"2026-08-28","value":50},{"date":null,"value":null}]}]}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	items, ts, err := c.FuturesFundamentalsIndicatorsHistorical(context.Background(), []string{"2825232", "2825233"}, "2026-01-01", "2026-09-01")
	if err != nil {
		t.Fatal(err)
	}
	if ts != 1789036800000 || len(items) != 1 || items[0].IndicatorID == nil ||
		*items[0].IndicatorID != "2825232" || len(items[0].Observations) != 2 ||
		items[0].Observations[0].Value == nil || *items[0].Observations[0].Value != 50 ||
		items[0].Observations[1].Date != nil || items[0].Observations[1].Value != nil {
		t.Fatalf("items = %+v ts=%d", items, ts)
	}
	if _, _, err := c.FuturesFundamentalsIndicatorsHistorical(context.Background(), nil, "2026-01-01", "2026-09-01"); err == nil {
		t.Fatal("空指标应报错")
	}
}

func TestDragonTigerDepartmentClassicRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/a-share/special-data/dragon-tiger-department-classic-record" ||
			r.URL.Query().Get("department_id") != "Q1218139C1" {
			t.Errorf("path=%s params=%v", r.URL.Path, r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"department_id":"Q1218139C1",
			"department_name":"高盛(中国)上海浦东新区世纪大道证券营业部","organization_id":"Q1218139C1",
			"classic_record":{"thscode":"603272.SH","name":"*ST联翔","board_pattern":"24天14板"}}}`))
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	res, err := c.DragonTigerDepartmentClassicRecord(context.Background(), "Q1218139C1")
	if err != nil {
		t.Fatal(err)
	}
	if res.DepartmentName == nil || *res.DepartmentName == "" || res.ClassicRecord == nil ||
		res.ClassicRecord.BoardPattern != "24天14板" || res.ClassicRecord.Name != "*ST联翔" {
		t.Fatalf("res = %+v", res)
	}
	if _, err := c.DragonTigerDepartmentClassicRecord(context.Background(), ""); err == nil {
		t.Fatal("空 department_id 应报错")
	}
}

func TestHKShareIPO(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/hk-share/ipo/application-list":
			if q.Get("page") != "2" {
				t.Errorf("application page = %s", q.Get("page"))
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"item":[
				{"company_name":"Pinnacle Marine Holdings Ltd","application_date":"2026-10-08"},
				{"company_name":"No Date Ltd","application_date":null}],
				"pagination":{"page":2,"size":50,"total":null,"has_next":true}}}`))
		case "/api/hk-share/ipo/calendar-list":
			if q.Get("status") != "subscribable" {
				t.Errorf("calendar status = %s", q.Get("status"))
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"status":"subscribable","item":[
				{"issue_code":"HK6157","thscode":null,"name":"瘦西湖文旅","listing_date":null,
				 "issue_price":null,"currency":"HKD","subscription_end_date":"2026-10-20",
				 "entry_fee":5121.14,"issue_price_text":"3.92-5.07"}]}}`))
		case "/api/hk-share/ipo/issue-detail":
			if q.Get("issue_code") != "HK2636" {
				t.Errorf("issue_code = %s", q.Get("issue_code"))
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"issue_code":"HK2636","currency":"HKD",
				"issue_price_range":{"lower":35.3,"upper":38.8},"lot_size":100,"entry_fee":3919.13}}`))
		default:
			t.Errorf("unexpected path = %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := New("k", time.Second)
	c.baseURL = srv.URL
	ctx := context.Background()

	apps, err := c.HKIPOApplicationList(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps.Items) != 2 || apps.Items[0].ApplicationDate == nil || apps.Items[1].ApplicationDate != nil ||
		apps.Pagination.Total != nil || !apps.Pagination.HasNext {
		t.Fatalf("apps = %+v", apps)
	}

	cal, err := c.HKIPOCalendarList(ctx, "subscribable")
	if err != nil {
		t.Fatal(err)
	}
	if cal.Status != "subscribable" || len(cal.Items) != 1 || cal.Items[0].THSCode != nil ||
		cal.Items[0].IssuePrice != nil || cal.Items[0].EntryFee == nil || *cal.Items[0].EntryFee != 5121.14 {
		t.Fatalf("cal = %+v", cal)
	}

	detail, err := c.HKIPOIssueDetail(ctx, "HK2636")
	if err != nil {
		t.Fatal(err)
	}
	if detail.IssuePriceRange == nil || detail.IssuePriceRange.Upper == nil ||
		*detail.IssuePriceRange.Upper != 38.8 || detail.LotSize == nil || *detail.LotSize != 100 {
		t.Fatalf("detail = %+v", detail)
	}

	if _, err := c.HKIPOCalendarList(ctx, "closed"); err == nil {
		t.Fatal("非法 status 应报错")
	}
	if _, err := c.HKIPOIssueDetail(ctx, ""); err == nil {
		t.Fatal("空 issue_code 应报错")
	}
}
