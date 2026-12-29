package bootstrap

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/config"
	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata/klinefill"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	httptransport "github.com/fireinrain/oneday-go/backend/internal/transport/http"
)

// TestWriteRoutePermissionMatrix 对所有会改变服务端状态的写路由做权限矩阵回归：
// 匿名请求必须 401；viewer 必须 403；仅 user:manage 路由对普通 admin 也必须 403。
// 这些请求在权限中间件就会被拦截，不会进入 handler，因此不会触发抓取、建任务或写库副作用。
func TestWriteRoutePermissionMatrix(t *testing.T) {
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
	for _, u := range []auth.CreateUserInput{
		{Username: "viewer1", Email: "viewer1@example.com", Password: "secret1", Role: "viewer"},
		{Username: "manager1", Email: "manager1@example.com", Password: "secret2", Role: "admin"},
	} {
		if _, err := authSvc.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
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

	viewer := login(t, e, "viewer1@example.com", "secret1")
	manager := login(t, e, "manager1@example.com", "secret2")
	openAPIDoc := fetchOpenAPIDoc(t, e)

	writeRoutes := []struct {
		method, path string
		perm         auth.Permission
	}{
		// 用户管理：仅 super_admin（user:manage）。
		{http.MethodPost, "/api/users", auth.PermUserManage},
		{http.MethodPut, "/api/users/1", auth.PermUserManage},
		{http.MethodDelete, "/api/users/1", auth.PermUserManage},
		{http.MethodPut, "/api/users/1/password", auth.PermUserManage},

		// 数据管理。
		{http.MethodPost, "/api/data/fetch", auth.PermDataWrite},
		{http.MethodPost, "/api/data/today", auth.PermDataWrite},
		{http.MethodPost, "/api/data/kline/backfill", auth.PermDataWrite},
		{http.MethodPost, "/api/data/fetch/job/job-1/cancel", auth.PermDataWrite},
		{http.MethodPost, "/api/data/backup", auth.PermUserManage},
		{http.MethodPost, "/api/data/backup/task-1/cancel", auth.PermUserManage},
		{http.MethodPost, "/api/data/purge-beijing", auth.PermUserManage},
		{http.MethodGet, "/api/data/purge-beijing/task-1", auth.PermUserManage},
		{http.MethodPost, "/api/admin/backfill", auth.PermDataWrite},
		{http.MethodPost, "/api/admin/backfill/delete", auth.PermDataWrite},
		{http.MethodPost, "/api/admin/backfill/rebuild-coverage", auth.PermDataWrite},
		{http.MethodPost, "/api/admin/backfill/daily-run", auth.PermDataWrite},
		{http.MethodPost, "/api/admin/backfill/market-amount", auth.PermDataWrite},

		// 行情/复盘写操作。
		{http.MethodPost, "/api/auction/capture", auth.PermDataWrite},
		{http.MethodPost, "/api/auction/validation/refresh", auth.PermDataWrite},
		{http.MethodPost, "/api/hot-rank/capture", auth.PermDataWrite},
		{http.MethodPost, "/api/ff/import", auth.PermDataWrite},
		{http.MethodPost, "/api/ff/fetch", auth.PermDataWrite},
		{http.MethodPost, "/api/cb-volume/backfill", auth.PermWatchlist},
		{http.MethodPost, "/api/nt/reanalyze", auth.PermDataWrite},
		{http.MethodPost, "/api/nt/repair", auth.PermDataWrite},
		{http.MethodPost, "/api/nt/sync-test-data", auth.PermDataWrite},
		{http.MethodPost, "/api/nt/history-trace", auth.PermDataWrite},
		{http.MethodPost, "/api/nt/sync", auth.PermDataWrite},
		{http.MethodPost, "/api/nt/sync-incremental", auth.PermDataWrite},
		{http.MethodPost, "/api/track/pool/1/confirm", auth.PermDataWrite},
		{http.MethodPost, "/api/track/pool/1/exit", auth.PermDataWrite},
		{http.MethodPost, "/api/track/purge", auth.PermDataWrite},
		{http.MethodPost, "/api/track/add", auth.PermDataWrite},
		{http.MethodPost, "/api/track/pool-from/20260106", auth.PermDataWrite},
		{http.MethodPost, "/api/track/refresh", auth.PermDataWrite},
		{http.MethodPost, "/api/track/catch-up", auth.PermDataWrite},
		{http.MethodDelete, "/api/track/pool", auth.PermDataWrite},
		{http.MethodDelete, "/api/track/pool/1", auth.PermDataWrite},

		// 策略、回测与游戏。
		{http.MethodPost, "/api/pick", auth.PermPickRun},
		{http.MethodPost, "/api/pick-perf/run", auth.PermPickRun},
		{http.MethodPost, "/api/backtest", auth.PermPickRun},
		{http.MethodPost, "/api/game/new", auth.PermGamePlay},
		{http.MethodPost, "/api/game/1/action", auth.PermGamePlay},
		{http.MethodDelete, "/api/game/1", auth.PermGamePlay},

		// 组合。
		{http.MethodPost, "/api/portfolio/new", auth.PermPortfolio},
		{http.MethodPut, "/api/portfolio/1", auth.PermPortfolio},
		{http.MethodPost, "/api/portfolio/1/trade", auth.PermPortfolio},
		{http.MethodPost, "/api/portfolio/1/refresh", auth.PermPortfolio},
		{http.MethodDelete, "/api/portfolio/1", auth.PermPortfolio},

		// 自选（含分组、导入、提醒设置、曾涨停/可转债回补）。
		{http.MethodPost, "/api/watchlist", auth.PermWatchlist},
		{http.MethodPost, "/api/watchlist/import", auth.PermWatchlist},
		{http.MethodDelete, "/api/watchlist", auth.PermWatchlist},
		{http.MethodDelete, "/api/watchlist/1", auth.PermWatchlist},
		{http.MethodPut, "/api/watchlist/1/alerts", auth.PermWatchlist},
		{http.MethodPost, "/api/watchlist/groups", auth.PermWatchlist},
		{http.MethodPut, "/api/watchlist/groups/1", auth.PermWatchlist},
		{http.MethodDelete, "/api/watchlist/groups/1", auth.PermWatchlist},
		{http.MethodPost, "/api/watchlist/groups/1/items", auth.PermWatchlist},
		{http.MethodDelete, "/api/watchlist/groups/1/items/1", auth.PermWatchlist},

		// 日记。
		{http.MethodPost, "/api/diary", auth.PermDiary},
		{http.MethodPost, "/api/diary/auto-fill", auth.PermDiary},
		{http.MethodPost, "/api/diary/import", auth.PermDiary},
		{http.MethodDelete, "/api/diary/entry/2026-01-05", auth.PermDiary},
		{http.MethodDelete, "/api/diary", auth.PermDiary},

		// 问财：查询/收藏/订阅/执行均归 pick:run。
		{http.MethodPost, "/api/wencai/query", auth.PermPickRun},
		{http.MethodPost, "/api/wencai/favorites", auth.PermPickRun},
		{http.MethodDelete, "/api/wencai/favorites/1", auth.PermPickRun},
		{http.MethodPost, "/api/wencai/subscriptions", auth.PermPickRun},
		{http.MethodPut, "/api/wencai/subscriptions/1", auth.PermPickRun},
		{http.MethodDelete, "/api/wencai/subscriptions/1", auth.PermPickRun},
		{http.MethodPost, "/api/wencai/subscriptions/1/run", auth.PermPickRun},
	}

	viewerPerms := auth.RolePermissions["viewer"]
	managerPerms := auth.RolePermissions["admin"]
	for _, rt := range writeRoutes {
		rt := rt
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			if got := openAPIPermission(t, openAPIDoc, rt.method, rt.path); got != string(rt.perm) {
				t.Errorf("OpenAPI 权限声明 = %q, 实际要求 %q", got, rt.perm)
			}
			if hasPermission(viewerPerms, rt.perm) {
				t.Fatalf("viewer 不应拥有写路由所需权限 %s", rt.perm)
			}
			if rec := doJSON(t, e, rt.method, rt.path, "", ""); rec.Code != http.StatusUnauthorized {
				t.Fatalf("anonymous = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
			}
			if rec := doJSON(t, e, rt.method, rt.path, "", viewer); rec.Code != http.StatusForbidden {
				t.Fatalf("viewer = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
			}
			superOnly := !hasPermission(managerPerms, rt.perm)
			if superOnly {
				if rec := doJSON(t, e, rt.method, rt.path, "", manager); rec.Code != http.StatusForbidden {
					t.Fatalf("admin on super-only route = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
				}
			} else if rt.perm == auth.PermUserManage {
				t.Fatalf("测试配置错误：admin 缺少 %s 却被标记为 superOnly", rt.perm)
			}
		})
	}
}

func hasPermission(perms map[auth.Permission]bool, want auth.Permission) bool {
	return perms[want]
}

func fetchOpenAPIDoc(t *testing.T, e *echo.Echo) map[string]any {
	t.Helper()
	rec := doJSON(t, e, http.MethodGet, "/api/openapi.json", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("openapi status = %d body=%s", rec.Code, rec.Body.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("解析 openapi.json: %v", err)
	}
	return doc
}

// openAPIPermission 把具体路径（如 /api/users/1）匹配到 OpenAPI 路径模板
// （/api/users/{uid}），返回该 operation 的 x-required-permission。
func openAPIPermission(t *testing.T, doc map[string]any, method, concretePath string) string {
	t.Helper()
	paths, _ := doc["paths"].(map[string]any)
	paramRe := regexp.MustCompile(`\\\{[^}]+\\\}`)
	for pattern, rawItem := range paths {
		quoted := regexp.QuoteMeta(pattern)
		re, err := regexp.Compile("^" + paramRe.ReplaceAllString(quoted, "[^/]+") + "$")
		if err != nil {
			t.Fatalf("编译路径模板 %s: %v", pattern, err)
		}
		if !re.MatchString(concretePath) {
			continue
		}
		item, _ := rawItem.(map[string]any)
		op, _ := item[strings.ToLower(method)].(map[string]any)
		if op == nil {
			continue
		}
		perm, _ := op["x-required-permission"].(string)
		return perm
	}
	t.Fatalf("OpenAPI 中找不到 %s %s", method, concretePath)
	return ""
}
