package sentiment

import (
	"github.com/fireinrain/oneday-go/backend/internal/modules/sentiment"
	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是情绪指数 HTTP 处理器。
type Handler struct {
	svc *sentiment.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *sentiment.Service) *Handler {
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
