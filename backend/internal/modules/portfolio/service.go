// Package portfolio 迁移组合模拟模块。
//
// 计算口径与原 Python 实现一致：
//   - 佣金万 2.5 双向；印花税 0.05% 仅股票卖出；
//   - 一手 = 100 股/份；
//   - 买入按加权成本（含费用）更新 avg_cost，卖出计算已实现盈亏；
//   - 净值按成交日收盘价估算持仓市值。
package portfolio

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

const (
	feeRate   = 0.00025 // 佣金 万2.5（双向）
	stampRate = 0.0005  // 印花税 0.05%（卖出单边，仅股票）
	lot       = 100     // 一手
	nameMax   = 30
)

// KlineEnsurer 按需补齐个股日线。
type KlineEnsurer func(ctx context.Context, code, start, end string) error

// Service 是组合业务逻辑。
type Service struct {
	store     Store
	quoteName QuoteNamer
	smartbox  SmartboxSearcher
	now       func() time.Time
	ensure    KlineEnsurer
}

// NewService 创建服务；quoteName / smartbox 可为 nil。
func NewService(st Store, quoteName QuoteNamer, smartbox SmartboxSearcher) *Service {
	return &Service{store: st, quoteName: quoteName, smartbox: smartbox, now: time.Now}
}

// WithKlineEnsurer 注入日线补抓器（本地缺 K 线时使用）。
func (s *Service) WithKlineEnsurer(f KlineEnsurer) *Service {
	s.ensure = f
	return s
}

// latestKline 读最新日线；本地没有时补 400 天再读一次（失败按无数据处理）。
func (s *Service) latestKline(ctx context.Context, code string) (map[string]any, error) {
	if stockcode.IsExcludedCode(code) {
		return nil, nil
	}
	last, err := s.store.LatestKline(ctx, code)
	if err != nil || last != nil || s.ensure == nil {
		return last, err
	}
	now := s.now().In(timeutil.CN)
	start := now.AddDate(0, 0, -400).Format(timeutil.DateLayout)
	if err := s.ensure(ctx, code, start, now.Format(timeutil.DateLayout)); err != nil {
		return nil, nil
	}
	return s.store.LatestKline(ctx, code)
}

// latestKlines 批量读多只股票的最新日线；本地缺失的股票在注入补抓器时逐只补 400 天再批量重查一次
// （单只补抓失败按无数据处理，与 latestKline 语义一致）。
func (s *Service) latestKlines(ctx context.Context, codes []string) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any, len(codes))
	if len(codes) == 0 {
		return out, nil
	}
	got, err := s.store.LatestKlineMany(ctx, codes)
	if err != nil {
		return nil, err
	}
	for k, v := range got {
		out[k] = v
	}
	if s.ensure == nil {
		return out, nil
	}
	missing := make([]string, 0)
	for _, c := range codes {
		if out[c] == nil {
			missing = append(missing, c)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	now := s.now().In(timeutil.CN)
	start := now.AddDate(0, 0, -400).Format(timeutil.DateLayout)
	end := now.Format(timeutil.DateLayout)
	fetched := make([]string, 0, len(missing))
	for _, c := range missing {
		if err := s.ensure(ctx, c, start, end); err == nil {
			fetched = append(fetched, c)
		}
	}
	if len(fetched) == 0 {
		return out, nil
	}
	again, err := s.store.LatestKlineMany(ctx, fetched)
	if err != nil {
		return nil, err
	}
	for k, v := range again {
		out[k] = v
	}
	return out, nil
}

// refreshPositionPrices 批量刷新持仓最新价：先批量取价，再在一个事务里批量更新。
// skipUnchanged 为 true 时价格未变的持仓不写库（RefreshAll 的既有语义）。
func (s *Service) refreshPositionPrices(ctx context.Context, pid int64, positions []map[string]any, skipUnchanged bool) error {
	codes := make([]string, 0, len(positions))
	seen := make(map[string]bool, len(positions))
	for _, pos := range positions {
		code := dbval.String(pos, "code")
		if code != "" && !stockcode.IsExcludedCode(code) && !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
	}
	latest, err := s.latestKlines(ctx, codes)
	if err != nil {
		return err
	}
	updates := make([]store.PortfolioPositionPrice, 0, len(positions))
	for _, pos := range positions {
		code := dbval.String(pos, "code")
		last := latest[code]
		if last == nil {
			continue
		}
		price := dbval.Float(last, "close")
		kdate := dbval.String(last, "date")
		if skipUnchanged {
			prev := dbval.Float(pos, "last_price")
			if price != nil && prev != nil && *price == *prev {
				continue
			}
		}
		updates = append(updates, store.PortfolioPositionPrice{
			PortfolioID: pid, Code: code, Price: price, Date: &kdate,
		})
		pos["last_price"] = price
		pos["last_date"] = kdate
	}
	return s.store.SetPortfolioPositionPrices(ctx, updates)
}

// klineOn 读指定日线；本地没有时只补该日再读一次（失败按无数据处理）。
func (s *Service) klineOn(ctx context.Context, code, date string) (map[string]any, error) {
	if stockcode.IsExcludedCode(code) {
		return nil, nil
	}
	row, err := s.store.KlineOn(ctx, code, date)
	if err != nil || row != nil || s.ensure == nil {
		return row, err
	}
	if err := s.ensure(ctx, code, date, date); err != nil {
		return nil, nil
	}
	return s.store.KlineOn(ctx, code, date)
}

// New 新建组合并返回快照。
func (s *Service) New(ctx context.Context, in NewInput) (map[string]any, error) {
	capital := in.Capital
	if capital < 1000 {
		capital = 1000
	}
	pid, err := s.store.CreatePortfolio(ctx, cleanName(in.Name), capital)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	snap, err := s.snapshot(ctx, pid)
	if err != nil {
		return nil, err
	}
	snap["id"] = pid
	return snap, nil
}

// List 返回组合分页摘要。
func (s *Service) List(ctx context.Context, page, pageSize int) ([]map[string]any, int, int, error) {
	if pageSize < 1 {
		pageSize = 1
	}
	if pageSize > 100 {
		pageSize = 100
	}
	total, err := s.store.CountPortfolios(ctx)
	if err != nil {
		return nil, 0, 0, apperr.Internal(err)
	}
	pages := (total + pageSize - 1) / pageSize
	if pages < 1 {
		pages = 1
	}
	if page < 1 {
		page = 1
	}
	if page > pages {
		page = pages
	}
	rows, err := s.store.ListPortfolios(ctx, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, 0, apperr.Internal(err)
	}

	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		pid := int64(dbval.Int(row, "id"))
		naves, err := s.store.PortfolioNAV(ctx, pid)
		if err != nil {
			return nil, 0, 0, apperr.Internal(err)
		}
		trades, err := s.store.PortfolioTrades(ctx, pid)
		if err != nil {
			return nil, 0, 0, apperr.Internal(err)
		}
		positions, err := s.store.PortfolioPositions(ctx, pid)
		if err != nil {
			return nil, 0, 0, apperr.Internal(err)
		}
		divIncome, err := s.store.PortfolioDividendIncome(ctx, pid)
		if err != nil {
			return nil, 0, 0, apperr.Internal(err)
		}
		m := metrics(naves, dbval.OrZero(dbval.Float(row, "capital")), trades, divIncome)
		item := map[string]any{
			"id":             row["id"],
			"name":           row["name"],
			"capital":        row["capital"],
			"cash":           round2(dbval.OrZero(dbval.Float(row, "cash"))),
			"status":         row["status"],
			"created_at":     row["created_at"],
			"updated_at":     row["updated_at"],
			"position_count": len(positions),
		}
		for k, v := range m {
			item[k] = v
		}
		out = append(out, item)
	}
	return out, total, pages, nil
}

// Search 搜索标的：本地股票池优先，智能补全补齐基金等。
func (s *Service) Search(ctx context.Context, q string, limit int) ([]SearchItem, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []SearchItem{}, nil
	}
	if limit <= 0 {
		limit = 12
	}
	seen := make(map[string]bool)
	out := make([]SearchItem, 0, limit)

	rows, err := s.store.SearchStockList(ctx, q, limit)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	for _, r := range rows {
		code := dbval.String(r, "code")
		if stockcode.IsExcludedCode(code) {
			continue
		}
		seen[code] = true
		out = append(out, SearchItem{Code: code, Name: dbval.String(r, "name"), Kind: "stock"})
	}
	if s.smartbox != nil && len(out) < limit {
		for _, it := range s.smartbox(ctx, q, limit) {
			if stockcode.IsExcludedCode(it.Code) || seen[it.Code] {
				continue
			}
			seen[it.Code] = true
			out = append(out, it)
			if len(out) >= limit {
				break
			}
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Detail 返回组合快照；不存在 404。
func (s *Service) Detail(ctx context.Context, pid int64) (map[string]any, error) {
	snap, err := s.snapshot(ctx, pid)
	if err != nil {
		return nil, err
	}
	if snap["portfolio"] == nil {
		return nil, apperr.NotFound("组合不存在")
	}
	return snap, nil
}

// Rename 只修改名称，不触发行情刷新。
func (s *Service) Rename(ctx context.Context, pid int64, name string) (map[string]any, error) {
	p, err := s.store.GetPortfolio(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if p == nil {
		return nil, apperr.NotFound("组合不存在")
	}
	cleaned := cleanName(name)
	if err := s.store.UpdatePortfolio(ctx, pid, map[string]any{"name": cleaned}); err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"ok": true, "id": pid, "name": cleaned}, nil
}

// Refresh 用最新收盘价刷新持仓并返回快照。
func (s *Service) Refresh(ctx context.Context, pid int64) (map[string]any, error) {
	if _, err := s.applyCorporateActions(ctx, pid, s.now().In(timeutil.CN).Format(timeutil.DateLayout)); err != nil {
		return nil, err
	}
	p, err := s.store.GetPortfolio(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if p == nil {
		return nil, apperr.NotFound("组合不存在")
	}
	positions, err := s.store.PortfolioPositions(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if err := s.refreshPositionPrices(ctx, pid, positions, false); err != nil {
		return nil, apperr.Internal(err)
	}
	return s.Detail(ctx, pid)
}

// RefreshAll 为所有 active 组合刷新持仓最新收盘价，并写入指定日期（默认今天）的净值快照。
// 返回写入净值快照的组合数。与 Python scheduler._refresh_portfolios 行为一致。
func (s *Service) RefreshAll(ctx context.Context, date string) (int, error) {
	if date == "" {
		date = s.now().In(timeutil.CN).Format(timeutil.DateLayout)
	}
	portfolios, err := s.store.ListPortfolios(ctx, 0, 0)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	refreshed := 0
	for _, p := range portfolios {
		if status := dbval.String(p, "status"); status != "" && status != "active" {
			continue
		}
		pid := int64(dbval.Int(p, "id"))
		if _, err := s.applyCorporateActions(ctx, pid, date); err != nil {
			return refreshed, err
		}
		p, err = s.store.GetPortfolio(ctx, pid)
		if err != nil {
			return refreshed, apperr.Internal(err)
		}
		if p == nil {
			continue
		}
		positions, err := s.store.PortfolioPositions(ctx, pid)
		if err != nil {
			return refreshed, apperr.Internal(err)
		}
		if len(positions) == 0 {
			continue
		}
		if err := s.refreshPositionPrices(ctx, pid, positions, true); err != nil {
			return refreshed, apperr.Internal(err)
		}
		cash := dbval.OrZero(dbval.Float(p, "cash"))
		posValue := positionsValue(positions)
		nav := round2(cash + posValue)
		if err := s.store.SavePortfolioNAV(ctx, pid, date, nav, round2(cash), posValue); err != nil {
			return refreshed, apperr.Internal(err)
		}
		refreshed++
	}
	return refreshed, nil
}

// Delete 删除组合，返回删除的组合行数。
func (s *Service) Delete(ctx context.Context, pid int64) (int, error) {
	n, err := s.store.DeletePortfolio(ctx, pid)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	return n, nil
}

// Trade 执行买入/卖出并返回最新快照。
func (s *Service) Trade(ctx context.Context, pid int64, in TradeInput) (map[string]any, error) {
	p, err := s.store.GetPortfolio(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if p == nil {
		return nil, apperr.NotFound("组合不存在")
	}
	side := strings.ToLower(strings.TrimSpace(in.Side))
	if side != "buy" && side != "sell" {
		return nil, apperr.BadRequest("side 仅支持 buy / sell")
	}
	code := strings.TrimSpace(in.Code)
	if len(code) != 6 || !isDigits(code) {
		return nil, apperr.BadRequest("代码需为 6 位数字")
	}
	if stockcode.IsExcludedCode(code) {
		return nil, apperr.BadRequest("已按规则排除北交所/北证/新三板股票")
	}

	price, date, err := s.resolvePrice(ctx, code, in.Date, in.Price)
	if err != nil {
		return nil, err
	}
	shares, err := resolveShares(in, price, side)
	if err != nil {
		return nil, err
	}
	kind := kindOf(code)
	name := s.lookupName(ctx, code)

	amount := round2(price * float64(shares))
	fee := tradeFee(side, kind, amount)

	// 除权除息在成交日开盘前生效：先结算 <= 成交日的公司行动，再按原始价撮合。
	if _, err := s.applyCorporateActions(ctx, pid, date); err != nil {
		return nil, err
	}
	p, err = s.store.GetPortfolio(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if p == nil {
		return nil, apperr.NotFound("组合不存在")
	}
	positions, err := s.store.PortfolioPositions(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	var pos map[string]any
	for _, it := range positions {
		if dbval.String(it, "code") == code {
			pos = it
			break
		}
	}
	cash := dbval.OrZero(dbval.Float(p, "cash"))

	if side == "buy" {
		totalCost := round2(amount + fee)
		if cash+1e-9 < totalCost {
			return nil, apperr.BadRequest(fmt.Sprintf("现金不足：需 %.2f，可用 %.2f", totalCost, cash))
		}
		oldShares := dbval.Int(pos, "shares")
		oldCost := dbval.OrZero(dbval.Float(pos, "avg_cost"))
		newShares := oldShares + shares
		avgCost := price
		if newShares > 0 {
			avgCost = round4((oldCost*float64(oldShares) + amount + fee) / float64(newShares))
		}
		openedAt := date
		if pos != nil && oldShares > 0 {
			openedAt = dbval.String(pos, "opened_at")
		}
		if err := s.store.UpsertPortfolioPosition(ctx, pid, code, name, kind, newShares, avgCost, openedAt); err != nil {
			return nil, apperr.Internal(err)
		}
		if err := s.store.UpdatePortfolio(ctx, pid, map[string]any{"cash": round2(cash - totalCost)}); err != nil {
			return nil, apperr.Internal(err)
		}
		if err := s.store.AddPortfolioTrade(ctx, pid, store.PortfolioTrade{
			Code: code, Name: name, Side: "buy", Date: date,
			Price: price, Shares: shares, Amount: amount, Fee: fee,
		}); err != nil {
			return nil, apperr.Internal(err)
		}
	} else {
		if pos == nil || dbval.Int(pos, "shares") < shares {
			held := 0
			if pos != nil {
				held = dbval.Int(pos, "shares")
			}
			return nil, apperr.BadRequest(fmt.Sprintf("持仓不足：当前 %d 股/份，需卖出 %d", held, shares))
		}
		proceeds := round2(amount - fee)
		avgCost := dbval.OrZero(dbval.Float(pos, "avg_cost"))
		pnl := round2(proceeds - avgCost*float64(shares))
		remain := dbval.Int(pos, "shares") - shares
		if remain == 0 {
			if err := s.store.RemovePortfolioPosition(ctx, pid, code); err != nil {
				return nil, apperr.Internal(err)
			}
		} else {
			posName := dbval.String(pos, "name")
			if posName == "" {
				posName = name
			}
			posKind := dbval.String(pos, "kind")
			if posKind == "" {
				posKind = kind
			}
			if err := s.store.UpsertPortfolioPosition(ctx, pid, code, posName, posKind, remain, avgCost, dbval.String(pos, "opened_at")); err != nil {
				return nil, apperr.Internal(err)
			}
		}
		tradeName := dbval.String(pos, "name")
		if tradeName == "" {
			tradeName = name
		}
		if err := s.store.AddPortfolioTrade(ctx, pid, store.PortfolioTrade{
			Code: code, Name: tradeName, Side: "sell", Date: date,
			Price: price, Shares: shares, Amount: amount, Fee: fee, PnL: &pnl,
		}); err != nil {
			return nil, apperr.Internal(err)
		}
		realized := dbval.OrZero(dbval.Float(p, "realized"))
		if err := s.store.UpdatePortfolio(ctx, pid, map[string]any{
			"cash":     round2(cash + proceeds),
			"realized": round2(realized + pnl),
		}); err != nil {
			return nil, apperr.Internal(err)
		}
	}

	// 净值按成交日收盘价估算持仓市值，避免补录历史交易时用最新价污染当日净值。
	p2, err := s.store.GetPortfolio(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	curPositions, err := s.store.PortfolioPositions(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	posValue, err := s.positionsValueAt(ctx, curPositions, date)
	if err != nil {
		return nil, err
	}
	nav := round2(dbval.OrZero(dbval.Float(p2, "cash")) + posValue)
	if err := s.store.SavePortfolioNAV(ctx, pid, date, nav,
		round2(dbval.OrZero(dbval.Float(p2, "cash"))), posValue); err != nil {
		return nil, apperr.Internal(err)
	}
	return s.Detail(ctx, pid)
}

func (s *Service) snapshot(ctx context.Context, pid int64) (map[string]any, error) {
	if _, err := s.applyCorporateActions(ctx, pid, s.now().In(timeutil.CN).Format(timeutil.DateLayout)); err != nil {
		return nil, err
	}
	p, err := s.store.GetPortfolio(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if p == nil {
		return map[string]any{"portfolio": nil}, nil
	}
	positions, err := s.store.PortfolioPositions(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	trades, err := s.store.PortfolioTrades(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	corporateActions, err := s.store.PortfolioCorporateActions(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	newest, err := s.markPrices(ctx, pid, positions)
	if err != nil {
		return nil, err
	}

	capital := dbval.OrZero(dbval.Float(p, "capital"))
	cash := dbval.OrZero(dbval.Float(p, "cash"))
	posValue := positionsValue(positions)
	nav := round2(cash + posValue)
	if newest != "" {
		if err := s.store.SavePortfolioNAV(ctx, pid, newest, nav, round2(cash), posValue); err != nil {
			return nil, apperr.Internal(err)
		}
	}
	navRows, err := s.store.PortfolioNAV(ctx, pid)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	dividendIncome := 0.0
	for _, ca := range corporateActions {
		dividendIncome += dbval.OrZero(dbval.Float(ca, "dividend_cash"))
	}
	m := metrics(navRows, capital, trades, dividendIncome)

	portfolioView := make(map[string]any, len(p)+8)
	for k, v := range p {
		portfolioView[k] = v
	}
	portfolioView["cash"] = round2(cash)
	portfolioView["position_value"] = posValue
	portfolioView["nav"] = nav
	portfolioView["position_count"] = len(positions)
	for k, v := range m {
		portfolioView[k] = v
	}

	total := nav
	posViews := make([]map[string]any, 0, len(positions))
	for _, pos := range positions {
		avgCost := dbval.OrZero(dbval.Float(pos, "avg_cost"))
		cur := avgCost
		if v := dbval.Float(pos, "last_price"); v != nil {
			cur = *v
		}
		shares := dbval.Int(pos, "shares")
		mv := round2(float64(shares) * cur)
		pnl := round2((cur - avgCost) * float64(shares))
		pnlPct := 0.0
		if avgCost != 0 {
			pnlPct = round2((cur/avgCost - 1) * 100)
		}
		weight := 0.0
		if total != 0 {
			weight = round2(mv / total * 100)
		}
		posViews = append(posViews, map[string]any{
			"code":         pos["code"],
			"name":         orEmpty(pos["name"]),
			"kind":         pos["kind"],
			"shares":       pos["shares"],
			"avg_cost":     round4(avgCost),
			"last_price":   cur,
			"last_date":    pos["last_date"],
			"market_value": mv,
			"pnl":          pnl,
			"pnl_pct":      pnlPct,
			"weight_pct":   weight,
		})
	}

	navCurve := make([]map[string]any, 0, len(navRows))
	for _, r := range navRows {
		navCurve = append(navCurve, map[string]any{
			"date": r["date"],
			"nav":  round2(dbval.OrZero(dbval.Float(r, "nav"))),
		})
	}

	return map[string]any{
		"portfolio":         portfolioView,
		"positions":         posViews,
		"trades":            trades,
		"corporate_actions": corporateActions,
		"nav_curve":         navCurve,
		"capital":           capital,
	}, nil
}

// markPrices 给缺失现价的持仓补最新收盘；返回组合最新持仓日。
func (s *Service) markPrices(ctx context.Context, pid int64, positions []map[string]any) (string, error) {
	newest := ""
	// 先把缺少最新价的持仓代码批量取价，再一次事务批量回写。
	missingCodes := make([]string, 0)
	seen := make(map[string]bool)
	for _, pos := range positions {
		if dbval.Float(pos, "last_price") != nil {
			continue
		}
		code := dbval.String(pos, "code")
		if code != "" && !stockcode.IsExcludedCode(code) && !seen[code] {
			seen[code] = true
			missingCodes = append(missingCodes, code)
		}
	}
	latest, err := s.latestKlines(ctx, missingCodes)
	if err != nil {
		return "", apperr.Internal(err)
	}
	updates := make([]store.PortfolioPositionPrice, 0, len(positions))
	for _, pos := range positions {
		if dbval.Float(pos, "last_price") == nil {
			code := dbval.String(pos, "code")
			if last := latest[code]; last != nil {
				price := dbval.Float(last, "close")
				date := dbval.String(last, "date")
				updates = append(updates, store.PortfolioPositionPrice{
					PortfolioID: pid, Code: code, Price: price, Date: &date,
				})
				pos["last_price"] = price
				pos["last_date"] = date
			}
		}
		if d := dbval.String(pos, "last_date"); d != "" && d > newest {
			newest = d
		}
	}
	if err := s.store.SetPortfolioPositionPrices(ctx, updates); err != nil {
		return "", apperr.Internal(err)
	}
	return newest, nil
}

func (s *Service) resolvePrice(ctx context.Context, code, date string, price *float64) (float64, string, error) {
	if price != nil && *price > 0 {
		if date != "" {
			return round4(*price), date, nil
		}
		last, err := s.latestKline(ctx, code)
		if err != nil {
			return 0, "", apperr.Internal(err)
		}
		if last == nil {
			return 0, "", apperr.BadRequest("该标的无本地K线且抓取失败，请先在『数据』页补齐")
		}
		return round4(*price), dbval.String(last, "date"), nil
	}
	if date != "" {
		row, err := s.klineOn(ctx, code, date)
		if err != nil {
			return 0, "", apperr.Internal(err)
		}
		if row == nil {
			return 0, "", apperr.BadRequest(fmt.Sprintf("%s 无收盘数据（可能非交易日或未上市）", date))
		}
		return round4(dbval.OrZero(dbval.Float(row, "close"))), date, nil
	}
	last, err := s.latestKline(ctx, code)
	if err != nil {
		return 0, "", apperr.Internal(err)
	}
	if last == nil {
		return 0, "", apperr.BadRequest("该标的无本地K线且抓取失败，请先在『数据』页补齐")
	}
	return round4(dbval.OrZero(dbval.Float(last, "close"))), dbval.String(last, "date"), nil
}

// tradeFee 计算交易费用：佣金双向，印花税仅股票卖出。
func tradeFee(side, kind string, amount float64) float64 {
	fee := amount * feeRate
	if side == "sell" && kind == "stock" {
		fee += amount * stampRate
	}
	return round2(fee)
}

func resolveShares(in TradeInput, price float64, side string) (int, error) {
	if in.Shares != nil && *in.Shares <= 0 {
		return 0, apperr.BadRequest("股数需为正整数")
	}
	if in.Shares != nil && *in.Shares%lot != 0 {
		return 0, apperr.BadRequest("A股与场内基金须按 100 股/份的整数倍成交")
	}
	shares := 0
	if in.Shares != nil {
		shares = *in.Shares
	}
	if in.Amount != nil && *in.Amount > 0 {
		shares = int(*in.Amount/(price*float64(lot)*(1+feeRate))) * lot
	}
	if side == "sell" {
		if in.Amount != nil {
			return 0, apperr.BadRequest("卖出请按股数，不支持金额")
		}
		if shares <= 0 {
			return 0, apperr.BadRequest("请输入卖出股数")
		}
	}
	if shares <= 0 {
		return 0, apperr.BadRequest("金额过小不足以买入 1 手（100 股/份）")
	}
	return shares, nil
}

func (s *Service) lookupName(ctx context.Context, code string) string {
	if name, err := s.store.StockName(ctx, code); err == nil && name != "" {
		return name
	}
	if s.quoteName != nil {
		return s.quoteName(ctx, code)
	}
	return ""
}

func (s *Service) positionsValueAt(ctx context.Context, positions []map[string]any, date string) (float64, error) {
	total := 0.0
	for _, p := range positions {
		price := dbval.OrZero(dbval.Float(p, "avg_cost"))
		if v := dbval.Float(p, "last_price"); v != nil {
			price = *v
		}
		if dbval.String(p, "last_date") != date {
			row, err := s.klineOn(ctx, dbval.String(p, "code"), date)
			if err != nil {
				return 0, apperr.Internal(err)
			}
			if row != nil {
				price = dbval.OrZero(dbval.Float(row, "close"))
			}
		}
		total += float64(dbval.Int(p, "shares")) * price
	}
	return round2(total), nil
}

func positionsValue(positions []map[string]any) float64 {
	total := 0.0
	for _, p := range positions {
		price := dbval.OrZero(dbval.Float(p, "avg_cost"))
		if v := dbval.Float(p, "last_price"); v != nil {
			price = *v
		}
		total += float64(dbval.Int(p, "shares")) * price
	}
	return round2(total)
}

func metrics(navRows []map[string]any, capital float64, trades []map[string]any, dividendIncome float64) map[string]any {
	nav := capital
	if len(navRows) > 0 {
		nav = dbval.OrZero(dbval.Float(navRows[len(navRows)-1], "nav"))
	}
	peak, mdd := capital, 0.0
	for _, r := range navRows {
		v := dbval.OrZero(dbval.Float(r, "nav"))
		if v > peak {
			peak = v
		}
		if peak > 0 {
			dd := (peak - v) / peak * 100
			if dd > mdd {
				mdd = dd
			}
		}
	}
	sells := 0
	wins := 0
	tradeRealized := 0.0
	for _, tr := range trades {
		if dbval.String(tr, "side") != "sell" {
			continue
		}
		pnl := dbval.Float(tr, "pnl")
		if pnl == nil {
			continue
		}
		sells++
		if *pnl > 0 {
			wins++
		}
		tradeRealized += *pnl
	}
	realized := round2(tradeRealized + dividendIncome)
	retPct := 0.0
	if capital != 0 {
		retPct = round2((nav/capital - 1) * 100)
	}
	var winRate any
	if sells > 0 {
		winRate = round2(float64(wins) * 100 / float64(sells))
	}
	return map[string]any{
		"nav":             round2(nav),
		"total_pnl":       round2(nav - capital),
		"ret_pct":         retPct,
		"max_drawdown":    round2(mdd),
		"realized":        round2(realized),
		"unrealized":      round2(nav - capital - realized),
		"dividend_income": round2(dividendIncome),
		"sell_count":      sells,
		"win_sells":       wins,
		"win_rate":        winRate,
	}
}

func cleanName(raw string) string {
	name := strings.TrimSpace(raw)
	if len([]rune(name)) > nameMax {
		name = string([]rune(name)[:nameMax])
	}
	if name == "" {
		return "我的组合"
	}
	return name
}

func kindOf(code string) string {
	if strings.HasPrefix(code, "5") ||
		strings.HasPrefix(code, "15") || strings.HasPrefix(code, "16") || strings.HasPrefix(code, "18") {
		return "fund"
	}
	return "stock"
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func orEmpty(v any) string { return dbval.String(map[string]any{"v": v}, "v") }

func round2(v float64) float64 { return numutil.Round(v, 2) }
func round4(v float64) float64 { return numutil.Round(v, 4) }
