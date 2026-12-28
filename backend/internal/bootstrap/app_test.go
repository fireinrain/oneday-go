package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/config"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/klinefill"
	"github.com/fireinrain/oneday-go/backend/internal/platform/tasks"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	httptransport "github.com/fireinrain/oneday-go/backend/internal/transport/http"
	authh "github.com/fireinrain/oneday-go/backend/internal/transport/http/handlers/auth"
)

type fakeKlineRange struct{ calls int }

func (f *fakeKlineRange) DailyKlineRange(_ context.Context, code, _, _ string) ([]marketdata.DailyBar, error) {
	f.calls++
	return []marketdata.DailyBar{{
		Code: code, Time: time.Date(2026, 1, 6, 0, 0, 0, 0, timeutil.CN),
		Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 100, Amount: 1000,
	}}, nil
}

func doJSON(t *testing.T, e *echo.Echo, method, path, body, session string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	if session != "" {
		// 浏览器主流程走 HttpOnly Cookie；写请求附带同源 Origin 以通过 CSRF 校验。
		req.Header.Set("Cookie", authh.SessionCookieName+"="+session)
		req.Header.Set("Origin", "http://example.com")
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

// login 登录并返回 HttpOnly 会话 Cookie 的值（响应 JSON 不再包含 token）。
func login(t *testing.T, e *echo.Echo, account, password string) string {
	t.Helper()
	rec := doJSON(t, e, http.MethodPost, "/api/auth/login",
		`{"email":"`+account+`","password":"`+password+`"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s = %d %s", account, rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == authh.SessionCookieName && c.Value != "" {
			return c.Value
		}
	}
	t.Fatalf("login %s 未设置会话 Cookie: %s", account, rec.Body.String())
	return ""
}

// TestWiringEndToEnd 验证 bootstrap 装配后的完整路由：全局鉴权、
// 复盘接口、策略日 K 的 data:write 补抓权限，以及自选/日记的写权限隔离。
func TestWiringEndToEnd(t *testing.T) {
	ctx := context.Background()
	cfg := config.Default()
	cfg.Data.Dir = t.TempDir()
	cfg.Cache.Enabled = false
	cfg.Scheduler.Enabled = false

	dbh, err := openDatabase(ctx, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	authSvc := auth.NewService(auth.NewSQLRepository(dbh.DB), auth.Config{
		AdminEmail: "admin@admin.com", AdminPassword: "admin123",
	})
	if err := authSvc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	dataStore := store.New(dbh.DB)
	dataStore.SetDialect(dbh.Dialect)
	if _, err := dbh.DB.Exec(`INSERT INTO limit_up_pool(date, code, name, consecutive) VALUES('20260106','000002','万科A',3)`); err != nil {
		t.Fatal(err)
	}
	if _, err := dbh.DB.Exec(`INSERT INTO daily_kline(code, date, close) VALUES('600000','20260105',10)`); err != nil {
		t.Fatal(err)
	}

	in := wireInfra(&cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), dbh.DB, dataStore, authSvc)
	fake := &fakeKlineRange{}
	in.klineRange = fake
	in.klineFill = klinefill.New(dataStore, fake)
	wiring := wireModules(in)
	e := httptransport.NewRouter(httptransport.RouterDeps{
		Config: &cfg, Log: in.log, DB: dbh.DB, Auth: authSvc, Mounts: wiring.routes,
	})
	defer func() { _ = dbh.DB.Close() }()

	// 未登录不能访问业务接口。
	if rec := doJSON(t, e, http.MethodGet, "/api/review/dates", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous review dates = %d", rec.Code)
	}

	adminToken := login(t, e, "admin@admin.com", "admin123")
	rec := doJSON(t, e, http.MethodGet, "/api/review/dates", "", adminToken)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"20260106"`) {
		t.Fatalf("review dates = %d %s", rec.Code, rec.Body.String())
	}

	// 竞价历史验证：GET 只读持久化结果；空库需先通过异步任务生成。
	if rec := doJSON(t, e, http.MethodGet, "/api/auction/validation?max_dates=120", "", adminToken); rec.Code != http.StatusNotFound {
		t.Fatalf("未生成时 auction validation = %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, e, http.MethodPost, "/api/auction/validation/refresh?max_dates=120", "", adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("auction validation refresh = %d %s", rec.Code, rec.Body.String())
	}
	var refreshEnv struct {
		Data struct {
			TaskID string `json:"task_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refreshEnv); err != nil || refreshEnv.Data.TaskID == "" {
		t.Fatalf("refresh 响应 = %s (%v)", rec.Body.String(), err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		rec = doJSON(t, e, http.MethodGet, "/api/auction/validation/task/"+refreshEnv.Data.TaskID, "", adminToken)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"status":"done"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("历史验证任务未完成: %d %s", rec.Code, rec.Body.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("auction validation task = %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, e, http.MethodGet, "/api/auction/validation?max_dates=120", "", adminToken)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"small_sample":true`) ||
		!strings.Contains(rec.Body.String(), `"snapshots_total":0`) {
		t.Fatalf("auction validation = %d %s", rec.Code, rec.Body.String())
	}

	// 管理员具备 data:write → 触发补抓。
	const path = "/api/stock/600000/kline?start=20260101&end=20260106"
	if rec := doJSON(t, e, http.MethodGet, path, "", adminToken); rec.Code != http.StatusOK {
		t.Fatalf("admin kline = %d", rec.Code)
	}
	if fake.calls != 1 {
		t.Fatalf("管理员应触发补抓, calls = %d", fake.calls)
	}

	// viewer 不具备 data:write → 不触发补抓。
	if _, err := authSvc.CreateUser(ctx, auth.CreateUserInput{
		Username: "viewer1", Email: "viewer1@example.com", Password: "secret1", Role: "viewer",
	}); err != nil {
		t.Fatal(err)
	}
	viewerToken := login(t, e, "viewer1", "secret1")
	if rec := doJSON(t, e, http.MethodGet, path, "", viewerToken); rec.Code != http.StatusOK {
		t.Fatalf("viewer kline = %d", rec.Code)
	}
	if fake.calls != 1 {
		t.Fatalf("viewer 不应触发补抓, calls = %d", fake.calls)
	}

	// 只读分析页面的读接口统一要求 data:read（viewer 具备），写接口仍要求 data:write。
	for _, path := range []string{
		"/api/review/dates",
		"/api/ff/dates",
		"/api/nt/latest-date",
		"/api/track/summary",
	} {
		if rec := doJSON(t, e, http.MethodGet, path, "", viewerToken); rec.Code != http.StatusOK {
			t.Errorf("viewer GET %s = %d, want 200 (body=%s)", path, rec.Code, rec.Body.String())
		}
	}
	for _, ep := range []struct{ method, path string }{
		{http.MethodPost, "/api/track/refresh"},
		{http.MethodPost, "/api/track/catch-up"},
		{http.MethodDelete, "/api/track/pool/999"},
		{http.MethodPost, "/api/ff/fetch"},
		{http.MethodPost, "/api/nt/sync"},
	} {
		if rec := doJSON(t, e, ep.method, ep.path, "", viewerToken); rec.Code != http.StatusForbidden {
			t.Errorf("viewer %s %s = %d, want 403 (body=%s)", ep.method, ep.path, rec.Code, rec.Body.String())
		}
	}

	// 自选观察/复盘日记：除登录外还必须校验 watchlist:write / diary:write。
	if _, err := authSvc.CreateUser(ctx, auth.CreateUserInput{
		Username: "manager1", Email: "manager1@example.com", Password: "secret2", Role: "admin",
	}); err != nil {
		t.Fatal(err)
	}
	managerToken := login(t, e, "manager1", "secret2")
	allowed := []struct {
		role  string
		token string
	}{
		{"admin", managerToken},
		{"super_admin", adminToken},
	}
	guarded := []struct {
		method, path, body string
	}{
		{http.MethodGet, "/api/watchlist?with_quote=false&with_pct=false", ""},
		{http.MethodPost, "/api/watchlist", `{"code":"600000","name":"浦发银行"}`},
		{http.MethodPost, "/api/watchlist/import", `{}`},
		{http.MethodDelete, "/api/watchlist", `{"ids":[]}`},
		{http.MethodDelete, "/api/watchlist/999", ""},
		{http.MethodPut, "/api/watchlist/999/alerts", `{}`},
		{http.MethodGet, "/api/watchlist/quote?codes=600000", ""},
		{http.MethodGet, "/api/watchlist/groups", ""},
		{http.MethodPost, "/api/watchlist/groups", `{"name":"权限测试"}`},
		{http.MethodPut, "/api/watchlist/groups/999", `{"name":"权限测试2"}`},
		{http.MethodDelete, "/api/watchlist/groups/999", ""},
		{http.MethodPost, "/api/watchlist/groups/999/items", `{"watchlist_id":1}`},
		{http.MethodDelete, "/api/watchlist/groups/999/items/1", ""},
		{http.MethodPost, "/api/diary", `{"date":"2026-01-06","market_note":"权限测试"}`},
		{http.MethodGet, "/api/diary/entry/2026-01-06", ""},
		{http.MethodGet, "/api/diary/list", ""},
		{http.MethodDelete, "/api/diary/entry/2026-01-06", ""},
		{http.MethodGet, "/api/diary/moods", ""},
		{http.MethodGet, "/api/diary/profit-series", ""},
		{http.MethodPost, "/api/diary/auto-fill", `{"date":"2026-01-06"}`},
		{http.MethodGet, "/api/diary/export", ""},
		{http.MethodPost, "/api/diary/import", `{"rows":[]}`},
		{http.MethodDelete, "/api/diary", ""},
	}
	for _, ep := range guarded {
		if rec := doJSON(t, e, ep.method, ep.path, ep.body, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s 未登录 = %d, want 401", ep.method, ep.path, rec.Code)
		}
		if rec := doJSON(t, e, ep.method, ep.path, ep.body, viewerToken); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s viewer = %d, want 403 (body=%s)", ep.method, ep.path, rec.Code, rec.Body.String())
		}
		for _, role := range allowed {
			rec := doJSON(t, e, ep.method, ep.path, ep.body, role.token)
			if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden {
				t.Errorf("%s %s %s = %d, 不应被权限拦截 (body=%s)", ep.method, ep.path, role.role, rec.Code, rec.Body.String())
			}
		}
	}
	// 具备权限的管理员/超级管理员可正常读取。
	for _, role := range allowed {
		for _, ep := range []struct{ method, path string }{
			{http.MethodGet, "/api/watchlist?with_quote=false&with_pct=false"},
			{http.MethodGet, "/api/diary/moods"},
		} {
			if rec := doJSON(t, e, ep.method, ep.path, "", role.token); rec.Code != http.StatusOK {
				t.Errorf("%s %s %s = %d, want 200 (body=%s)", ep.method, ep.path, role.role, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestAppShutdownLifecycle(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FFS_CONFIG", filepath.Join(dir, "missing.toml"))
	t.Setenv("STOCK_DATA_DIR", filepath.Join(dir, "data"))
	t.Setenv("CACHE_ENABLED", "false")
	t.Setenv("SCHEDULER_ENABLED", "false")

	app, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	canceled := make(chan struct{})
	dbErr := make(chan error, 1)
	id, err := app.Tasks.Submit(context.Background(), tasks.SubmitOptions{Kind: "shutdown-test"},
		func(ctx context.Context) (any, error) {
			close(started)
			<-ctx.Done()
			close(canceled)
			// 任务被取消时数据库应仍可用（DB 在任务池关闭之后才关闭）。
			dbErr <- app.DB.QueryRowContext(context.Background(), "SELECT 1").Err()
			return nil, ctx.Err()
		})
	if err != nil {
		t.Fatal(err)
	}
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	shutErr := app.Shutdown(ctx)
	if shutErr == nil {
		t.Fatal("任务未在期限内完成时应返回错误")
	}
	if !errors.Is(shutErr, context.DeadlineExceeded) {
		t.Fatalf("Shutdown = %v, want deadline exceeded", shutErr)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("Shutdown 超时后应取消正在运行的任务")
	}
	if err := <-dbErr; err != nil {
		t.Fatalf("任务被取消时数据库应仍可用: %v", err)
	}

	// 幂等：重复调用返回同一结果。
	if again := app.Shutdown(context.Background()); again != shutErr {
		t.Fatalf("重复 Shutdown 结果不同: %v vs %v", again, shutErr)
	}
	// 关闭后拒绝新任务。
	if _, err := app.Tasks.Submit(context.Background(), tasks.SubmitOptions{},
		func(context.Context) (any, error) { return nil, nil }); !errors.Is(err, tasks.ErrClosed) {
		t.Fatalf("Shutdown 后 Submit = %v, want ErrClosed", err)
	}
	if task, ok := app.Tasks.Get(id); !ok || task.Status != tasks.StatusError {
		t.Fatalf("task = %+v ok=%v", task, ok)
	}
}

// TestJobsRegisteredBeforeStart 验证 wireJobs 在调度器启动前注册了全部 8 个 Cron 任务。
func TestJobsRegisteredBeforeStart(t *testing.T) {
	ctx := context.Background()
	cfg := config.Default()
	cfg.Data.Dir = t.TempDir()
	cfg.Cache.Enabled = false
	cfg.Scheduler.Enabled = true

	dbh, err := openDatabase(ctx, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dbh.DB.Close() }()
	authSvc := auth.NewService(auth.NewSQLRepository(dbh.DB), auth.Config{
		AdminEmail: "admin@admin.com", AdminPassword: "admin123",
	})
	if err := authSvc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	dataStore := store.New(dbh.DB)
	dataStore.SetDialect(dbh.Dialect)
	in := wireInfra(&cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), dbh.DB, dataStore, authSvc)
	w := wireModules(in)
	if in.scheduler == nil {
		t.Fatal("应创建调度器")
	}
	if in.scheduler.Len() != 0 {
		t.Fatalf("启动前不应有任务: %d", in.scheduler.Len())
	}
	wireJobs(in, w)
	if got := in.scheduler.Len(); got != 9 {
		t.Fatalf("Cron 任务数 = %d, want 9", got)
	}
	// 未调用 Start，不需要停止；但确保没有启动 goroutine。
	_ = in.tasks.Shutdown(context.Background())
}
