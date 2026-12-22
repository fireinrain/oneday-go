package live

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
)

func TestTHSRoutesUnavailable(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), NewHandler(NewService(nil, nil)))

	for _, path := range []string{"/api/live/ths/changes", "/api/live/ths/popularity"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 503", path, rec.Code)
		}
		var env httpx.Envelope
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("%s decode: %v", path, err)
		}
		if env.Code != 503 || env.Message == "" {
			t.Fatalf("%s envelope = %+v", path, env)
		}
	}
}
