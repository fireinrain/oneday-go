package live

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

func TestMakeSignFixedVector(t *testing.T) {
	// 由 Python hashlib 生成：md5(sha1("a=1&b=2").hexdigest()).
	got := MakeSign(map[string]string{"a": "1", "b": "2"})
	if got != "4e13ecb1934db939e390065a9b63ecd8" {
		t.Fatalf("MakeSign = %s", got)
	}
}

func TestTelegraphFetch(t *testing.T) {
	now := time.Date(2026, 1, 5, 12, 0, 0, 0, timeutil.CN)
	dayStart := time.Date(2026, 1, 5, 0, 0, 0, 0, timeutil.CN).Unix()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sign") == "" {
			t.Error("缺少 sign")
		}
		lastTime := r.URL.Query().Get("last_time")
		if lastTime == fmt.Sprint(dayStart+86399) {
			items := make([]string, 0, 20)
			for i := 0; i < 20; i++ {
				items = append(items, fmt.Sprintf(`{"id":%d,"title":"t%d","content":"c","ctime":%d,"sort_score":"100"}`,
					i, i, dayStart+int64(1000+i)))
			}
			_, _ = fmt.Fprintf(w, `{"data":{"roll_data":[%s]}}`, strings.Join(items, ","))
			return
		}
		// 第二页：不足 20 条，且都在当日。
		_, _ = fmt.Fprintf(w, `{"data":{"roll_data":[
			{"id":99,"title":"x","content":"y","ctime":%d,"sort_score":"50"},
			{"id":98,"title":"x","content":"y","ctime":%d,"sort_score":"49"}]}}`, dayStart+500, dayStart+400)
	}))
	defer srv.Close()

	s := NewTelegraphSource(time.Second, 1)
	s.url = srv.URL
	s.now = func() time.Time { return now }

	res, err := s.Fetch(context.Background(), "important", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 22 {
		t.Fatalf("items = %d, want 22", len(res.Items))
	}
	if res.Items[0].Time != time.Unix(dayStart+1000, 0).In(timeutil.CN).Format("15:04:05") {
		t.Fatalf("time = %s", res.Items[0].Time)
	}
	if res.Cursor == nil || *res.Cursor != "49" || !res.HasMore {
		t.Fatalf("cursor=%v hasMore=%v", res.Cursor, res.HasMore)
	}
	if res.Category != "important" {
		t.Fatalf("category = %s", res.Category)
	}
}

func TestTelegraphOutOfDay(t *testing.T) {
	now := time.Date(2026, 1, 5, 12, 0, 0, 0, timeutil.CN)
	dayStart := time.Date(2026, 1, 5, 0, 0, 0, 0, timeutil.CN).Unix()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"data":{"roll_data":[{"id":1,"ctime":%d,"sort_score":"1"}]}}`, dayStart-10)
	}))
	defer srv.Close()

	s := NewTelegraphSource(time.Second, 1)
	s.url = srv.URL
	s.now = func() time.Time { return now }

	res, err := s.Fetch(context.Background(), "all", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 0 || res.HasMore {
		t.Fatalf("res = %+v", res)
	}
}

func TestTelegraphInvalidCategory(t *testing.T) {
	s := NewTelegraphSource(time.Second, 1)
	if _, err := s.Fetch(context.Background(), "bad", "", 1); err == nil {
		t.Fatal("非法分类应报错")
	}
}
