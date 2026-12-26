package store

import (
	"database/sql"
	"errors"
	"log/slog"
)

// rollbackTx 用于 defer 中回滚未提交事务。
// Commit 之后再 Rollback 返回 sql.ErrTxDone，属预期；其余失败记录告警，避免静默吞掉连接异常。
func rollbackTx(tx *sql.Tx) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		slog.Default().Warn("事务回滚失败", "error", err)
	}
}
