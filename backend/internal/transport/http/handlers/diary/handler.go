package diary

import (
	"strconv"

	"github.com/fireinrain/oneday-go/backend/internal/modules/diary"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是日记 HTTP 处理器。
type Handler struct {
	svc *diary.Service
}

// NewHandler 创建处理器。
func NewHandler(svc *diary.Service) *Handler {
	return &Handler{svc: svc}
}

// Save 处理 POST /api/diary。
func (h *Handler) Save(c *echo.Context) error {
	var in diary.SaveInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	data, err := h.svc.Save(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// Get 处理 GET /api/diary/entry/:date。
func (h *Handler) Get(c *echo.Context) error {
	data, err := h.svc.Get(c.Request().Context(), c.Param("date"))
	if err != nil {
		return err
	}
	return httpx.Success(c, data)
}

// List 处理 GET /api/diary/list。
func (h *Handler) List(c *echo.Context) error {
	page, err := intQuery(c, "page", 1)
	if err != nil {
		return err
	}
	pageSize, err := intQuery(c, "page_size", 20)
	if err != nil {
		return err
	}
	if page < 1 {
		return apperr.Validation("page: 必须 >= 1")
	}
	if pageSize < 1 || pageSize > 200 {
		return apperr.Validation("page_size: 必须在 1-200 之间")
	}

	f := diary.Filter{
		Start: c.QueryParam("start"),
		End:   c.QueryParam("end"),
		Mood:  c.QueryParam("mood"),
		Tag:   c.QueryParam("tag"),
	}
	items, total, pages, err := h.svc.List(c.Request().Context(), f, page, pageSize)
	if err != nil {
		return err
	}
	if page > pages {
		page = pages
	}
	return httpx.Success(c, httpx.Paginated(items, total, page, pageSize))
}

// Delete 处理 DELETE /api/diary/entry/:date。
func (h *Handler) Delete(c *echo.Context) error {
	if err := h.svc.Delete(c.Request().Context(), c.Param("date")); err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"deleted": true})
}

// Moods 处理 GET /api/diary/moods。
func (h *Handler) Moods(c *echo.Context) error {
	return httpx.Success(c, map[string]any{"moods": diary.MoodLabels})
}

// ProfitSeries 处理 GET /api/diary/profit-series。
func (h *Handler) ProfitSeries(c *echo.Context) error {
	series, err := h.svc.ProfitSeries(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"series": series})
}

// AutoFill 处理 POST /api/diary/auto-fill。
func (h *Handler) AutoFill(c *echo.Context) error {
	var in diary.AutoFillInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	row := h.svc.AutoFill(c.Request().Context(), in.Date)
	out := map[string]any{"date": in.Date}
	for k, v := range row {
		out[k] = v
	}
	return httpx.Success(c, out)
}

// Export 处理 GET /api/diary/export?fmt=。
func (h *Handler) Export(c *echo.Context) error {
	format := c.QueryParam("fmt")
	if format == "" {
		format = "json"
	}
	exp, err := h.svc.Export(c.Request().Context(), format)
	if err != nil {
		return err
	}
	c.Response().Header().Set(echo.HeaderContentDisposition,
		"attachment; filename="+exp.Filename)
	return c.Blob(200, exp.ContentType, exp.Content)
}

// Import 处理 POST /api/diary/import。
func (h *Handler) Import(c *echo.Context) error {
	var in diary.ImportInput
	if err := c.Bind(&in); err != nil {
		return apperr.Validation("请求体格式错误")
	}
	n, err := h.svc.Import(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"imported": n})
}

// Clear 处理 DELETE /api/diary。
func (h *Handler) Clear(c *echo.Context) error {
	n, err := h.svc.Clear(c.Request().Context())
	if err != nil {
		return err
	}
	return httpx.Success(c, map[string]any{"deleted": n})
}

func intQuery(c *echo.Context, name string, def int) (int, error) {
	raw := c.QueryParam(name)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, apperr.Validation(name + ": 必须是整数")
	}
	return n, nil
}
