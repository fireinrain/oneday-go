package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
)

func TestErrorHandlerAppError(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = (&ErrorHandler{}).Handle
	e.GET("/x", func(c *echo.Context) error {
		return apperr.Wrap(errSentinel{}, http.StatusBadRequest, 40001, "参数错误")
	})

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var env Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Code != 40001 || env.Message != "参数错误" || env.Data != nil {
		t.Errorf("envelope = %+v", env)
	}
}

func TestErrorHandlerInternalHidesDetails(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = (&ErrorHandler{}).Handle
	e.GET("/boom", func(c *echo.Context) error {
		return errSentinel{}
	})

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	var env Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Message != "服务器内部错误" {
		t.Errorf("message = %q, 不应泄露内部错误", env.Message)
	}
}

func TestPaginated(t *testing.T) {
	got := Paginated([]int{1, 2}, 21, 2, 10).(map[string]any)
	p := got["pagination"].(Pagination)
	if p.Pages != 3 || p.Total != 21 || p.Page != 2 || p.PageSize != 10 {
		t.Errorf("pagination = %+v", p)
	}
}

type errSentinel struct{}

func (errSentinel) Error() string { return "internal detail" }
