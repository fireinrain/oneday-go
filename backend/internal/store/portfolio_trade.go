package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// PortfolioTradeError 表示组合交易在事务内校验失败。
// Reason 为稳定标识：not_found / insufficient_cash / insufficient_position / invalid_lot。
type PortfolioTradeError struct {
	Reason    string
	Need      float64
	Available float64
	Held      int
	Required  int
}

func (e *PortfolioTradeError) Error() string {
	switch e.Reason {
	case "not_found":
		return "组合不存在"
	case "insufficient_cash":
		return fmt.Sprintf("现金不足：需 %.2f，可用 %.2f", e.Need, e.Available)
	case "insufficient_position":
		return fmt.Sprintf("持仓不足：当前 %d 股/份，需卖出 %d", e.Held, e.Required)
	case "invalid_lot":
		return "零股须一次性全部卖出；整手卖出须为 100 股/份的整数倍"
	default:
		return "组合交易失败"
	}
}

// PortfolioTradeRequest 是一笔待原子执行的组合交易。
type PortfolioTradeRequest struct {
	PortfolioID int64
	Code        string
	Name        string
	Kind        string
	Side        string
	Date        string
	Price       float64
	Shares      int
	Amount      float64
	Fee         float64
}

// ExecutePortfolioTrade 在单个事务内完成组合现金、持仓与成交流水的读写。
// 任一步失败整体回滚，避免“持仓已变、现金未变、流水缺失”的部分写入。
func (s *Store) ExecutePortfolioTrade(ctx context.Context, req PortfolioTradeRequest) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTx(tx)

	p, err := portfolioRowTx(ctx, tx, req.PortfolioID)
	if err != nil {
		return err
	}
	if p == nil {
		return &PortfolioTradeError{Reason: "not_found"}
	}
	pos, err := portfolioPositionRowTx(ctx, tx, req.PortfolioID, req.Code)
	if err != nil {
		return err
	}
	now := s.now().In(timeutil.CN).Format("2006-01-02T15:04:05")
	cash := asFloatOrZero(p["cash"])
	realized := asFloatOrZero(p["realized"])

	switch req.Side {
	case "buy":
		totalCost := numutil.Round(req.Amount+req.Fee, 2)
		if cash+1e-9 < totalCost {
			return &PortfolioTradeError{Reason: "insufficient_cash", Need: totalCost, Available: cash}
		}
		oldShares := asIntOrZero(pos["shares"])
		oldCost := asFloatOrZero(pos["avg_cost"])
		newShares := oldShares + req.Shares
		avgCost := req.Price
		if newShares > 0 {
			avgCost = numutil.Round((oldCost*float64(oldShares)+req.Amount+req.Fee)/float64(newShares), 4)
		}
		openedAt := req.Date
		if pos != nil && oldShares > 0 {
			openedAt = asStringOrEmpty(pos["opened_at"])
		}
		if err := upsertPortfolioPositionTx(ctx, s, tx, req.PortfolioID, req.Code,
			req.Name, req.Kind, newShares, avgCost, openedAt); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE portfolio SET cash = ?, updated_at = ? WHERE id = ?`,
			numutil.Round(cash-totalCost, 2), now, req.PortfolioID); err != nil {
			return err
		}
		if err := addPortfolioTradeTx(ctx, tx, req.PortfolioID, PortfolioTrade{
			Code: req.Code, Name: req.Name, Side: "buy", Date: req.Date,
			Price: req.Price, Shares: req.Shares, Amount: req.Amount, Fee: req.Fee,
		}, now); err != nil {
			return err
		}
	case "sell":
		held := asIntOrZero(pos["shares"])
		if pos == nil || held < req.Shares {
			return &PortfolioTradeError{Reason: "insufficient_position", Held: held, Required: req.Shares}
		}
		if req.Shares%100 != 0 && req.Shares != held {
			return &PortfolioTradeError{Reason: "invalid_lot", Held: held, Required: req.Shares}
		}
		proceeds := numutil.Round(req.Amount-req.Fee, 2)
		avgCost := asFloatOrZero(pos["avg_cost"])
		pnl := numutil.Round(proceeds-avgCost*float64(req.Shares), 2)
		remain := held - req.Shares
		if remain == 0 {
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM portfolio_position WHERE portfolio_id = ? AND code = ?`,
				req.PortfolioID, req.Code); err != nil {
				return err
			}
		} else {
			posName := asStringOrEmpty(pos["name"])
			if posName == "" {
				posName = req.Name
			}
			posKind := asStringOrEmpty(pos["kind"])
			if posKind == "" {
				posKind = req.Kind
			}
			if err := upsertPortfolioPositionTx(ctx, s, tx, req.PortfolioID, req.Code,
				posName, posKind, remain, avgCost, asStringOrEmpty(pos["opened_at"])); err != nil {
				return err
			}
		}
		tradeName := asStringOrEmpty(pos["name"])
		if tradeName == "" {
			tradeName = req.Name
		}
		if err := addPortfolioTradeTx(ctx, tx, req.PortfolioID, PortfolioTrade{
			Code: req.Code, Name: tradeName, Side: "sell", Date: req.Date,
			Price: req.Price, Shares: req.Shares, Amount: req.Amount, Fee: req.Fee, PnL: &pnl,
		}, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE portfolio SET cash = ?, realized = ?, updated_at = ? WHERE id = ?`,
			numutil.Round(cash+proceeds, 2), numutil.Round(realized+pnl, 2), now, req.PortfolioID); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported portfolio trade side %q", req.Side)
	}
	return tx.Commit()
}

func portfolioRowTx(ctx context.Context, tx *sql.Tx, id int64) (map[string]any, error) {
	return scanOneRowTx(ctx, tx, `SELECT * FROM portfolio WHERE id = ?`, id)
}

func portfolioPositionRowTx(ctx context.Context, tx *sql.Tx, pid int64, code string) (map[string]any, error) {
	return scanOneRowTx(ctx, tx,
		`SELECT * FROM portfolio_position WHERE portfolio_id = ? AND code = ?`, pid, code)
}

func scanOneRowTx(ctx context.Context, tx *sql.Tx, query string, args ...any) (map[string]any, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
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

func upsertPortfolioPositionTx(ctx context.Context, s *Store, tx *sql.Tx,
	pid int64, code, name, kind string, shares int, avgCost float64, openedAt string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO portfolio_position(portfolio_id, code, name, kind, shares, avg_cost, opened_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?) `+
			s.Dialect().UpsertSuffix([]string{"portfolio_id", "code"},
				[]string{"name", "kind", "shares", "avg_cost", "opened_at"}),
		pid, code, name, kind, shares, avgCost, openedAt)
	return err
}

func addPortfolioTradeTx(ctx context.Context, tx *sql.Tx, pid int64, tr PortfolioTrade, now string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO portfolio_trade(portfolio_id, code, name, side, date, price, shares, amount, fee, pnl, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pid, tr.Code, tr.Name, tr.Side, tr.Date, tr.Price, tr.Shares, tr.Amount, tr.Fee, tr.PnL, now)
	return err
}

func asFloatOrZero(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int64:
		return float64(x)
	case int:
		return float64(x)
	case nil:
		return 0
	default:
		return 0
	}
}

func asIntOrZero(v any) int {
	switch x := v.(type) {
	case int64:
		return int(x)
	case int:
		return x
	case float64:
		return int(x)
	default:
		return 0
	}
}

func asStringOrEmpty(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
