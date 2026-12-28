package strategy

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/modules/review"
	"github.com/fireinrain/oneday-go/backend/internal/modules/review/storeadapter"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	sbase "github.com/fireinrain/oneday-go/backend/internal/strategy"
)

// AvoidKey 标记回避类信号。
const AvoidKey = "回避"

// PickInput 是选股请求。
type PickInput struct {
	Strategy     string         `json:"strategy"`
	Date         string         `json:"date"`
	BuyTiming    string         `json:"buy_timing"`
	Params       map[string]any `json:"params"`
	IncludeAvoid *bool          `json:"include_avoid"`
	TopN         int            `json:"top_n"`
}

func (in PickInput) normalized() PickInput {
	if in.Strategy == "" {
		in.Strategy = "stock-skill"
	}
	if in.BuyTiming == "" {
		in.BuyTiming = "auction"
	}
	if in.TopN == 0 {
		in.TopN = 60
	}
	if in.Params == nil {
		in.Params = map[string]any{}
	}
	return in
}

// SignalsForDate 跑单策略并只取信号日 d 的结果（去重、评分降序、截断）。
//
// 窗口必须是 (上一交易日, d]，否则依赖多日上下文的策略会静默返回空。
func (s *Service) SignalsForDate(ctx context.Context, strategyName, d string, params map[string]any, topN int) []sbase.Signal {
	dates, err := s.store.PoolDates(ctx)
	if err != nil {
		return nil
	}
	i := indexOf(dates, d)
	if i < 0 {
		return nil
	}
	ctxFrom := d
	if i > 0 {
		ctxFrom = dates[i-1]
	}
	raw, err := s.RunStrategy(ctx, strategyName, ctxFrom, d, params)
	if err != nil {
		// 真实异常不能静默变成「0 信号」。
		slog.Warn("picker: 策略运行失败", "strategy", strategyName, "date", d, "error", err)
		return nil
	}
	filtered := make([]sbase.Signal, 0, len(raw))
	for _, z := range raw {
		if z.Date == d {
			filtered = append(filtered, z)
		}
	}
	return dedupSignals(filtered, topN)
}

// RunPick 是工作台入口：校验交易日 → 跑策略 → 装配清单。
func (s *Service) RunPick(ctx context.Context, in PickInput) (map[string]any, error) {
	in = in.normalized()
	dates, err := s.store.PoolDates(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if indexOf(dates, in.Date) < 0 {
		return nil, apperr.BadRequest("交易日 " + in.Date + " 无数据，请先在『数据』页抓取")
	}
	uniq := s.SignalsForDate(ctx, in.Strategy, in.Date, in.Params, in.TopN)
	includeAvoid := true
	if in.IncludeAvoid != nil {
		includeAvoid = *in.IncludeAvoid
	}
	return s.BuildPicks(ctx, in.Strategy, in.Date, uniq, in.BuyTiming, includeAvoid)
}

// dedupSignals 同股同模式去重，按评分降序，截断 topN。
func dedupSignals(signals []sbase.Signal, topN int) []sbase.Signal {
	sorted := make([]sbase.Signal, len(signals))
	copy(sorted, signals)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Score > sorted[j].Score })

	seen := make(map[string]bool, len(sorted))
	uniq := make([]sbase.Signal, 0, len(sorted))
	for _, sig := range sorted {
		if stockcode.IsExcludedCode(sig.Code) {
			continue
		}
		k := sig.Code + "|" + sig.Mode
		if seen[k] {
			continue
		}
		seen[k] = true
		uniq = append(uniq, sig)
	}
	if topN > 0 && len(uniq) > topN {
		uniq = uniq[:topN]
	}
	return uniq
}

// EmptyReasonOf 返回无买点时的原因说明。
func EmptyReasonOf(strategyName, cycle string, uniq []sbase.Signal) string {
	if strategyName == "long-kong-long" && cycle == "退潮" {
		return "退潮/冰点：龙空龙纪律——强制空仓，不参与跟风与抄底。"
	}
	if cycle == "退潮" {
		return "退潮/冰点：该策略在当前环境无合格买点，建议降低仓位或空仓。"
	}
	if len(uniq) > 0 {
		allAvoid := true
		for _, sig := range uniq {
			if !strings.Contains(sig.Mode, AvoidKey) {
				allAvoid = false
				break
			}
		}
		if allAvoid {
			return "当日仅有『回避』类信号，无买点，建议空仓观察。"
		}
	}
	return "该交易日无符合所选策略的标的。"
}

// BuildPicks 把信号装配为可执行选股清单。
func (s *Service) BuildPicks(ctx context.Context, strategyName, d string,
	uniq []sbase.Signal, buyTiming string, includeAvoid bool) (map[string]any, error) {

	rows, err := s.rowMap(ctx, d)
	if err != nil {
		return nil, err
	}
	ov, err := review.NewService(storeadapter.NewFromSource(s.store), nil).DailyOverview(ctx, d)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	cycle := sbase.ClassifyCycle(ov.ZTCount, ov.DTCount, ov.SealRate, ov.MaxHeight, ov.AmountChg)

	missing := make([]string, 0)
	for _, sig := range uniq {
		if strings.TrimSpace(sig.Name) == "" {
			missing = append(missing, sig.Code)
		}
	}
	nameFallback := map[string]string{}
	if len(missing) > 0 {
		if names, err := s.store.StockNames(ctx); err == nil {
			for _, code := range missing {
				if n := names[code]; n != "" {
					nameFallback[code] = n
				}
			}
		}
	}

	// 一次性批量取所有入选股票当日的收盘价与次日开盘价，避免逐只读取全部历史日线。
	codes := make([]string, 0, len(uniq))
	seenCode := make(map[string]bool, len(uniq))
	for _, sig := range uniq {
		if !seenCode[sig.Code] {
			seenCode[sig.Code] = true
			codes = append(codes, sig.Code)
		}
	}
	klineInfo, err := s.store.KlineCloseAndNext(ctx, codes, d)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	picks := make([]map[string]any, 0, len(uniq))
	for _, sig := range uniq {
		row := rows[sig.Code]
		if row == nil {
			row = map[string]any{}
		}
		meta := parseMeta(sig.MetaJSON)
		mode := sig.Mode
		tradeable := !strings.Contains(mode, AvoidKey)

		var close, nopen, ndate any
		if info, ok := klineInfo[sig.Code]; ok {
			if info.Close != nil {
				close = *info.Close
			}
			if info.NextDate != nil {
				ndate = *info.NextDate
			}
			if info.NextOpen != nil {
				nopen = *info.NextOpen
			}
		}
		if close == nil {
			close = row["price"]
			if close == nil && sig.Price != 0 {
				close = sig.Price
			}
		}

		var gap any
		closeF := dbval.AsFloat(close)
		nopenF := dbval.AsFloat(nopen)
		if closeF != nil && nopenF != nil && *closeF != 0 {
			gap = numutil.Round((*nopenF/(*closeF)-1)*100, 2)
		}

		var refPrice any
		refLabel := "次日开盘竞价"
		if buyTiming == "close" {
			refPrice = close
			refLabel = "尾盘/收盘参考价"
		} else {
			refPrice = nopen
			if nopen == nil {
				refLabel = "待次日竞价"
			}
		}

		name := strings.TrimSpace(sig.Name)
		if name == "" {
			name = nameFallback[sig.Code]
		}
		picks = append(picks, map[string]any{
			"strategy":       sig.Strategy,
			"strategy_label": s.strategyLabel(sig.Strategy),
			"code":           sig.Code,
			"name":           name,
			"mode":           mode,
			"score":          sig.Score,
			"industry":       row["industry"],
			"consecutive":    row["consecutive"],
			"break_count":    row["break_count"],
			"turnover":       row["turnover"],
			"amount":         row["amount"],
			"seal_amt":       row["seal_amt"],
			"first_seal":     row["first_seal"],
			"pct":            row["pct"],
			"close":          close,
			"ref_price":      refPrice,
			"ref_label":      refLabel,
			"next_date":      ndate,
			"next_open":      nopen,
			"gap":            gap,
			"tradeable":      tradeable,
			"confirm":        meta["confirm"],
		})
	}

	if !includeAvoid {
		kept := picks[:0]
		for _, p := range picks {
			if p["tradeable"].(bool) {
				kept = append(kept, p)
			}
		}
		picks = kept
	}

	emptyReason := ""
	if len(picks) == 0 {
		emptyReason = EmptyReasonOf(strategyName, cycle, uniq)
	}

	return map[string]any{
		"date": d, "buy_timing": buyTiming, "cycle": cycle,
		"env": map[string]any{
			"date": ov.Date, "zt_count": ov.ZTCount, "dt_count": ov.DTCount,
			"zb_count": ov.ZBCount, "seal_rate": ov.SealRate, "max_height": ov.MaxHeight,
			"promotion_rate": ov.PromotionRate, "amount": ov.Amount, "amount_chg": ov.AmountChg,
		},
		"strategy": strategyName, "count": len(picks),
		"empty_reason": emptyReason, "picks": picks,
	}, nil
}

func (s *Service) rowMap(ctx context.Context, d string) (map[string]map[string]any, error) {
	rows := make(map[string]map[string]any)
	br, err := s.store.GetPool(ctx, store.PoolBreak, d, d)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	for _, x := range br {
		rows[dbval.String(x, "code")] = x
	}
	lu, err := s.store.GetPool(ctx, store.PoolLimitUp, d, d)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	for _, x := range lu {
		rows[dbval.String(x, "code")] = x
	}
	snaps, err := s.store.MarketSnapshot(ctx, d)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	for _, x := range snaps {
		code := dbval.String(x, "code")
		if _, ok := rows[code]; !ok {
			rows[code] = x
		}
	}
	return rows, nil
}

func (s *Service) strategyLabel(name string) string {
	for _, meta := range defaultRegistry {
		if meta.Name == name {
			return meta.Label
		}
	}
	return name
}

func parseMeta(raw string) map[string]any {
	out := map[string]any{}
	if raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		slog.Default().Debug("picker: 策略元数据解析失败，按空元数据继续", "error", err)
	}
	return out
}
