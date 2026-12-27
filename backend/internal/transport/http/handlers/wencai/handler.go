// Package wencai 是问财选股 HTTP 处理器（路由挂载在 /api 下）。
package wencai

import (
	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/wencai"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是问财选股 HTTP 处理器。
type Handler struct {
	svc *wencai.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *wencai.Service) *Handler {
	return &Handler{svc: svc}
}

// Query 处理 POST /api/wencai/query。
//
// 请求体：{question, query_type?, page?, per_page?, sort_key?, sort_order?, refresh?}
// 响应 data：QueryResult（columns + rows + 分页信息）。
func (h *Handler) Query(c *echo.Context) error {
	var in wencai.QueryRequest
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	out, err := h.svc.Query(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, out)
}
