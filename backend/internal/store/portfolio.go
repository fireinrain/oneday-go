package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// CreatePortfolio 新建组合，cash 初始等于 capital。
func (s *Store) CreatePortfolio(ctx context.Context, name string, capital float64) (int64, error) {
	now := s.now().In(timeutil.CN).Format("2006-01-02T15:04:05")
	return s.insertID(ctx, s.db,
		`INSERT INTO portfolio(name, capital, cash, realized, status, created_at, updated_at)
		 VALUES(?, ?, ?, 0, 'active', ?, ?)`, name, capital, capital, now, now)
}

// GetPortfolio 返回组合；不存在返回 nil。
func (s *Store) GetPortfolio(ctx context.Context, id int64) (map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM portfolio WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// ListPortfolios 按 id 倒序返回组合。
func (s *Store) ListPortfolios(ctx context.Context, limit, offset int) ([]map[string]any, error) {
	query := `SELECT * FROM portfolio ORDER BY id DESC`
	args := []any{}
	if limit > 0 {
		query += ` LIMIT ? OFFSET ?`
		args = append(args, limit, offset)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// CountPortfolios 返回组合总数。
func (s *Store) CountPortfolios(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM portfolio`).Scan(&n)
	return n, err
}

// UpdatePortfolio 更新白名单字段（name/cash/realized/status）并刷新 updated_at。
func (s *Store) UpdatePortfolio(ctx context.Context, id int64, fields map[string]any) error {
	allowed := map[string]bool{"name": true, "cash": true, "realized": true, "status": true}
	sets := make([]string, 0, len(fields)+1)
	args := make([]any, 0, len(fields)+2)
	for k, v := range fields {
		if allowed[k] {
			sets = append(sets, k+" = ?")
			args = append(args, v)
		}
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = ?")
	args = append(args, s.now().In(timeutil.CN).Format("2006-01-02T15:04:05"), id)
	_, err := s.db.ExecContext(ctx,
		`UPDATE portfolio SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	return err
}

// DeletePortfolio 删除组合及其持仓/交易/净值，返回删除的组合行数。
func (s *Store) DeletePortfolio(ctx context.Context, id int64) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackTx(tx)

	for _, q := range []string{
		`DELETE FROM portfolio_position WHERE portfolio_id = ?`,
		`DELETE FROM portfolio_trade WHERE portfolio_id = ?`,
		`DELETE FROM portfolio_nav WHERE portfolio_id = ?`,
		`DELETE FROM portfolio_corporate_action WHERE portfolio_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM portfolio WHERE id = ?`, id)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(n), nil
}

// PortfolioPositions 返回组合持仓（按 id）。
func (s *Store) PortfolioPositions(ctx context.Context, pid int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM portfolio_position WHERE portfolio_id = ? AND `+notExcludedSQL("code")+` ORDER BY id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	return filterExcludedStockRows(list, "code"), nil
}

// UpsertPortfolioPosition 按 (portfolio_id, code) 幂等写入持仓。
// openedAt 是当前持仓段的首次买入日（YYYYMMDD）；已有持仓应传入原值保持稳定。
func (s *Store) UpsertPortfolioPosition(ctx context.Context, pid int64, code, name, kind string, shares int, avgCost float64, openedAt string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO portfolio_position(portfolio_id, code, name, kind, shares, avg_cost, opened_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(portfolio_id, code) DO UPDATE SET
		   name = excluded.name, kind = excluded.kind,
		   shares = excluded.shares, avg_cost = excluded.avg_cost,
		   opened_at = excluded.opened_at`,
		pid, code, name, kind, shares, avgCost, openedAt)
	return err
}

// PortfolioCorporateAction 是一条待入账的持仓公司行动。
type PortfolioCorporateAction struct {
	PortfolioID   int64
	Code          string
	Name          string
	ExDate        string
	Fenhong       float64
	Peigujia      float64
	Songzhuangu   float64
	Peigu         float64
	SharesBefore  int
	SharesDelta   int
	CashDelta     float64
	DividendCash  float64
	AvgCostBefore float64
	AvgCostAfter  float64
	Status        string
	Note          string
	// 账本变更后的组合终态（仅在对应 Changed 为 true 时写回）。
	PositionChanged  bool
	NewShares        int
	NewAvgCost       float64
	PortfolioChanged bool
	NewCash          float64
	NewRealized      float64
	ClearPrice       bool
}

// ApplyPortfolioCorporateAction 在一个事务里幂等应用一条公司行动：
// 先抢占账本唯一键 (portfolio_id, code, ex_date) -> 更新持仓 -> 更新组合现金/已实现。
// 返回 false 表示该事件此前已处理（重复调用不会二次加股/加现金）。
//
// 先写账本再更新关联行，既避免“先查后写”在 SQLite 并发下升级写锁触发 SQLITE_BUSY，
// 也让 PostgreSQL / MySQL 在并发入账时通过唯一键并发控制只放行一个事务；
// 后续任一步失败会整体回滚，包括刚插入的账本记录。
func (s *Store) ApplyPortfolioCorporateAction(ctx context.Context, act PortfolioCorporateAction) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer rollbackTx(tx)

	claim, err := tx.ExecContext(ctx,
		`INSERT INTO portfolio_corporate_action(
		   portfolio_id, code, name, ex_date, fenhong, peigujia, songzhuangu, peigu,
		   shares_before, shares_delta, cash_delta, dividend_cash,
		   avg_cost_before, avg_cost_after, status, note, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) `+
			s.Dialect().UpsertSuffix([]string{"portfolio_id", "code", "ex_date"}, nil),
		act.PortfolioID, act.Code, act.Name, act.ExDate,
		act.Fenhong, act.Peigujia, act.Songzhuangu, act.Peigu,
		act.SharesBefore, act.SharesDelta, act.CashDelta, act.DividendCash,
		act.AvgCostBefore, act.AvgCostAfter, act.Status, act.Note,
		s.now().In(timeutil.CN).Format("2006-01-02T15:04:05"))
	if err != nil {
		return false, err
	}
	affected, err := claim.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		return false, nil
	}
	if act.PositionChanged {
		if _, err := tx.ExecContext(ctx,
			`UPDATE portfolio_position SET shares = ?, avg_cost = ?, last_price = NULL, last_date = NULL
			 WHERE portfolio_id = ? AND code = ?`,
			act.NewShares, act.NewAvgCost, act.PortfolioID, act.Code); err != nil {
			return false, err
		}
	} else if act.ClearPrice {
		if _, err := tx.ExecContext(ctx,
			`UPDATE portfolio_position SET last_price = NULL, last_date = NULL
			 WHERE portfolio_id = ? AND code = ?`,
			act.PortfolioID, act.Code); err != nil {
			return false, err
		}
	}
	if act.PortfolioChanged {
		if _, err := tx.ExecContext(ctx,
			`UPDATE portfolio SET cash = ?, realized = ?, updated_at = ? WHERE id = ?`,
			act.NewCash, act.NewRealized,
			s.now().In(timeutil.CN).Format("2006-01-02T15:04:05"), act.PortfolioID); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// PortfolioCorporateActions 返回组合的公司行动流水（按除权日升序）。
func (s *Store) PortfolioCorporateActions(ctx context.Context, pid int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM portfolio_corporate_action WHERE portfolio_id = ? AND `+notExcludedSQL("code")+` ORDER BY ex_date ASC, id ASC`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	return filterExcludedStockRows(list, "code"), nil
}

// PortfolioDividendIncome 返回组合累计现金分红（含税简化口径）。
func (s *Store) PortfolioDividendIncome(ctx context.Context, pid int64) (float64, error) {
	var total sql.NullFloat64
	if err := s.db.QueryRowContext(ctx,
		`SELECT SUM(dividend_cash) FROM portfolio_corporate_action WHERE portfolio_id = ? AND `+notExcludedSQL("code"), pid).Scan(&total); err != nil {
		return 0, err
	}
	return total.Float64, nil
}

// SetPortfolioPositionPrice 更新持仓最新价与日期。
func (s *Store) SetPortfolioPositionPrice(ctx context.Context, pid int64, code string, price *float64, date *string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE portfolio_position SET last_price = ?, last_date = ?
		 WHERE portfolio_id = ? AND code = ?`, price, date, pid, code)
	return err
}

// PortfolioPositionPrice 是一条待批量更新的持仓最新价。
type PortfolioPositionPrice struct {
	PortfolioID int64
	Code        string
	Price       *float64
	Date        *string
}

// SetPortfolioPositionPrices 在一个事务里批量更新多个持仓的最新价/日期。
func (s *Store) SetPortfolioPositionPrices(ctx context.Context, items []PortfolioPositionPrice) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTx(tx)
	stmt, err := tx.PrepareContext(ctx,
		`UPDATE portfolio_position SET last_price = ?, last_date = ?
		 WHERE portfolio_id = ? AND code = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, it := range items {
		if _, err := stmt.ExecContext(ctx, it.Price, it.Date, it.PortfolioID, it.Code); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RemovePortfolioPosition 删除持仓。
func (s *Store) RemovePortfolioPosition(ctx context.Context, pid int64, code string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM portfolio_position WHERE portfolio_id = ? AND code = ?`, pid, code)
	return err
}

// PortfolioTrade 是待写入的成交。
type PortfolioTrade struct {
	Code   string
	Name   string
	Side   string
	Date   string
	Price  float64
	Shares int
	Amount float64
	Fee    float64
	PnL    *float64
}

// AddPortfolioTrade 写入成交记录。
func (s *Store) AddPortfolioTrade(ctx context.Context, pid int64, tr PortfolioTrade) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO portfolio_trade(portfolio_id, code, name, side, date, price, shares, amount, fee, pnl, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pid, tr.Code, tr.Name, tr.Side, tr.Date, tr.Price, tr.Shares, tr.Amount, tr.Fee, tr.PnL,
		s.now().In(timeutil.CN).Format("2006-01-02T15:04:05"))
	return err
}

// PortfolioTrades 返回组合成交（按 id 升序）。
func (s *Store) PortfolioTrades(ctx context.Context, pid int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM portfolio_trade WHERE portfolio_id = ? AND `+notExcludedSQL("code")+` ORDER BY id ASC`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	return filterExcludedStockRows(list, "code"), nil
}

// SavePortfolioNAV 按 (portfolio_id, date) 幂等写入净值。
func (s *Store) SavePortfolioNAV(ctx context.Context, pid int64, date string, nav, cash, positionValue float64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO portfolio_nav(portfolio_id, date, nav, cash, position_value)
		 VALUES(?, ?, ?, ?, ?)
		 ON CONFLICT(portfolio_id, date) DO UPDATE SET
		   nav = excluded.nav, cash = excluded.cash, position_value = excluded.position_value`,
		pid, date, nav, cash, positionValue)
	return err
}

// PortfolioNAV 返回净值曲线（日期升序）。
func (s *Store) PortfolioNAV(ctx context.Context, pid int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT * FROM portfolio_nav WHERE portfolio_id = ? ORDER BY date ASC`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// LatestKline 返回某票最新一根日 K；无数据返回 nil。
func (s *Store) LatestKline(ctx context.Context, code string) (map[string]any, error) {
	if stockcode.IsExcludedCode(code) {
		return nil, nil
	}
	return s.oneKline(ctx,
		`SELECT * FROM daily_kline WHERE code = ? ORDER BY date DESC LIMIT 1`, code)
}

// KlineOn 返回某票指定日期的日 K；无数据返回 nil。
func (s *Store) KlineOn(ctx context.Context, code, date string) (map[string]any, error) {
	if stockcode.IsExcludedCode(code) {
		return nil, nil
	}
	return s.oneKline(ctx,
		`SELECT * FROM daily_kline WHERE code = ? AND date = ? ORDER BY date DESC LIMIT 1`, code, date)
}

func (s *Store) oneKline(ctx context.Context, query string, args ...any) (map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanRows(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// StockName 返回股票池中的名称（找不到为空串）。
func (s *Store) StockName(ctx context.Context, code string) (string, error) {
	if stockcode.IsExcludedCode(code) {
		return "", nil
	}
	var name *string
	err := s.db.QueryRowContext(ctx, `SELECT name FROM stock_list WHERE code = ?`, code).Scan(&name)
	if err != nil {
		if isNotFound(err) {
			return "", nil
		}
		return "", err
	}
	if name == nil {
		return "", nil
	}
	return *name, nil
}

// SearchStockList 股票池模糊搜索：代码前缀或名称包含。
func (s *Store) SearchStockList(ctx context.Context, q string, limit int) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, name FROM stock_list
		 WHERE `+notExcludedSQL("code")+` AND (`+s.Dialect().ILike("code", "?")+
			` OR `+s.Dialect().ILike("name", "?")+`) ORDER BY code LIMIT ?`,
		q+"%", "%"+q+"%", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}
