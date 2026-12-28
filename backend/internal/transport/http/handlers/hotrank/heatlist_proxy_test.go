package hotrank

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
)

func TestHeatListProxyDisabled(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("停用后不应再请求第三方: %s", r.URL.String())
	}))
	defer upstream.Close()

	e := echo.New()
	RegisterHeatListProxy(e.Group("/api"), NewHeatListProxy(upstream.Client()))

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/hot-rank/heat-list"},
		{http.MethodGet, "/api/hot-rank/heat-proxy/companys/app.js"},
		{http.MethodPost, "/api/hot-rank/heat-proxy/companys/api-proxy.php"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusGone {
			t.Errorf("%s %s status = %d, want 410", tc.method, tc.path, rec.Code)
		}
	}
}
