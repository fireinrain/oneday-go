package live

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func TestCaptureYesterdayZT(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("date") == "20260106" {
			_, _ = w.Write([]byte(`{"rc":0,"data":{"pool":[{
				"c":"600000","n":"浦发银行","p":12345,"ztp":10000,"zdp":5.55,
				"amount":1000.5,"hs":3.2,"zf":6.7,"ylbc":2,
				"zttj":{"days":2,"ct":3},"hybk":"银行"}]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"rc":0,"data":{"pool":[]}}`))
	}))
	defer srv.Close()

	src := NewYesterdaySource(time.Second, 1, nil)
	src.url = srv.URL
	svc := NewService(store.New(db), nil).WithYesterday(src)

	n, err := svc.CaptureYesterdayZT(ctx, "20260106")
	if err != nil || n != 1 {
		t.Fatalf("CaptureYesterdayZT = %d, %v", n, err)
	}
	var (
		name       string
		price, chg float64
		openRatio  *float64
	)
	if err := db.QueryRow(`SELECT name, price, change_pct, open_ratio FROM yesterday_zt_perf
		WHERE date='20260106' AND code='600000'`).Scan(&name, &price, &chg, &openRatio); err != nil {
		t.Fatal(err)
	}
	if name != "浦发银行" || price != 12.35 || chg != 5.55 || openRatio != nil {
		t.Fatalf("row = %s %v %v %v", name, price, chg, openRatio)
	}

	// 当天已有记录 → 跳过，返回 0。
	if n2, err := svc.CaptureYesterdayZT(ctx, "20260106"); err != nil || n2 != 0 {
		t.Fatalf("second capture = %d, %v", n2, err)
	}
	// 落库后统计接口可读。
	stats, err := svc.YesterdayZTStats(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	series, _ := stats["series"].([]map[string]any)
	if len(series) != 1 || series[0]["date"] != "20260106" {
		t.Fatalf("series = %v", stats["series"])
	}
}
