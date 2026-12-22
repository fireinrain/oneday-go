package live

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

func TestYesterdayZTFetchAndEnrich(t *testing.T) {
	now := time.Date(2026, 1, 6, 9, 0, 0, 0, timeutil.CN)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("date") {
		case "20260106":
			_, _ = w.Write([]byte(`{"rc":0,"data":{"pool":[]}}`))
		case "20260105":
			_, _ = w.Write([]byte(`{"rc":0,"data":{"pool":[{
				"c":"600000","n":"浦发银行","p":12345,"ztp":10000,"zdp":5.55,
				"amount":1000.5,"hs":3.2,"zf":6.7,"ylbc":2,
				"zttj":{"days":2,"ct":3},"hybk":"银行"}]}}`))
		default:
			_, _ = w.Write([]byte(`{"rc":0,"data":{"pool":[]}}`))
		}
	}))
	defer srv.Close()

	open, prev := 10.5, 10.0
	s := NewYesterdaySource(time.Second, 1, func(context.Context, []string) (map[string]Quote, error) {
		return map[string]Quote{"600000": {Open: &open, PrevClose: &prev}}, nil
	})
	s.url = srv.URL
	s.now = func() time.Time { return now }

	res, err := s.Fetch(context.Background(), "", 7)
	if err != nil {
		t.Fatal(err)
	}
	if res.Date == nil || *res.Date != "20260105" {
		t.Fatalf("date = %v（应回退到上一日）", res.Date)
	}
	if len(res.Items) != 1 {
		t.Fatalf("items = %d", len(res.Items))
	}
	it := res.Items[0]
	if it.Code != "600000" || it.Name != "浦发银行" || it.Sector != "银行" {
		t.Fatalf("item = %+v", it)
	}
	if it.Price == nil || *it.Price != 12.35 || it.ZTPrice == nil || *it.ZTPrice != 10 {
		t.Fatalf("price = %v zt = %v", it.Price, it.ZTPrice)
	}
	if it.ChangePct == nil || *it.ChangePct != 5.55 || it.TurnoverRate == nil || *it.TurnoverRate != 3.2 {
		t.Fatalf("item = %+v", it)
	}
	if it.OpenRatio == nil || *it.OpenRatio != 5.0 {
		t.Fatalf("open_ratio = %v", it.OpenRatio)
	}
	if it.ZTDays != float64(2) && it.ZTDays != 2 && fmt.Sprint(it.ZTDays) != "2" {
		t.Fatalf("zt_days = %v", it.ZTDays)
	}
}

func TestYesterdayZTNoData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"rc":0,"data":{"pool":[]}}`))
	}))
	defer srv.Close()

	s := NewYesterdaySource(time.Second, 1, nil)
	s.url = srv.URL
	res, err := s.Fetch(context.Background(), "20260105", 3)
	if err != nil {
		t.Fatal(err)
	}
	if res.Date != nil || len(res.Items) != 0 {
		t.Fatalf("res = %+v", res)
	}
}

func TestYesterdayZTError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"rc":1,"data":{}}`))
	}))
	defer srv.Close()

	s := NewYesterdaySource(time.Second, 1, nil)
	s.url = srv.URL
	if _, err := s.Fetch(context.Background(), "20260105", 3); err == nil {
		t.Fatal("rc != 0 应报错")
	}
}
