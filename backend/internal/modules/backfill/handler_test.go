package backfill

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/tasks"
	"github.com/fireinrain/fight-for-stock/backend/internal/shared/httpx"
)

func TestDailyRunAndTask(t *testing.T) {
	mgr := tasks.NewManager(time.Minute)
	h := NewHandler(nil, mgr)
	h.SetDailyRunner(func(_ context.Context, lightOnly bool) (any, error) {
		if lightOnly {
			return []string{"snapshot"}, nil
		}
		return "done", nil
	})
	e := echo.New()
	e.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e.Group("/api"), h)

	req := httptest.NewRequest(http.MethodPost, "/api/admin/backfill/daily-run?light_only=true", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	var env httpx.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	data := env.Data.(map[string]any)
	tid, _ := data["task_id"].(string)
	if tid == "" || data["mode"] != "light" || data["status"] != "running" {
		t.Fatalf("data = %v", data)
	}

	// 等待后台任务结束。
	var task tasks.Task
	deadline := time.Now().Add(2 * time.Second)
	for {
		var ok bool
		task, ok = mgr.Get(tid)
		if !ok {
			t.Fatal("task 不存在")
		}
		if task.Status != tasks.StatusRunning || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if task.Status != tasks.StatusDone {
		t.Fatalf("task = %+v", task)
	}
	if res, ok := task.Result.([]string); !ok || len(res) != 1 || res[0] != "snapshot" {
		t.Fatalf("result = %v", task.Result)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/admin/backfill/daily-task/"+tid, nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("task status = %d body = %s", rec.Code, rec.Body)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/admin/backfill/daily-task/nope", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown task status = %d", rec.Code)
	}

	// 未注入 runner → 503。
	h2 := NewHandler(nil, mgr)
	e2 := echo.New()
	e2.HTTPErrorHandler = (&httpx.ErrorHandler{}).Handle
	Register(e2.Group("/api"), h2)
	req = httptest.NewRequest(http.MethodPost, "/api/admin/backfill/daily-run", nil)
	rec = httptest.NewRecorder()
	e2.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured status = %d", rec.Code)
	}
}
