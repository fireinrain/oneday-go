package sina

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

// 期望值由 Node 运行 akshare 原 JS 解码器 + 补 19920504 后生成。
const wantCalendarHash = "39c1d23e9fbcad1a1c2a8fe45a87ee3059b07006f36d0fe1c6921a86d56c39bc"

func TestTradeCalendarMatchesOriginalJS(t *testing.T) {
	raw, err := os.ReadFile("testdata/klc_td_sh.txt")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer srv.Close()

	src := New(time.Second)
	src.calendarURL = srv.URL
	dates, err := src.TradeCalendar(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(dates) != 8797 {
		t.Fatalf("len = %d, want 8797", len(dates))
	}
	if dates[0] != "19901219" || dates[len(dates)-1] != "20261231" {
		t.Fatalf("range = %s ~ %s", dates[0], dates[len(dates)-1])
	}
	sum := sha256.Sum256([]byte(strings.Join(dates, "\n")))
	if got := hex.EncodeToString(sum[:]); got != wantCalendarHash {
		t.Fatalf("hash = %s, want %s", got, wantCalendarHash)
	}
	// 原实现补上的 1992-05-04。
	i := sort.SearchStrings(dates, "19920504")
	if i >= len(dates) || dates[i] != "19920504" {
		t.Fatal("缺少 19920504")
	}
}

func TestDecodeInvalidPayload(t *testing.T) {
	if _, err := DecodeKLCDates("!!!"); err == nil {
		t.Fatal("非法字符应报错")
	}
}
