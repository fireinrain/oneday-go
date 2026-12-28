package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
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

func TestErrorHandlerUpstreamHidesDetailsAndReturnsRequestID(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = (&ErrorHandler{}).Handle
	secret := errors.New(`Get "https://apiuser:secret@upstream.example.com/internal/path?token=abc": dial tcp 10.1.2.3:443: connection refused; dsn=postgres://root:pw@db:5432/prod`)
	e.GET("/indices", func(c *echo.Context) error {
		// 模拟 RequestID 中间件在响应头写入请求 ID。
		c.Response().Header().Set(echo.HeaderXRequestID, "req-123")
		return apperr.Upstream("指数日K暂不可用", secret)
	})

	req := httptest.NewRequest(http.MethodGet, "/indices", nil)
	req.Header.Set(echo.HeaderXRequestID, "req-123")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	body := rec.Body.String()
	var env Envelope
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Code != 502 || env.Message != "指数日K暂不可用" || env.RequestID != "req-123" {
		t.Fatalf("envelope = %+v", env)
	}
	for _, leaked := range []string{"upstream.example.com", "secret", "dial tcp", "postgres://", "internal/path", "token="} {
		if strings.Contains(body, leaked) {
			t.Errorf("error response leaked %q: %s", leaked, body)
		}
	}
}

func TestErrorHandlerHTTP500HidesMessage(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = (&ErrorHandler{}).Handle
	e.GET("/boom", func(c *echo.Context) error {
		return echo.NewHTTPError(http.StatusInternalServerError, "file /var/data/stock.db: permission denied")
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "/var/data") || strings.Contains(rec.Body.String(), "permission denied") {
		t.Fatalf("response leaked internal detail: %s", rec.Body.String())
	}
	var env Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Message != "服务器内部错误" {
		t.Fatalf("message = %q", env.Message)
	}
}

type errSentinel struct{}

func (errSentinel) Error() string { return "internal detail" }
