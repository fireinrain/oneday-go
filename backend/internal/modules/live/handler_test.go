package live

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/marketdata/hithink"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

func TestTHSRoutesUnavailable(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), NewHandler(NewService(nil, nil)))

	for _, path := range []string{"/api/live/ths/changes", "/api/live/ths/popularity"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 503", path, rec.Code)
		}
		var env httpx.Envelope
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("%s decode: %v", path, err)
		}
		if env.Code != 503 || env.Message == "" {
			t.Fatalf("%s envelope = %+v", path, env)
		}
	}
}

func TestMapTHSChanges(t *testing.T) {
	ts := time.Date(2026, 12, 4, 10, 30, 15, 0, timeutil.CN)
	got := mapTHSChanges([]hithink.Anomaly{{
		TagName: "大涨", TagCode: "SHARP_RISE", KeyWordList: []string{"a", "b"},
		LastAnomalyTime: ts.UnixMilli(),
	}})
	if len(got) != 1 {
		t.Fatalf("got = %v", got)
	}
	row := got[0]
	if row["time"] != "10:30" || row["published_at"] != "2026-12-04 10:30:15" {
		t.Fatalf("time = %v / %v", row["time"], row["published_at"])
	}
	if row["title"] != "大涨" || row["main_title"] != "大涨" || row["type"] != "SHARP_RISE" || row["news_title"] != "a,b" {
		t.Fatalf("row = %v", row)
	}
	if codes, ok := row["codes"].([]any); !ok || len(codes) != 0 {
		t.Fatalf("codes = %v", row["codes"])
	}
}

func TestMapTHSPopularity(t *testing.T) {
	got := mapTHSPopularity([]hithink.HotStock{
		{Rank: 1, RankChange: 7, Ticker: "603822", Name: "嘉澳环保"},
		{Rank: 2, RankChange: -1, Ticker: "600000", Name: "浦发银行"},
	})
	if len(got) != 2 || got[0]["rank"] != 1 || got[0]["rank_change"] != 7 ||
		got[0]["code"] != "603822" || got[1]["name"] != "浦发银行" {
		t.Fatalf("got = %v", got)
	}
}
