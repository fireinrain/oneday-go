package thsweb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCBUniverse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"list":[
			{"bond_code":"110001","bond_name":"转债甲","listing_date":"2021-01-05","code":"600000","name":"甲股"},
			{"bond_code":"123001","bond_name":"转债乙","listing_date":"2022-02-01","code":"000001","name":"乙股"},
			{"bond_code":"400001","bond_name":"非沪深","listing_date":"2021-01-01","code":"600002"},
			{"bond_code":"110002","bond_name":"无上市日","listing_date":"None","code":"600003"},
			{"bond_code":"110003","bond_name":"无正股","listing_date":"2021-01-01","code":""}
		]}`))
	}))
	defer srv.Close()

	src := New(time.Second)
	src.cbURL = srv.URL
	rows, err := src.CBUniverse(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %v", rows)
	}
	byCode := map[string]map[string]any{}
	for _, r := range rows {
		byCode[r["code"].(string)] = r
	}
	if byCode["110001"]["market"] != 1 || byCode["110001"]["stock_market"] != 1 ||
		byCode["110001"]["stock_name"] != "甲股" {
		t.Fatalf("110001 = %v", byCode["110001"])
	}
	if byCode["123001"]["market"] != 0 || byCode["123001"]["stock_market"] != 0 {
		t.Fatalf("123001 = %v", byCode["123001"])
	}
}
