package sentiment

import (
	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
)

// Handler 是情绪指数 HTTP 处理器。
type Handler struct {
	svc *Service
}

// NewHandler 创建处理器。
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Index 处理 GET /api/sentiment/index。
func (h *Handler) Index(c *echo.Context) error {
	p, err := h.svc.Index(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, p)
}
