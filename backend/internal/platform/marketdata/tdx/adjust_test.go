package tdx

import (
	"testing"
	"time"

	"github.com/injoyai/tdx/v2/protocol"
)

func TestEventsFromProtocolGBBQ(t *testing.T) {
	at := time.Date(2026, 11, 10, 0, 0, 0, 0, time.Local)
	rows := []*protocol.Gbbq{
		{Code: "sh.603596", Time: at, Category: 1, C3: 4.2},
		{Code: "sh.603596", Time: at, Category: 9, C3: 4.2}, // 非 XRXD，跳过
		{Code: "sz.000001", Time: at, Category: 1},          // 全零，跳过
	}
	got := eventsFromProtocolGBBQ(rows)
	if len(got) != 1 {
		t.Fatalf("events = %+v", got)
	}
	if got[0].Code != "603596" || got[0].Date != "20261110" || got[0].Songzhuangu != 4.2 {
		t.Fatalf("event = %+v", got[0])
	}
}

func TestPlainCode(t *testing.T) {
	cases := map[string]string{
		"sh.603596": "603596",
		"sh603596":  "603596",
		"603596":    "603596",
		"sz000001":  "000001",
		"":          "",
		"abc":       "",
		"1234567":   "",
	}
	for in, want := range cases {
		if got := plainCode(in); got != want {
			t.Errorf("plainCode(%q) = %q, want %q", in, got, want)
		}
	}
}
