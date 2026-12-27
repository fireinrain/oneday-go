package wencai

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	libwencai "github.com/fireinrain/wencai-go/wencai"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
)

type fakeQuerier struct {
	calls    int
	question string
	opts     libwencai.QueryOptions
	res      *libwencai.Result
	err      error
}

func (f *fakeQuerier) QueryWithOptions(_ context.Context, question string, opts libwencai.QueryOptions) (*libwencai.Result, error) {
	f.calls++
	f.question = question
	f.opts = opts
	if f.err != nil {
		return nil, f.err
	}
	if f.res != nil {
		return f.res, nil
	}
	return &libwencai.Result{}, nil
}

func newRedisCache(t *testing.T) *cache.Cache {
	t.Helper()
	mr := miniredis.RunT(t)
	cfg := cache.DefaultConfig()
	cfg.Addr = mr.Addr()
	c := cache.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	return c
}

func sampleResult() *libwencai.Result {
	return &libwencai.Result{
		RowCount:     45,
		PagesFetched: 1,
		Components: []map[string]any{{
			"show_type": "xuangu_tableV1",
			"data": map[string]any{
				"columns": []any{
					map[string]any{"key": "股票代码", "index_name": "股票代码", "type": "STR", "label": "code"},
					map[string]any{"key": "股票简称", "index_name": "股票简称", "type": "STR", "label": "name"},
					map[string]any{"key": "最新价", "index_name": "最新价", "type": "DOUBLE", "unit": "元", "label": "price"},
				},
			},
		}},
		Rows: []map[string]any{
			{"股票代码": "000001.SZ", "股票简称": "平安银行", "最新价": 12.06, "code": "000001", "market_code": 33},
			{"股票代码": "600519.SH", "股票简称": "贵州茅台", "最新价": 1500.0, "code": "600519", "market_code": 17},
		},
	}
}

func TestQueryValidation(t *testing.T) {
	f := &fakeQuerier{}
	svc := NewService(f, nil)
	cases := []struct {
		name string
		in   QueryRequest
		want string
	}{
		{"空问句", QueryRequest{Question: "   "}, "请输入选股问句"},
		{"超长问句", QueryRequest{Question: strings.Repeat("涨", MaxQuestionRunes+1)}, "问句过长"},
		{"不支持的类型", QueryRequest{Question: "今日涨停", QueryType: "bond"}, "不支持的查询类型"},
		{"非法排序方向", QueryRequest{Question: "今日涨停", SortKey: "最新价", SortOrder: "random"}, "排序方向"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Query(context.Background(), tc.in)
			var ae *apperr.Error
			if !errors.As(err, &ae) || ae.Status != http.StatusUnprocessableEntity {
				t.Fatalf("err = %v, want 422 apperr", err)
			}
			if !strings.Contains(ae.Message, tc.want) {
				t.Fatalf("message = %q, want contains %q", ae.Message, tc.want)
			}
		})
	}
	if f.calls != 0 {
		t.Fatalf("校验失败不应访问上游, calls = %d", f.calls)
	}
}

func TestQueryNormalizesAndBuildsColumns(t *testing.T) {
	f := &fakeQuerier{res: sampleResult()}
	svc := NewService(f, nil)
	fixed := time.Date(2026, 12, 27, 10, 30, 0, 0, time.UTC)
	svc.now = func() time.Time { return fixed }

	out, err := svc.Query(context.Background(), QueryRequest{Question: "  今日\t涨停\n 股票 "})
	if err != nil {
		t.Fatal(err)
	}
	if f.question != "今日 涨停 股票" {
		t.Fatalf("question = %q", f.question)
	}
	if f.opts.QueryType != "stock" || f.opts.Page != 1 || f.opts.PerPage != DefaultPerPage || f.opts.MaxPages != 1 {
		t.Fatalf("opts = %+v", f.opts)
	}
	if out.RowCount != 45 || out.PageCount != 3 || out.Page != 1 || out.PerPage != 20 {
		t.Fatalf("分页字段 = %+v", out)
	}
	if out.Cached || !strings.HasPrefix(out.FetchedAt, "2026-12-27T18:30:00+08:00") {
		t.Fatalf("cached=%v fetchedAt=%q", out.Cached, out.FetchedAt)
	}
	wantKeys := []string{"股票代码", "股票简称", "最新价", "code", "market_code"}
	if len(out.Columns) != len(wantKeys) {
		t.Fatalf("columns = %+v", out.Columns)
	}
	for i, k := range wantKeys {
		if out.Columns[i].Key != k {
			t.Fatalf("columns[%d] = %q, want %q", i, out.Columns[i].Key, k)
		}
	}
	if out.Columns[2].Unit != "元" || out.Columns[2].Title != "最新价" {
		t.Fatalf("列元数据丢失: %+v", out.Columns[2])
	}
	if len(out.Rows) != 2 {
		t.Fatalf("rows = %d", len(out.Rows))
	}
}

func TestQuerySortAndPaginationOptions(t *testing.T) {
	f := &fakeQuerier{res: sampleResult()}
	svc := NewService(f, nil)
	_, err := svc.Query(context.Background(), QueryRequest{
		Question: "今日涨停", QueryType: "ZHISHU", Page: 2, PerPage: 500,
		SortKey: " 最新价 ", SortOrder: "asc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.opts.QueryType != "zhishu" || f.opts.Page != 2 || f.opts.PerPage != MaxPerPage {
		t.Fatalf("opts = %+v", f.opts)
	}
	if f.opts.SortKey != "最新价" || f.opts.SortOrder != "asc" {
		t.Fatalf("sort opts = %+v", f.opts)
	}
}

func TestQueryCacheAndRefresh(t *testing.T) {
	c := newRedisCache(t)
	f := &fakeQuerier{res: sampleResult()}
	svc := NewService(f, c)
	ctx := context.Background()
	req := QueryRequest{Question: "今日涨停", PerPage: 20}

	a, err := svc.Query(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Query(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if f.calls != 1 {
		t.Fatalf("第二次应命中缓存, calls = %d", f.calls)
	}
	if a.Cached || !b.Cached {
		t.Fatalf("cached flags a=%v b=%v", a.Cached, b.Cached)
	}
	if len(b.Rows) != len(a.Rows) || len(b.Columns) != len(a.Columns) {
		t.Fatalf("缓存结果应完整: %+v", b)
	}

	// Refresh 跳过读取但会重新写入缓存。
	if _, err := svc.Query(ctx, QueryRequest{Question: "今日涨停", PerPage: 20, Refresh: true}); err != nil {
		t.Fatal(err)
	}
	if f.calls != 2 {
		t.Fatalf("Refresh 应回源, calls = %d", f.calls)
	}
	// 不同页不共享缓存。
	if _, err := svc.Query(ctx, QueryRequest{Question: "今日涨停", PerPage: 20, Page: 2}); err != nil {
		t.Fatal(err)
	}
	if f.calls != 3 {
		t.Fatalf("不同页应各自回源, calls = %d", f.calls)
	}
}

func TestQueryNoRowsReturnsEmptyResult(t *testing.T) {
	f := &fakeQuerier{err: libwencai.ErrNoRows}
	svc := NewService(f, nil)
	out, err := svc.Query(context.Background(), QueryRequest{Question: "不存在的条件"})
	if err != nil {
		t.Fatalf("ErrNoRows 应作为空结果, got err %v", err)
	}
	if out.RowCount != 0 || len(out.Rows) != 0 || out.Columns == nil {
		t.Fatalf("out = %+v", out)
	}
}

func TestQueryNilQuerier(t *testing.T) {
	svc := NewService(nil, nil)
	_, err := svc.Query(context.Background(), QueryRequest{Question: "今日涨停"})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Status != http.StatusServiceUnavailable {
		t.Fatalf("err = %v, want 503", err)
	}
}

func TestQueryErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
		msg  string
	}{
		{"反爬403", libwencai.ErrAntiBot, http.StatusTooManyRequests, "访问限制"},
		{"HTTP401", &libwencai.HTTPError{StatusCode: http.StatusUnauthorized, URL: "https://x"}, http.StatusTooManyRequests, "WENCAI_COOKIE"},
		{"HTTP502", &libwencai.HTTPError{StatusCode: http.StatusBadGateway, URL: "https://x"}, http.StatusBadGateway, "HTTP 502"},
		{"业务错误", &libwencai.BusinessError{StatusCode: 1, Message: "问句无法理解"}, http.StatusUnprocessableEntity, "问句无法理解"},
		{"响应异常", &libwencai.ResponseError{Message: "bad json"}, http.StatusBadGateway, "无法识别"},
		{"未知错误", errors.New("boom"), http.StatusBadGateway, "问财查询失败"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewService(&fakeQuerier{err: tc.err}, nil)
			_, err := svc.Query(context.Background(), QueryRequest{Question: "今日涨停"})
			var ae *apperr.Error
			if !errors.As(err, &ae) {
				t.Fatalf("err = %v, want apperr", err)
			}
			if ae.Status != tc.want || !strings.Contains(ae.Message, tc.msg) {
				t.Fatalf("status=%d msg=%q, want %d contains %q", ae.Status, ae.Message, tc.want, tc.msg)
			}
		})
	}

	// context 取消失败原样返回，由 HTTP 层/日志处理，不包装成 502。
	svc := NewService(&fakeQuerier{err: context.Canceled}, nil)
	if _, err := svc.Query(context.Background(), QueryRequest{Question: "今日涨停"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("context.Canceled 应原样返回, got %v", err)
	}
}

func TestExtractColumnsNonTableFallsBackToSortedRowKeys(t *testing.T) {
	r := &libwencai.Result{
		Rows: []map[string]any{{"b": 2, "a": 1, "c": 3}},
	}
	cols := extractColumns(r)
	if len(cols) != 3 || cols[0].Key != "a" || cols[1].Key != "b" || cols[2].Key != "c" {
		t.Fatalf("cols = %+v", cols)
	}
}
