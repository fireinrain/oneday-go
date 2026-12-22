package cnindex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestConstituents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("indexcode") != "399006" {
			t.Errorf("indexcode = %s", r.URL.Query().Get("indexcode"))
		}
		_, _ = w.Write([]byte(`{"data":{"rows":[
			{"seccode":"300750","secname":"宁德时代","trade":"工业","weight":"12.345","dateStr":"2026-01-05"},
			{"seccode":"1","secname":"平安银行","trade":"金融","weight":"","dateStr":"2026-01-05"}
		]}}`))
	}))
	defer srv.Close()

	src := New(time.Second)
	src.sampleURL = srv.URL
	rows, err := src.Constituents(context.Background(), "399006")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	first := rows[0]
	if first["code"] != "300750" || first["name"] != "宁德时代" || first["industry"] != "工业" {
		t.Fatalf("first = %v", first)
	}
	if w, _ := first["weight"].(*float64); w == nil || *w != 12.345 {
		t.Fatalf("weight = %v", first["weight"])
	}
	if first["weight_str"] != "12.35%" || first["date"] != "2026-01-05" {
		t.Fatalf("first = %v", first)
	}
	second := rows[1]
	sw, _ := second["weight"].(*float64)
	if second["code"] != "000001" || sw != nil || second["weight_str"] != "-" {
		t.Fatalf("second = %v", second)
	}
}
