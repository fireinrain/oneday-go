package review

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/review"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// contractRepo 是 Handler 契约测试用的内存 Repository（不依赖数据库）。
type contractRepo struct {
	dates   []string
	rows    map[review.PoolKind][]map[string]any
	amounts map[string]review.MarketAmount
}

func (r *contractRepo) PoolDates(context.Context) ([]string, error) { return r.dates, nil }

func (r *contractRepo) PoolRows(_ context.Context, kind review.PoolKind, start, end string) ([]review.PoolStock, error) {
	out := make([]review.PoolStock, 0)
	for _, row := range r.rows[kind] {
		d, _ := row["date"].(string)
		if d >= start && d <= end {
			out = append(out, review.PoolStock(row))
		}
	}
	return out, nil
}

func (r *contractRepo) MarketAmounts(context.Context, string, string) (map[string]review.MarketAmount, error) {
	return r.amounts, nil
}

func newContractRepo() *contractRepo {
	a1, a2 := 100.5, 120.5
	return &contractRepo{
		dates: []string{"20260105", "20260106"},
		rows: map[review.PoolKind][]map[string]any{
			review.PoolLimitUp: {
				{"date": "20260105", "code": "000001", "name": "平安银行", "consecutive": 1, "industry": "银行"},
				{"date": "20260105", "code": "000002", "name": "万科A", "consecutive": 2, "industry": "房地产"},
				{"date": "20260105", "code": "900001", "name": "*ST测试", "consecutive": 3, "industry": "其他"},
				{"date": "20260106", "code": "000002", "name": "万科A", "consecutive": 3, "industry": "房地产"},
				{"date": "20260106", "code": "000003", "name": "国农科技", "consecutive": 1, "industry": "银行"},
				{"date": "20260106", "code": "900002", "name": "ST测试", "consecutive": 5, "industry": "其他"},
			},
			review.PoolBreak: {
				{"date": "20260106", "code": "000004", "name": "炸板股"},
				{"date": "20260106", "code": "900003", "name": "ST炸板"},
			},
			review.PoolLimitDown: {
				{"date": "20260106", "code": "000005", "name": "跌停股"},
				{"date": "20260106", "code": "900004", "name": "ST跌停"},
			},
		},
		amounts: map[string]review.MarketAmount{
			"20260105": {TotalAmount: &a1},
			"20260106": {TotalAmount: &a2},
		},
	}
}

// TestHandlerContract 固化复盘 HTTP 契约：路径、状态码、JSON 字段名与池记录透传字段。
func TestHandlerContract(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), NewHandler(review.NewService(newContractRepo(), nil), nil))

	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}

	rec := get("/api/review/dates")
	if rec.Code != http.StatusOK {
		t.Fatalf("dates status = %d", rec.Code)
	}
	var dates struct {
		Code int `json:"code"`
		Data struct {
			Dates []string `json:"dates"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dates); err != nil {
		t.Fatal(err)
	}
	if dates.Code != 0 || len(dates.Data.Dates) != 2 || dates.Data.Dates[1] != "20260106" {
		t.Fatalf("dates = %+v", dates)
	}

	rec = get("/api/review/overview?date=20260106")
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status = %d", rec.Code)
	}
	var ov struct {
		Code int `json:"code"`
		Data struct {
			Date      string           `json:"date"`
			ZTCount   int              `json:"zt_count"`
			ZBCount   int              `json:"zb_count"`
			DTCount   int              `json:"dt_count"`
			SealRate  float64          `json:"seal_rate"`
			LimitUp   []map[string]any `json:"limit_up"`
			BreakPool []map[string]any `json:"break_pool"`
			LimitDown []map[string]any `json:"limit_down"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	d := ov.Data
	if ov.Code != 0 || d.Date != "20260106" || d.ZTCount != 2 || d.ZBCount != 1 || d.DTCount != 1 ||
		len(d.LimitUp) != 2 || len(d.BreakPool) != 1 || len(d.LimitDown) != 1 {
		t.Fatalf("overview = %+v", ov)
	}
	// 池记录保持原列透传（含 code/name/industry 等字段）。
	if d.LimitUp[0]["code"] == nil || d.LimitUp[0]["name"] == nil || d.LimitUp[0]["industry"] == nil {
		t.Fatalf("limit_up row = %+v", d.LimitUp[0])
	}

	rec = get("/api/review/ladder?date=20260106")
	if rec.Code != http.StatusOK {
		t.Fatalf("ladder status = %d", rec.Code)
	}
	var ladder struct {
		Data struct {
			Date   string `json:"date"`
			Levels []struct {
				Height int              `json:"height"`
				Stocks []map[string]any `json:"stocks"`
				Count  int              `json:"count"`
			} `json:"levels"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ladder); err != nil {
		t.Fatal(err)
	}
	if ladder.Data.Date != "20260106" || len(ladder.Data.Levels) != 2 ||
		ladder.Data.Levels[0].Height != 3 || ladder.Data.Levels[0].Stocks[0]["code"] != "000002" ||
		ladder.Data.Levels[0].Stocks[0]["industry"] != "房地产" {
		t.Fatalf("ladder = %+v", ladder)
	}

	rec = get("/api/review/sector?date=20260106")
	if rec.Code != http.StatusOK {
		t.Fatalf("sector status = %d", rec.Code)
	}
}
