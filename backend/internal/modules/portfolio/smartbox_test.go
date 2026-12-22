package portfolio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseSmartbox(t *testing.T) {
	text := `v_hint="sh~600000~浦发银行~pf~GP-A^sz~000001~平安银行~pf~GP-A^` +
		`sz~159915~创业板ETF~jj~ETF^sz~123001~不支持~x~OTHER^sh~600001~\u6b63\u592a\u94a2\u94c1~pf~GP-A";`
	items := ParseSmartbox(text, 12)
	if len(items) != 4 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Code != "600000" || items[0].Kind != "stock" {
		t.Fatalf("item[0] = %+v", items[0])
	}
	if items[2].Kind != "fund" {
		t.Fatalf("item[2] = %+v", items[2])
	}
	if items[3].Name != "正太钢铁" {
		t.Fatalf("unicode 转义失败: %q", items[3].Name)
	}

	if limited := ParseSmartbox(text, 1); len(limited) != 1 {
		t.Fatalf("limit = %d, want 1", len(limited))
	}
	if empty := ParseSmartbox(`v_hint="";`, 12); len(empty) != 0 {
		t.Fatalf("空响应 = %+v", empty)
	}
}

func TestSmartboxSearchHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "浦发" {
			t.Errorf("q = %s", r.URL.Query().Get("q"))
		}
		_, _ = w.Write([]byte(`v_hint="sh~600000~浦发银行~pf~GP-A^";`))
	}))
	defer srv.Close()

	s := NewSmartboxSource(time.Second)
	s.url = srv.URL
	items := s.Search(context.Background(), "浦发", 12)
	if len(items) != 1 || items[0].Name != "浦发银行" {
		t.Fatalf("items = %+v", items)
	}

	// 空查询不发请求。
	if got := s.Search(context.Background(), "  ", 12); len(got) != 0 {
		t.Fatalf("empty query = %+v", got)
	}
}

func TestSmartboxSearchFailureDegrades(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	s := NewSmartboxSource(time.Second)
	s.url = srv.URL
	if got := s.Search(context.Background(), "x", 12); len(got) != 0 {
		t.Fatalf("上游失败应降级为空: %+v", got)
	}
}
