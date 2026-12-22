package live

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newTestChanges(t *testing.T, body string) *ChangesSource {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("type") == "" {
			t.Error("缺少 type 参数")
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	s := NewChangesSource(time.Second, 1, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.url = srv.URL
	return s
}

const changesFixture = `{"rc":0,"data":{"allstock":[
	{"c":"600000","n":"浦发银行","tm":"093000","i":"0.0512,10.5,0.0512"},
	{"c":"000001","n":"平安银行","tm":"093100","i":"-0.02,9.8,-0.02"},
	{"c":"830001","n":"北交所","tm":"093200","i":"0.1,5,0.1"},
	{"c":"900001","n":"ST退市","tm":"093300","i":"0.1,5,0.1"},
	{"c":"600001","n":"*ST测试","tm":"093400","i":"0.1,5,0.1"},
	{"c":"600000","n":"浦发银行","tm":"093500","i":"0.06,10.6,0.06"}
]}}`

func TestChangesFilterAndOrder(t *testing.T) {
	s := newTestChanges(t, changesFixture)
	res, err := s.Fetch(context.Background(), "8201", true, 200)
	if err != nil {
		t.Fatal(err)
	}
	if res.TypeName != "火箭发射" || res.Total != 4 {
		t.Fatalf("res = %+v", res)
	}
	if len(res.Items) != 4 {
		t.Fatalf("items = %d", len(res.Items))
	}
	// 按时间倒序（注意：原过滤只排除 4/9 开头，8 开头的北交所保留）。
	if res.Items[0].Time != "093500" || res.Items[1].Time != "093200" || res.Items[2].Time != "093100" {
		t.Fatalf("order = %+v", res.Items)
	}
	// 同一只票当日第几次出现（在截断前统计）。
	if res.Items[0].Times != 2 || res.Items[3].Times != 1 {
		t.Fatalf("times = %d/%d", res.Items[0].Times, res.Items[3].Times)
	}
	if res.Items[3].Pct == nil || *res.Items[3].Pct != 5.12 {
		t.Fatalf("pct = %v", res.Items[3].Pct)
	}

	// 不过滤 ST/三板。
	all, err := s.Fetch(context.Background(), "8201", false, 200)
	if err != nil {
		t.Fatal(err)
	}
	if all.Total != 6 {
		t.Fatalf("total = %d, want 6", all.Total)
	}

	// limit 只截断返回列表，total 保持。
	short, err := s.Fetch(context.Background(), "8201", true, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(short.Items) != 2 || short.Total != 4 {
		t.Fatalf("short = %+v", short)
	}
}

func TestChangesErrors(t *testing.T) {
	s := newTestChanges(t, `{"rc":1,"data":{}}`)
	if _, err := s.Fetch(context.Background(), "8201", true, 10); err == nil {
		t.Fatal("rc != 0 应报错")
	}

	ok := newTestChanges(t, changesFixture)
	if _, err := ok.Fetch(context.Background(), "bad", true, 10); err == nil {
		t.Fatal("未知异动类型应报错")
	}
}
