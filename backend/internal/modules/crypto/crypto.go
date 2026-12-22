// Package crypto 迁移「加密观察」快照。
//
// 数据源分工：CoinLore 提供榜单与元数据，Gate.io 提供实时价格覆盖层；
// 市值按实时价 × 流通量重算，成交额保持 CoinLore 全市场口径。
// 不落库；15s 缓存由路由负责，另存 last_good 作抓空兜底。
package crypto

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/cache"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/numutil"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

const (
	topN        = 60
	lastGoodKey = "crypto:last_good"
)

var (
	lastGoodTTL = 7 * 24 * time.Hour
	gateAliases = map[string]string{"WETH": "ETH", "WBNB": "BNB", "MATIC": "POL"}
)

// 数据源函数类型（便于注入与测试）。
type (
	TickersSource func(ctx context.Context) ([]map[string]any, error)
	GlobalSource  func(ctx context.Context) ([]map[string]any, error)
	GateSource    func(ctx context.Context) (map[string]map[string]any, error)
)

// Service 是加密观察业务逻辑。
type Service struct {
	cache   *cache.Cache
	now     func() time.Time
	tickers TickersSource
	global  GlobalSource
	gate    GateSource
}

// NewService 创建服务；cache 可为 nil（无 last_good 兜底）。
func NewService(c *cache.Cache) *Service {
	return &Service{cache: c, now: time.Now}
}

// WithSources 注入三个数据源。
func (s *Service) WithSources(tickers TickersSource, global GlobalSource, gate GateSource) *Service {
	s.tickers, s.global, s.gate = tickers, global, gate
	return s
}

// Snapshot 返回市值前 60 的加密货币快照与全市场概览。
func (s *Service) Snapshot(ctx context.Context) map[string]any {
	stamped := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)

	// 三路外部请求互不依赖：并发执行，总耗时约等于最慢的一路。
	var (
		rows      []map[string]any
		gate      = map[string]map[string]any{}
		rawGlobal []map[string]any
		wg        sync.WaitGroup
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		if s.tickers != nil {
			if got, err := s.tickers(ctx); err == nil {
				rows = got
			}
		}
	}()
	go func() {
		defer wg.Done()
		if s.gate != nil {
			if got, err := s.gate(ctx); err == nil && got != nil {
				gate = got
			}
		}
	}()
	go func() {
		defer wg.Done()
		if s.global != nil {
			if got, err := s.global(ctx); err == nil {
				rawGlobal = got
			}
		}
	}()
	wg.Wait()

	coins := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		sym := strings.ToUpper(strOf(r["symbol"]))
		g := gate[sym]
		if g == nil {
			g = gate[gateAliases[sym]]
		}
		coins = append(coins, s.coin(r, stamped, g))
	}
	sort.SliceStable(coins, func(i, j int) bool {
		return fOf(coins[i]["market_cap"]) > fOf(coins[j]["market_cap"])
	})

	global := globalOf(rawGlobal, stamped)

	pcts := make([]float64, 0, len(coins))
	up, down, flat := 0, 0, 0
	for _, c := range coins {
		p, ok := c["pct"].(float64)
		if !ok {
			continue
		}
		pcts = append(pcts, p)
		switch {
		case p > 0:
			up++
		case p < 0:
			down++
		default:
			flat++
		}
	}
	breadth := map[string]any{"up": up, "down": down, "flat": flat, "avg_pct": nil}
	if len(pcts) > 0 {
		sum := 0.0
		for _, p := range pcts {
			sum += p
		}
		breadth["avg_pct"] = numutil.Round(sum/float64(len(pcts)), 2)
	}

	result := map[string]any{
		"coins": coins, "global": global, "pool_size": topN, "breadth": breadth,
		"source": "coinlore", "updated_at": stamped, "error": nil, "stale": false,
	}
	if len(gate) > 0 {
		result["source"] = "coinlore+gate"
	} else {
		result["error"] = "实时行情源 Gate.io 暂不可用，价格回退 CoinLore（可能滞后）"
	}

	if len(coins) > 0 {
		s.saveLastGood(ctx, result)
		return result
	}
	if last := s.loadLastGood(ctx); last != nil {
		last["stale"] = true
		updated := last["updated_at"]
		if updated == nil {
			updated = "时间未知"
		}
		last["error"] = fmt.Sprintf("行情源暂无数据，显示上次成功快照（%v，北京时间）", updated)
		return last
	}
	return emptySnapshot("行情源暂无数据，且无历史快照可回退")
}

// coin 组装单币行情（Gate 覆盖价格/涨跌幅/市值）。
func (s *Service) coin(row map[string]any, stamped string, gate map[string]any) map[string]any {
	price := numOf(row["price_usd"])
	pct := numOf(row["percent_change_24h"])
	amount := numOf(row["volume24"])
	supply := numOf(row["csupply"])
	marketCap := numOf(row["market_cap_usd"])

	if gate != nil {
		if live := numOf(gate["last"]); live != nil && *live > 0 {
			price = live
			if supply != nil && *supply > 0 {
				mc := *price * *supply
				marketCap = &mc
			}
		}
		if livePct := numOf(gate["change_percentage"]); livePct != nil {
			pct = livePct
		}
		if amount == nil {
			amount = numOf(gate["quote_volume"])
		}
	}

	var change *float64
	if price != nil && pct != nil && *pct > -100 {
		v := math.Round((*price-*price/(1+*pct/100))*1e8) / 1e8
		change = &v
	}
	name := strOf(row["name"])
	if name == "" {
		name = strOf(row["symbol"])
	}
	return map[string]any{
		"code": strOf(row["symbol"]), "name": name,
		"rank": anyInt(intOf(row["rank"])), "price": anyNum(price),
		"change": anyNum(change), "pct": anyNum(pct),
		"pct_1h": anyNum(numOf(row["percent_change_1h"])),
		"pct_7d": anyNum(numOf(row["percent_change_7d"])),
		"amount": anyNum(amount), "market_cap": anyNum(marketCap), "updated_at": stamped,
	}
}

func globalOf(raw []map[string]any, stamped string) any {
	if len(raw) == 0 {
		return nil
	}
	g := raw[0]
	return map[string]any{
		"total_mcap": anyNum(numOf(g["total_mcap"])), "total_volume": anyNum(numOf(g["total_volume"])),
		"btc_d": anyNum(numOf(g["btc_d"])), "eth_d": anyNum(numOf(g["eth_d"])),
		"mcap_change": anyNum(numOf(g["mcap_change"])), "volume_change": anyNum(numOf(g["volume_change"])),
		"coins_count": anyInt(intOf(g["coins_count"])), "updated_at": stamped,
	}
}

func emptySnapshot(message string) map[string]any {
	return map[string]any{
		"coins": []map[string]any{}, "global": nil, "pool_size": topN,
		"breadth": map[string]any{"up": 0, "down": 0, "flat": 0, "avg_pct": nil},
		"source":  "coinlore", "updated_at": nil, "error": message, "stale": false,
	}
}

func (s *Service) saveLastGood(ctx context.Context, data map[string]any) {
	if s.cache == nil {
		return
	}
	s.cache.SetJSON(ctx, lastGoodKey, data, lastGoodTTL)
}

func (s *Service) loadLastGood(ctx context.Context) map[string]any {
	if s.cache == nil {
		return nil
	}
	var last map[string]any
	if !s.cache.GetJSON(ctx, lastGoodKey, &last) {
		return nil
	}
	return last
}

func strOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func numOf(v any) *float64 {
	switch x := v.(type) {
	case float64:
		return &x
	case int64:
		f := float64(x)
		return &f
	case string:
		if x == "" || x == "-" {
			return nil
		}
		var f float64
		if _, err := fmt.Sscanf(x, "%g", &f); err != nil {
			return nil
		}
		return &f
	default:
		return nil
	}
}

func intOf(v any) *int {
	f := numOf(v)
	if f == nil {
		return nil
	}
	n := int(*f)
	return &n
}

func fOf(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case *float64:
		if x != nil {
			return *x
		}
	}
	return 0
}

func anyNum(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func anyInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}
