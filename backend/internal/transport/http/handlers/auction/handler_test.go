package auction

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auction"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/platform/tasks"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

func newTestHandler(t *testing.T) (*echo.Echo, *tasks.Manager) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO trade_calendar(cal_date, is_open) VALUES('20260107', 1)`,
		`INSERT INTO call_auction_snapshot
			(date, code, name, price, pre_close, gap_pct, vol, amount, float_mv, free_float_mv, captured_at)
			VALUES('20260106','000001','平安银行',10.2,10,2.0,150,1500,1000,800,'2026-01-06 09:26:00')`,
		`INSERT INTO daily_kline(code, date, open, high, low, close, volume, amount) VALUES
			('000001','20260105',9.9,10.1,9.8,10.0,1000,1000000),
			('000001','20260106',10.0,10.5,9.9,10.4,1200,1200000),
			('000001','20260107',10.4,10.8,10.3,10.7,1300,1300000)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	cfg := tasks.DefaultConfig()
	cfg.ResultTTL = time.Minute
	mgr := tasks.NewManager(cfg)
	t.Cleanup(func() { _ = mgr.Shutdown(context.Background()) })
	h := NewHandler(auction.NewService(store.New(db)), mgr)
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), h, nil, nil)
	return e, mgr
}

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) httpx.Envelope {
	t.Helper()
	var env httpx.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析响应失败: %v body=%s", err, rec.Body.String())
	}
	return env
}

func TestValidationReadsCacheAndRefreshAsync(t *testing.T) {
	e, mgr := newTestHandler(t)

	// 未预计算时 GET 只读缓存并明确返回 404，不在请求线程里触发重算。
	req := httptest.NewRequest(http.MethodGet, "/api/auction/validation?max_dates=120", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("not-ready status = %d body = %s", rec.Code, rec.Body)
	}
	if env := decodeEnvelope(t, rec); env.Message == "" {
		t.Fatal("404 应返回可读提示")
	}

	// POST 只提交任务并立即返回 task_id。
	req = httptest.NewRequest(http.MethodPost, "/api/auction/validation/refresh?max_dates=120", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh status = %d body = %s", rec.Code, rec.Body)
	}
	env := decodeEnvelope(t, rec)
	data, _ := env.Data.(map[string]any)
	tid, _ := data["task_id"].(string)
	if tid == "" {
		t.Fatalf("缺少 task_id: %v", data)
	}

	// 轮询任务状态接口直到完成。
	deadline := time.Now().Add(3 * time.Second)
	for {
		req = httptest.NewRequest(http.MethodGet, "/api/auction/validation/task/"+tid, nil)
		rec = httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("task status = %d body = %s", rec.Code, rec.Body)
		}
		env = decodeEnvelope(t, rec)
		taskData, _ := env.Data.(map[string]any)
		status, _ := taskData["status"].(string)
		if status == "done" {
			break
		}
		if status == "error" {
			t.Fatalf("任务失败: %v", taskData["error"])
		}
		if time.Now().After(deadline) {
			t.Fatalf("任务超时未完成: %v", taskData)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if task, ok := mgr.Get(tasks.TaskID(tid)); !ok || task.Result == nil {
		t.Fatalf("任务结果缺失: %+v", task)
	}

	// 任务完成后 GET 读取持久化结果。
	req = httptest.NewRequest(http.MethodGet, "/api/auction/validation?max_dates=120", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ready status = %d body = %s", rec.Code, rec.Body)
	}
	env = decodeEnvelope(t, rec)
	got, _ := env.Data.(map[string]any)
	if got["generated_at"] == "" || got["max_dates"] == nil {
		t.Fatalf("持久化结果缺少元信息: %v", got)
	}

	// 不存在的任务。
	req = httptest.NewRequest(http.MethodGet, "/api/auction/validation/task/nope", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown task status = %d", rec.Code)
	}
}

func TestValidationRefreshWithoutTaskManager(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(auction.NewService(store.New(db)), nil)
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), h, nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/auction/validation/refresh?max_dates=120", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
}
