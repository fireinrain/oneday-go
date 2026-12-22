// Package handler 放置与业务无关的通用 HTTP 处理器。
package handler

import (
	"context"
	"database/sql"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
)

// Health 提供服务存活与就绪检查。
type Health struct {
	DB *sql.DB
}

// Live 是存活检查：进程能响应即为健康。
// pool_dates 与原接口保持一致，表示涨停池中有数据的交易日数。
func (h *Health) Live(c *echo.Context) error {
	var poolDates int
	if h.DB != nil {
		if err := h.DB.QueryRowContext(c.Request().Context(),
			`SELECT COUNT(DISTINCT date) FROM limit_up_pool`).Scan(&poolDates); err != nil {
			return apperr.Internal(err)
		}
	}
	return httpx.Success(c, map[string]any{"status": "ok", "pool_dates": poolDates})
}

// Ready 是就绪检查：数据库不可用时返回 503。
func (h *Health) Ready(c *echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), 2*time.Second)
	defer cancel()
	if err := h.DB.PingContext(ctx); err != nil {
		return apperr.Wrap(err, 503, 503, "数据库不可用")
	}
	return httpx.Success(c, map[string]any{"status": "ready"})
}
