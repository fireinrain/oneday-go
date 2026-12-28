// Package game 迁移模拟游戏模块。
//
// 已迁移：新建（随机/指定代码、日线/分时）、纯判断/模拟交易、详情、历史、删除。
package game

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

const (
	feeRate   = 0.00025
	stampRate = 0.0005
	hidden    = "■■■■"
)

// NewInput 是新建训练请求。
type NewInput struct {
	Mode      string  `json:"mode"`
	Style     string  `json:"style"`
	Days      int     `json:"days"`
	WarmStart int     `json:"warm_start"`
	Blind     *bool   `json:"blind"`
	Code      string  `json:"code"`
	Capital   float64 `json:"capital"`
}

// ActionInput 是操作请求。
type ActionInput struct {
	Action  string  `json:"action"`
	Predict *string `json:"predict"`
	Trade   *string `json:"trade"`
}

// Service 是模拟游戏业务逻辑。
type Service struct {
	store        Store
	now          func() time.Time
	ensureKlines KlineEnsurer
	intraday     IntradayFetcher

	// 单实例进程内按会话串行化 Action，避免并发请求读到同一 day_index 重复推进。
	sessionMu sync.Map // map[int64]*sync.Mutex
}

func (s *Service) lockSession(sid int64) func() {
	v, _ := s.sessionMu.LoadOrStore(sid, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// NewService 创建服务。
func NewService(st Store) *Service {
	return &Service{store: st, now: time.Now}
}

// KlineEnsurer 确保某票区间日线已入库（由路由注入具体数据源）。
type KlineEnsurer func(ctx context.Context, code, start, end string) error

// IntradayFetcher 获取个股分时。
type IntradayFetcher func(ctx context.Context, code string) (marketdata.IntradayTrend, error)

// WithKlineEnsurer 注入日线补拉。
func (s *Service) WithKlineEnsurer(f KlineEnsurer) *Service {
	s.ensureKlines = f
	return s
}

// WithIntradayFetcher 注入分时抓取。
func (s *Service) WithIntradayFetcher(f IntradayFetcher) *Service {
	s.intraday = f
	return s
}

// pickKlineSpanDays 是随机选股时拉取日线的自然日跨度。
const pickKlineSpanDays = 620

// maxGameKlineDays 是训练会话最多需要的日线根数（与 days 的取值上限一致）。
const maxGameKlineDays = 500

// eligiblePrefixes 与 Python _eligible 的白名单一致（主板 + 创业板）。
var eligiblePrefixes = []string{"600", "601", "603", "605", "000", "001", "002", "003", "300", "301"}

// New 创建训练会话并返回快照。
func (s *Service) New(ctx context.Context, in NewInput) (map[string]any, error) {
	if in.Code != "" {
		if stockcode.IsExcludedCode(in.Code) {
			return nil, apperr.BadRequest("已按规则排除北交所/北证/新三板股票")
		}
		if normalized := stockcode.Normalize(in.Code); normalized != "" {
			in.Code = normalized
		}
	}
	mode := in.Mode
	if mode != "intraday" {
		mode = "daily"
	}
	style := in.Style
	if style != "verdict" && style != "trade" {
		style = "verdict"
	}
	days := ClampInt(in.Days, 5, 500)
	if in.Days == 0 {
		days = 60
	}
	warmStart := in.WarmStart
	if warmStart == 0 {
		warmStart = 30
	}
	capital := in.Capital
	if capital < 10000 {
		capital = 10000
	}
	blind := true
	if in.Blind != nil {
		blind = *in.Blind
	}

	var (
		code               string
		name               string
		bars               []map[string]any
		startDate, endDate string
	)

	if mode == "intraday" {
		if s.intraday == nil {
			return nil, apperr.New(502, 502, "分时数据源未配置")
		}
		tr, chosen, chosenName, err := s.pickIntraday(ctx, in.Code)
		if err != nil {
			return nil, err
		}
		code, name = chosen, chosenName
		bars = barsFromTrend(tr)
		startDate, endDate = intradayRange(tr, bars)
		warmStart = ClampInt(warmStart, 1, maxInt(1, len(bars)-1))
	} else {
		code = in.Code
		var rows []map[string]any
		if code != "" {
			if err := s.ensureDaily(ctx, code); err != nil {
				slog.Default().Warn("小游戏: 指定股票日线补齐失败，继续使用本地数据", "code", code, "error", err)
			}
			var kerr error
			rows, kerr = s.store.KlineRecent(ctx, code, maxGameKlineDays)
			if kerr != nil {
				return nil, apperr.Internal(kerr)
			}
			if len(rows) < 5 {
				return nil, apperr.BadRequest("该股票无本地日线，请先在『数据』页抓取该股票区间")
			}
			name = s.stockName(ctx, code)
		} else {
			var err error
			code, name, rows, err = s.pickDaily(ctx)
			if err != nil {
				return nil, err
			}
		}
		bars = barsFromRows(rows, days)
		warmStart = ClampInt(warmStart, 1, maxInt(1, len(bars)-1))
		if len(bars) > 0 {
			startDate, endDate = dbval.AsString(bars[0]["date"]), dbval.AsString(bars[len(bars)-1]["date"])
		}
	}

	if len(bars) < 5 {
		return nil, apperr.New(502, 502, "数据不足，无法训练")
	}
	warmStart = ClampInt(warmStart, 1, len(bars)-1)

	sid, err := s.store.CreateGameSession(ctx, capital, len(bars))
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if err := s.store.SaveGameBars(ctx, sid, bars); err != nil {
		return nil, apperr.Internal(err)
	}
	blindInt := 0
	if blind {
		blindInt = 1
	}
	if err := s.store.UpdateGameSession(ctx, sid, map[string]any{
		"mode": mode, "style": style, "blind": blindInt, "warm_start": warmStart,
		"code": code, "name": name, "day_index": warmStart,
		"start_date": startDate, "end_date": endDate,
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	if err := s.store.AddGameStep(ctx, sid, 0, map[string]any{
		"date": bars[0]["date"], "close": bars[0]["close"], "action": "init",
	}); err != nil {
		return nil, apperr.Internal(err)
	}

	session, err := s.store.GetGameSession(ctx, sid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return s.snapshot(ctx, session, bars, warmStart)
}

// ensureDaily 尽力保证日线覆盖最近窗口。
func (s *Service) ensureDaily(ctx context.Context, code string) error {
	if s.ensureKlines == nil {
		return nil
	}
	now := s.now().In(timeutil.CN)
	return s.ensureKlines(ctx, code,
		now.AddDate(0, 0, -pickKlineSpanDays).Format(timeutil.DateLayout),
		now.Format(timeutil.DateLayout))
}

// pickDaily 随机挑一只可选手并补齐日线。
func (s *Service) pickDaily(ctx context.Context) (string, string, []map[string]any, error) {
	codes, err := s.eligibleCodes(ctx)
	if err != nil {
		return "", "", nil, apperr.Internal(err)
	}
	if len(codes) == 0 {
		return "", "", nil, apperr.BadRequest("股票池为空，请先在『数据』页抓取全市场代码表")
	}
	for _, code := range codes {
		if err := s.ensureDaily(ctx, code); err != nil {
			continue
		}
		rows, err := s.store.KlineRecent(ctx, code, maxGameKlineDays)
		if err != nil || len(rows) < 20 {
			continue
		}
		name := s.stockName(ctx, code)
		return code, name, rows, nil
	}
	return "", "", nil, apperr.New(502, 502, "暂无可用的随机股票，请稍后重试")
}

// pickIntraday 随机尝试最多 8 只股票的分时。
func (s *Service) pickIntraday(ctx context.Context, code string) (marketdata.IntradayTrend, string, string, error) {
	if stockcode.IsExcludedCode(code) {
		return marketdata.IntradayTrend{}, "", "", apperr.BadRequest("已按规则排除北交所/北证/新三板股票")
	}
	if code != "" {
		name := s.stockName(ctx, code)
		tr, err := s.intraday(ctx, code)
		if err != nil {
			return marketdata.IntradayTrend{}, "", "", apperr.Upstream("分时拉取失败", err)
		}
		return tr, code, name, nil
	}
	codes, err := s.eligibleCodes(ctx)
	if err != nil {
		return marketdata.IntradayTrend{}, "", "", apperr.Internal(err)
	}
	if len(codes) == 0 {
		return marketdata.IntradayTrend{}, "", "", apperr.BadRequest("股票池为空，请先在『数据』页抓取全市场代码表")
	}
	var lastErr error
	for i, c := range codes {
		if i >= 8 {
			break
		}
		tr, err := s.intraday(ctx, c)
		if err != nil || len(tr.Points) == 0 {
			if err != nil {
				lastErr = err
			}
			continue
		}
		name := s.stockName(ctx, c)
		return tr, c, name, nil
	}
	return marketdata.IntradayTrend{}, "", "", apperr.Upstream("暂无可用的随机分时", lastErr)
}

// eligibleCodes 返回可做游戏对局的代码（主板/创业板、非 ST/退市），已随机打乱。
func (s *Service) eligibleCodes(ctx context.Context) ([]string, error) {
	names, err := s.store.StockNames(ctx)
	if err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(names))
	for code, name := range names {
		if stockcode.IsExcludedCode(code) || !hasAnyPrefix(code, eligiblePrefixes) {
			continue
		}
		upper := strings.ToUpper(name)
		if strings.Contains(upper, "ST") || strings.Contains(name, "退") {
			continue
		}
		codes = append(codes, code)
	}
	sort.Strings(codes)
	rand.Shuffle(len(codes), func(i, j int) { codes[i], codes[j] = codes[j], codes[i] })
	return codes, nil
}

// barsFromTrend 把分时点转成盲 K。
func barsFromTrend(tr marketdata.IntradayTrend) []map[string]any {
	bars := make([]map[string]any, 0, len(tr.Points))
	for i, p := range tr.Points {
		bars = append(bars, map[string]any{
			"day": i, "date": p.Time, "open": p.Open, "high": p.High,
			"low": p.Low, "close": p.Price, "volume": p.Volume, "amount": p.Amount,
		})
	}
	return bars
}

func intradayRange(tr marketdata.IntradayTrend, bars []map[string]any) (string, string) {
	if tr.Date != "" {
		return tr.Date, tr.Date
	}
	if len(bars) > 0 {
		d := dbval.AsString(bars[0]["date"])
		if len(d) >= 10 {
			d = d[:10]
		}
		d = strings.ReplaceAll(d, "-", "")
		return d, d
	}
	return "", ""
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// Action 推进一轮游戏。
func (s *Service) Action(ctx context.Context, sid int64, in ActionInput) (map[string]any, error) {
	unlock := s.lockSession(sid)
	defer unlock()
	sess, err := s.store.GetGameSession(ctx, sid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if sess == nil {
		return nil, apperr.NotFound("训练不存在")
	}
	if dbval.String(sess, "status") != "active" {
		return nil, apperr.BadRequest("训练已结束")
	}
	bars, err := s.store.GameBars(ctx, sid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	style := dbval.String(sess, "style")
	if style == "" {
		style = "verdict"
	}
	day := dbval.Int(sess, "day_index")
	ended := day >= len(bars)

	if in.Action == "finish" || ended {
		// 提前结束只结算到当前可见交易日；正常走完则 settledLen == len(bars)。
		settledLen := ClampInt(day, 1, len(bars))
		if err := s.finish(ctx, sid, sess, bars[:settledLen], settledLen); err != nil {
			return nil, err
		}
		s2, err := s.store.GetGameSession(ctx, sid)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		return s.snapshot(ctx, s2, bars, len(bars))
	}

	if style == "trade" {
		if in.Action != "trade" || in.Trade == nil || !contains([]string{"buy", "sell", "hold"}, *in.Trade) {
			return nil, apperr.BadRequest("模拟交易需选择 买入/卖出/观望 或 结束")
		}
		price := barClose(bars[day])
		if price == nil {
			return nil, apperr.BadRequest("K线数据缺失，无法交易")
		}
		switch *in.Trade {
		case "buy":
			if dbval.Int(sess, "position") > 0 {
				return nil, apperr.BadRequest("已持仓，须先卖出")
			}
			if err := s.executeBuy(ctx, sess, sid, *price, day, bars); err != nil {
				return nil, err
			}
		case "sell":
			if err := s.executeSell(ctx, sess, sid, *price, day, dbval.String(bars[day], "date")); err != nil {
				return nil, err
			}
		default:
			assets := round2(dbval.OrZero(dbval.Float(sess, "cash")) + float64(dbval.Int(sess, "position"))*(*price))
			if err := s.store.AddGameStep(ctx, sid, day, map[string]any{
				"date": dbval.String(bars[day], "date"), "close": *price, "action": "trade",
				"position": dbval.Int(sess, "position"), "cash": round2(dbval.OrZero(dbval.Float(sess, "cash"))),
				"assets": assets, "realized": round2(dbval.OrZero(dbval.Float(sess, "realized"))),
			}); err != nil {
				return nil, apperr.Internal(err)
			}
		}
	} else {
		if in.Action != "predict" || in.Predict == nil || (*in.Predict != "up" && *in.Predict != "down") {
			return nil, apperr.BadRequest("纯判断仅支持 预测涨/跌 或 结束")
		}
		price := barClose(bars[day])
		var prev *float64
		if day > 0 {
			prev = barClose(bars[day-1])
		}
		if price == nil || prev == nil {
			return nil, apperr.BadRequest("K线数据缺失，无法比较涨跌")
		}
		actual := "down"
		if *price >= *prev {
			actual = "up"
		}
		hit := 0
		if *in.Predict == actual {
			hit = 1
		}
		if err := s.store.AddGameStep(ctx, sid, day, map[string]any{
			"date": dbval.String(bars[day], "date"), "close": *price, "action": "predict",
			"predict": *in.Predict, "hit": hit,
		}); err != nil {
			return nil, apperr.Internal(err)
		}
	}

	newDay := day + 1
	if err := s.store.UpdateGameSession(ctx, sid, map[string]any{
		"day_index":  newDay,
		"position":   dbval.Int(sess, "position"),
		"cash":       dbval.OrZero(dbval.Float(sess, "cash")),
		"cost_basis": dbval.OrZero(dbval.Float(sess, "cost_basis")),
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	if newDay >= len(bars) {
		if err := s.finish(ctx, sid, sess, bars, len(bars)); err != nil {
			return nil, err
		}
	}
	s2, err := s.store.GetGameSession(ctx, sid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return s.snapshot(ctx, s2, bars, minInt(newDay, len(bars)))
}

// Detail 返回会话快照。
func (s *Service) Detail(ctx context.Context, sid int64) (map[string]any, error) {
	sess, err := s.store.GetGameSession(ctx, sid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if sess == nil {
		return nil, apperr.NotFound("训练不存在")
	}
	bars, err := s.store.GameBars(ctx, sid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	visible := ClampInt(dbval.Int(sess, "day_index"), 1, len(bars))
	if dbval.String(sess, "status") == "finished" {
		visible = len(bars)
	}
	return s.snapshot(ctx, sess, bars, visible)
}

// History 返回历史战绩分页。
func (s *Service) History(ctx context.Context, page, pageSize int) ([]map[string]any, int, int, error) {
	pageSize = ClampInt(pageSize, 1, 100)
	total, err := s.store.CountGameSessions(ctx)
	if err != nil {
		return nil, 0, 0, apperr.Internal(err)
	}
	pages := (total + pageSize - 1) / pageSize
	if pages < 1 {
		pages = 1
	}
	page = ClampInt(page, 1, pages)

	rows, err := s.store.ListGameSessions(ctx, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, 0, apperr.Internal(err)
	}
	out := make([]map[string]any, 0, len(rows))
	for _, sess := range rows {
		live := dbval.String(sess, "status") == "active"
		blind := dbval.Int(sess, "blind") != 0
		code, name := dbval.String(sess, "code"), dbval.String(sess, "name")
		if blind && live {
			code, name = hidden, hidden
		}
		metrics := map[string]any{}
		if raw := dbval.String(sess, "metrics_json"); raw != "" {
			if err := json.Unmarshal([]byte(raw), &metrics); err != nil {
				slog.Default().Debug("小游戏: metrics_json 解析失败，按空指标展示", "session", sess["id"], "error", err)
			}
		}
		out = append(out, map[string]any{
			"id": sess["id"], "mode": orDefault(dbval.String(sess, "mode"), "daily"),
			"style": orDefault(dbval.String(sess, "style"), "verdict"),
			"blind": blind, "code": code, "name": name,
			"days": sess["days"], "status": sess["status"],
			"start_date": sess["start_date"], "end_date": sess["end_date"],
			"final_assets": sess["final_assets"], "final_ret_pct": sess["final_ret_pct"],
			"created_at": sess["created_at"], "metrics": metrics,
		})
	}
	return out, total, pages, nil
}

// Remove 删除会话。
func (s *Service) Remove(ctx context.Context, sid int64) (int, error) {
	n, err := s.store.DeleteGameSession(ctx, sid)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	return n, nil
}

// ---- 结算与交易 ----

func (s *Service) finish(ctx context.Context, sid int64, sess map[string]any, bars []map[string]any, settleStepDay int) error {
	steps, err := s.store.GameSteps(ctx, sid)
	if err != nil {
		return apperr.Internal(err)
	}
	trades, err := s.store.GameTrades(ctx, sid)
	if err != nil {
		return apperr.Internal(err)
	}
	capital := dbval.OrZero(dbval.Float(sess, "capital"))
	style := dbval.String(sess, "style")

	if style == "trade" && dbval.Int(sess, "position") > 0 && len(bars) > 0 {
		last := bars[len(bars)-1]
		// 结算步骤放在 settleStepDay（已展示根数）而非最后一根 bar 的索引，
		// 避免覆盖用户最后一个交易/判断步骤。
		if err := s.executeSell(ctx, sess, sid, dbval.OrZero(barClose(last)), settleStepDay, dbval.String(last, "date")); err != nil {
			return err
		}
		steps, err = s.store.GameSteps(ctx, sid)
		if err != nil {
			return err
		}
		trades, err = s.store.GameTrades(ctx, sid)
		if err != nil {
			return err
		}
	}

	var (
		stats       map[string]any
		finalAssets float64
		finalRet    float64
	)
	if style == "trade" {
		stats = tradeStats(steps, trades, capital)
		bench := benchmarkRet(bars, ClampInt(dbval.Int(sess, "warm_start"), 1, maxInt(1, len(bars))), capital)
		for k, v := range bench {
			stats[k] = v
		}
		if stats["bench_ret_pct"] != nil && stats["ret_pct"] != nil {
			stats["excess_pct"] = numutil.Round(stats["ret_pct"].(float64)-stats["bench_ret_pct"].(float64), 2)
		} else {
			stats["excess_pct"] = nil
		}
		finalAssets = stats["final_assets"].(float64)
		finalRet = stats["ret_pct"].(float64)
	} else {
		stats = verdictStats(steps)
		finalAssets = float64(stats["total"].(int))
		finalRet = stats["hit_rate"].(float64)
	}

	raw, err := json.Marshal(stats)
	if err != nil {
		return fmt.Errorf("序列化对局统计失败: %w", err)
	}
	return s.store.UpdateGameSession(ctx, sid, map[string]any{
		"status": "finished", "final_assets": finalAssets, "final_ret_pct": finalRet,
		"position": dbval.Int(sess, "position"), "cash": dbval.OrZero(dbval.Float(sess, "cash")),
		"cost_basis":   dbval.OrZero(dbval.Float(sess, "cost_basis")),
		"metrics_json": string(raw), "finished_at": s.now().In(timeutil.CN).Format("2006-01-02T15:04:05"),
	})
}

func (s *Service) executeBuy(ctx context.Context, sess map[string]any, sid int64, price float64, day int, bars []map[string]any) error {
	cash := dbval.OrZero(dbval.Float(sess, "cash"))
	shares := int(cash/(price*100*(1+feeRate))) * 100
	if shares <= 0 {
		return apperr.BadRequest("现金不足，买不了 1 手")
	}
	cost := float64(shares) * price
	fee := round2(cost * feeRate)
	newCash := round2(cash - cost - fee)
	sess["position"] = shares
	sess["cost_basis"] = round2(cost + fee)
	sess["cash"] = newCash

	return s.store.AddGameStep(ctx, sid, day, map[string]any{
		"date": dbval.String(bars[day], "date"), "close": price, "action": "trade",
		"position": shares, "cash": newCash,
		"assets":   round2(newCash + float64(shares)*price),
		"realized": round2(dbval.OrZero(dbval.Float(sess, "realized"))),
	})
}

func (s *Service) executeSell(ctx context.Context, sess map[string]any, sid int64, price float64, day int, dateStr string) error {
	shares := dbval.Int(sess, "position")
	if shares <= 0 {
		return apperr.BadRequest("当前无持仓")
	}
	gross := float64(shares) * price
	fee := round2(gross * (feeRate + stampRate))
	proceeds := round2(gross - fee)
	costBasis := dbval.OrZero(dbval.Float(sess, "cost_basis"))
	buyPrice := costBasis / float64(shares)
	pnl := round2(proceeds - costBasis)
	newCash := round2(dbval.OrZero(dbval.Float(sess, "cash")) + proceeds)
	realized := round2(dbval.OrZero(dbval.Float(sess, "realized")) + pnl)

	sess["position"] = 0
	sess["cash"] = newCash
	sess["cost_basis"] = 0.0
	sess["realized"] = realized

	steps, err := s.store.GameSteps(ctx, sid)
	if err != nil {
		return err
	}
	buyDate := any(nil)
	prevPos := 0
	for _, st := range steps {
		pos := dbval.Int(st, "position")
		if pos > 0 && prevPos == 0 {
			buyDate = st["date"]
		}
		prevPos = pos
	}

	pnlPct := 0.0
	if shares > 0 && buyPrice != 0 {
		pnlPct = numutil.Round(pnl*100/(float64(shares)*buyPrice), 2)
	}
	if err := s.store.AddGameTrade(ctx, sid, map[string]any{
		"buy_date": buyDate, "sell_date": dateStr,
		"buy_price": numutil.Round(buyPrice, 3), "sell_price": numutil.Round(price, 3),
		"shares": shares, "pnl": pnl, "pnl_pct": pnlPct,
	}); err != nil {
		return apperr.Internal(err)
	}
	return s.store.AddGameStep(ctx, sid, day, map[string]any{
		"date": dateStr, "close": price, "action": "trade",
		"position": 0, "cash": newCash, "assets": newCash, "realized": realized,
	})
}

// ---- 快照与统计 ----

func (s *Service) snapshot(ctx context.Context, sess map[string]any, bars []map[string]any, visible int) (map[string]any, error) {
	if sess == nil {
		return nil, apperr.NotFound("训练不存在")
	}
	sid := int64(dbval.Int(sess, "id"))
	steps, err := s.store.GameSteps(ctx, sid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	trades, err := s.store.GameTrades(ctx, sid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	style := dbval.String(sess, "style")
	capital := dbval.OrZero(dbval.Float(sess, "capital"))

	finished := dbval.String(sess, "status") == "finished"
	var stats map[string]any
	if finished && dbval.String(sess, "metrics_json") != "" {
		var stored map[string]any
		if err := json.Unmarshal([]byte(dbval.String(sess, "metrics_json")), &stored); err == nil && len(stored) > 0 {
			stats = stored
		}
	}
	if stats == nil {
		if style == "trade" {
			stats = tradeStats(steps, trades, capital)
			if finished {
				bench := benchmarkRet(bars, ClampInt(dbval.Int(sess, "warm_start"), 1, maxInt(1, len(bars))), capital)
				for k, v := range bench {
					stats[k] = v
				}
				if stats["bench_ret_pct"] != nil && stats["ret_pct"] != nil {
					stats["excess_pct"] = numutil.Round(stats["ret_pct"].(float64)-stats["bench_ret_pct"].(float64), 2)
				}
			}
		} else {
			stats = verdictStats(steps)
		}
	}

	cur := ClampInt(visible, 1, maxInt(1, len(bars)))
	var curClose any
	if len(bars) > 0 {
		curClose = bars[cur-1]["close"]
	}

	blind := dbval.Int(sess, "blind") != 0
	live := dbval.String(sess, "status") == "active"
	code, name := dbval.String(sess, "code"), dbval.String(sess, "name")
	sessionView := make(map[string]any, len(sess))
	for k, v := range sess {
		sessionView[k] = v
	}
	if blind && live {
		code, name = hidden, hidden
		// session 原对象包含真实 code/name，双盲期间必须返回脱敏副本。
		sessionView["code"] = hidden
		sessionView["name"] = hidden
	}

	shownBars := bars
	if cur <= len(bars) {
		shownBars = bars[:cur]
	}
	if blind && live {
		stripped := make([]map[string]any, 0, len(shownBars))
		for _, b := range shownBars {
			clone := make(map[string]any, len(b))
			for k, v := range b {
				clone[k] = v
			}
			clone["date"] = ""
			clone["amount"] = nil
			stripped = append(stripped, clone)
		}
		shownBars = stripped
	}

	return map[string]any{
		"session":       sessionView,
		"bars":          shownBars,
		"bar_count":     len(shownBars),
		"visible":       cur,
		"steps":         steps,
		"trades":        trades,
		"stats":         stats,
		"status":        sess["status"],
		"current_close": curClose,
		"blind":         blind,
		"shown_code":    code,
		"shown_name":    name,
	}, nil
}

func verdictStats(steps []map[string]any) map[string]any {
	total, correct, maxStreak, cur := 0, 0, 0, 0
	for _, st := range steps {
		if dbval.String(st, "action") != "predict" {
			continue
		}
		hit, ok := st["hit"]
		if !ok || hit == nil {
			continue
		}
		total++
		if dbval.Int(st, "hit") != 0 {
			correct++
			cur++
			if cur > maxStreak {
				maxStreak = cur
			}
		} else {
			cur = 0
		}
	}
	lastStreak := 0
	for i := len(steps) - 1; i >= 0; i-- {
		st := steps[i]
		if dbval.String(st, "action") != "predict" || st["hit"] == nil {
			break
		}
		if dbval.Int(st, "hit") == 0 {
			break
		}
		lastStreak++
	}
	hitRate := 0.0
	if total > 0 {
		hitRate = numutil.Round(float64(correct)*100/float64(total), 2)
	}
	return map[string]any{
		"style": "verdict", "total": total, "correct": correct, "hit_rate": hitRate,
		"max_streak": maxStreak, "last_streak": lastStreak,
	}
}

func tradeStats(steps, trades []map[string]any, capital float64) map[string]any {
	assets := make([]float64, 0, len(steps)+1)
	assets = append(assets, capital)
	for _, st := range steps {
		if v := dbval.Float(st, "assets"); v != nil {
			assets = append(assets, *v)
		}
	}
	peak, mdd := capital, 0.0
	if len(assets) > 0 {
		peak = assets[0]
	}
	for _, v := range assets {
		if v > peak {
			peak = v
		}
		if peak > 0 {
			if dd := (peak - v) / peak * 100; dd > mdd {
				mdd = dd
			}
		}
	}
	finalAssets := capital
	if len(assets) > 0 {
		finalAssets = assets[len(assets)-1]
	}
	ret := 0.0
	if capital != 0 {
		ret = (finalAssets/capital - 1) * 100
	}
	wins := 0
	for _, tr := range trades {
		if dbval.OrZero(dbval.Float(tr, "pnl")) > 0 {
			wins++
		}
	}
	winRate := 0.0
	if len(trades) > 0 {
		winRate = numutil.Round(float64(wins)*100/float64(len(trades)), 2)
	}
	return map[string]any{
		"style": "trade", "ret_pct": numutil.Round(ret, 2),
		"total_pnl":    numutil.Round(finalAssets-capital, 2),
		"final_assets": numutil.Round(finalAssets, 2),
		"max_drawdown": numutil.Round(mdd, 2),
		"trade_count":  len(trades), "win_trades": wins, "win_rate": winRate,
		"total": len(trades), "correct": wins,
	}
}

func benchmarkRet(bars []map[string]any, warmStart int, capital float64) map[string]any {
	if len(bars) < 2 || warmStart <= 0 || warmStart >= len(bars) {
		return map[string]any{"bench_ret_pct": nil, "bench_pnl": nil}
	}
	idx := ClampInt(warmStart, 1, len(bars)-1)
	ref := barClose(bars[idx])
	last := barClose(bars[len(bars)-1])
	if ref == nil || last == nil || *ref == 0 {
		return map[string]any{"bench_ret_pct": nil, "bench_pnl": nil}
	}
	benchRet := numutil.Round((*last/(*ref)-1)*100, 2)
	shares := int(capital/(*ref*100*(1+feeRate))) * 100
	buyFee := float64(shares) * (*ref) * feeRate
	var benchPnl any
	if shares > 0 {
		benchPnl = benchmarkBuyPnl(shares, *ref, *last, capital, buyFee)
	}
	return map[string]any{"bench_ret_pct": benchRet, "bench_pnl": benchPnl}
}

func benchmarkBuyPnl(shares int, ref, last, capital, buyFee float64) float64 {
	gross := float64(shares) * last
	sellFee := round2(gross * (feeRate + stampRate))
	proceeds := round2(gross - sellFee)
	return round2(proceeds - (float64(shares)*ref + buyFee))
}

// ---- 工具 ----

func barsFromRows(rows []map[string]any, days int) []map[string]any {
	if days > 0 && len(rows) > days {
		rows = rows[len(rows)-days:]
	}
	bars := make([]map[string]any, 0, len(rows))
	for i, b := range rows {
		bars = append(bars, map[string]any{
			"day": i, "date": b["date"], "open": b["open"], "high": b["high"],
			"low": b["low"], "close": b["close"], "volume": b["volume"], "amount": b["amount"],
		})
	}
	return bars
}

func barClose(b map[string]any) *float64 { return dbval.AsFloat(b["close"]) }

func ClampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func round2(v float64) float64 { return numutil.Round(v, 2) }

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// stockName 读取股票名称；读取失败时返回空串并记录告警（展示层会回退为代码）。
func (s *Service) stockName(ctx context.Context, code string) string {
	name, err := s.store.StockName(ctx, code)
	if err != nil {
		slog.Default().Warn("小游戏: 读取股票名称失败", "code", code, "error", err)
	}
	return name
}
