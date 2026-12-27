package wencai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	libwencai "github.com/fireinrain/wencai-go/wencai"
	"github.com/labstack/echo/v5"

	modwencai "github.com/fireinrain/oneday-go/backend/internal/modules/wencai"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

type stubQuerier struct{ lastOpts libwencai.QueryOptions }

func (s *stubQuerier) QueryWithOptions(_ context.Context, _ string, opts libwencai.QueryOptions) (*libwencai.Result, error) {
	s.lastOpts = opts
	return &libwencai.Result{
		RowCount:     1,
		PagesFetched: 1,
		Rows:         []map[string]any{{"股票代码": "000001.SZ", "股票简称": "平安银行"}},
	}, nil
}

func TestQueryEndpoint(t *testing.T) {
	q := &stubQuerier{}
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), NewHandler(modwencai.NewService(q, nil)))

	req := httptest.NewRequest(http.MethodPost, "/api/wencai/query",
		strings.NewReader(`{"question":"今日涨停","query_type":"stock","page":1,"per_page":20}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Code int                   `json:"code"`
		Data modwencai.QueryResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Code != 0 || env.Data.RowCount != 1 || len(env.Data.Rows) != 1 || env.Data.Rows[0]["股票简称"] != "平安银行" {
		t.Fatalf("env = %+v", env)
	}
	if len(env.Data.Columns) != 2 || env.Data.Columns[0].Key != "股票代码" {
		t.Fatalf("columns = %+v", env.Data.Columns)
	}
	if q.lastOpts.PerPage != 20 || q.lastOpts.Page != 1 {
		t.Fatalf("opts = %+v", q.lastOpts)
	}
}

func TestQueryEndpointValidationError(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), NewHandler(modwencai.NewService(&stubQuerier{}, nil)))

	req := httptest.NewRequest(http.MethodPost, "/api/wencai/query", strings.NewReader(`{"question":"  "}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Code != http.StatusUnprocessableEntity || !strings.Contains(env.Message, "请输入选股问句") {
		t.Fatalf("env = %+v", env)
	}
	if !strings.Contains(rec.Body.String(), "请输入选股问句") {
		t.Fatal("应返回校验提示")
	}
}
