package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/auth"
	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/migrations"
)

// 关键数据路径集成测试：auth、wencai、watchlist、diary、portfolio、nationaltm。
//
// SQLite 每次都会运行；PostgreSQL / MySQL 由环境变量触发（与 db-matrix.yml 一致）：
//
//	PG_TEST_DSN='postgres://postgres:pass@127.0.0.1:5432/ffs?sslmode=disable' \
//	MYSQL_TEST_DSN='mysql://root:pass@127.0.0.1:3306/ffs' \
//	go test ./internal/store -run TestCriticalStoresIntegration -v
//
// 测试会清空目标库中的业务表，因此只可指向专用测试库。
func TestCriticalStoresIntegration(t *testing.T) {
	backends := []struct {
		name string
		env  string
	}{
		{name: "sqlite"},
		{name: "postgres", env: "PG_TEST_DSN"},
		{name: "mysql", env: "MYSQL_TEST_DSN"},
	}
	for _, b := range backends {
		b := b
		t.Run(b.name, func(t *testing.T) {
			if b.env != "" && strings.TrimSpace(os.Getenv(b.env)) == "" {
				t.Skipf("设置 %s 运行 %s 关键数据路径集成测试", b.env, b.name)
			}
			db, dialect := openCriticalBackend(t, b.name, b.env)
			for _, tc := range criticalBackendCases() {
				tc := tc
				t.Run(tc.name, func(t *testing.T) {
					cleanCriticalTables(t, db, dialect)
					st := New(db)
					st.SetDialect(dialect)
					st.now = func() time.Time {
						return time.Date(2026, 1, 8, 15, 0, 0, 0, timeutil.CN)
					}
					tc.run(t, st, db, dialect)
				})
			}
		})
	}
}

type criticalCase struct {
	name string
	run  func(t *testing.T, st *Store, db *sql.DB, dialect database.Dialect)
}

func criticalBackendCases() []criticalCase {
	return []criticalCase{
		{name: "auth", run: testCriticalAuthRepository},
		{name: "wencai", run: testCriticalWencaiStore},
		{name: "watchlist", run: testCriticalWatchlistStore},
		{name: "diary", run: testCriticalDiaryStore},
		{name: "portfolio", run: testCriticalPortfolioStore},
		{name: "nationaltm", run: testCriticalNationalTmStore},
		{name: "concurrency", run: testCriticalStoreConcurrencyBoundaries},
	}
}

func openCriticalBackend(t *testing.T, name, env string) (*sql.DB, database.Dialect) {
	t.Helper()
	ctx := context.Background()
	switch name {
	case "sqlite":
		db, err := database.Open(filepath.Join(t.TempDir(), "critical.db"))
		if err != nil {
			t.Fatalf("open sqlite: %v", err)
		}
		if err := database.Migrate(ctx, db, migrations.FS); err != nil {
			_ = db.Close()
			t.Fatalf("migrate sqlite: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db, database.SQLiteDialect()
	case "postgres":
		db, d, err := database.OpenTarget(ctx, os.Getenv(env), 5, 2, 0)
		if err != nil {
			t.Fatalf("open postgres: %v", err)
		}
		if d.Name() != "postgres" {
			_ = db.Close()
			t.Fatalf("dialect = %s, want postgres", d.Name())
		}
		if _, err := db.ExecContext(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
			_ = db.Close()
			t.Fatalf("reset postgres schema: %v", err)
		}
		if err := database.MigrateDialect(ctx, db, migrations.Postgres, d); err != nil {
			_ = db.Close()
			t.Fatalf("migrate postgres: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db, d
	case "mysql":
		db, d, err := database.OpenTarget(ctx, os.Getenv(env), 5, 2, 0)
		if err != nil {
			t.Fatalf("open mysql: %v", err)
		}
		if d.Name() != "mysql" {
			_ = db.Close()
			t.Fatalf("dialect = %s, want mysql", d.Name())
		}
		dropAllMySQLTables(t, db)
		if err := database.MigrateDialect(ctx, db, migrations.MySQL, d); err != nil {
			_ = db.Close()
			t.Fatalf("migrate mysql: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db, d
	default:
		t.Fatalf("unknown backend %q", name)
		return nil, nil
	}
}

func dropAllMySQLTables(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()
	rows, err := db.QueryContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()`)
	if err != nil {
		t.Fatalf("list mysql tables: %v", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatalf("scan mysql table: %v", err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("mysql table rows: %v", err)
	}
	if len(tables) == 0 {
		return
	}
	if _, err := db.ExecContext(ctx, `SET FOREIGN_KEY_CHECKS=0`); err != nil {
		t.Fatalf("disable mysql fk checks: %v", err)
	}
	for _, name := range tables {
		if _, err := db.ExecContext(ctx, "DROP TABLE IF EXISTS `"+strings.ReplaceAll(name, "`", "``")+"`"); err != nil {
			t.Fatalf("drop mysql table %s: %v", name, err)
		}
	}
	if _, err := db.ExecContext(ctx, `SET FOREIGN_KEY_CHECKS=1`); err != nil {
		t.Fatalf("enable mysql fk checks: %v", err)
	}
}

// cleanCriticalTables 保留 schema 与迁移记录，清空全部业务表，确保各子用例互不影响。
func cleanCriticalTables(t *testing.T, db *sql.DB, dialect database.Dialect) {
	t.Helper()
	ctx := context.Background()
	var tables []string
	switch dialect.Name() {
	case "postgres":
		rows, err := db.QueryContext(ctx,
			`SELECT table_name FROM information_schema.tables
			 WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name <> 'schema_migrations'
			 ORDER BY table_name`)
		if err != nil {
			t.Fatalf("list postgres tables: %v", err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				t.Fatalf("scan postgres table: %v", err)
			}
			tables = append(tables, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatalf("postgres table rows: %v", err)
		}
		if len(tables) > 0 {
			quoted := make([]string, len(tables))
			for i, name := range tables {
				quoted[i] = dialect.QuoteIdent(name)
			}
			if _, err := db.ExecContext(ctx,
				`TRUNCATE TABLE `+strings.Join(quoted, ", ")+` RESTART IDENTITY CASCADE`); err != nil {
				t.Fatalf("truncate postgres tables: %v", err)
			}
		}
	case "mysql":
		rows, err := db.QueryContext(ctx,
			`SELECT table_name FROM information_schema.tables
			 WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE' AND table_name <> 'schema_migrations'`)
		if err != nil {
			t.Fatalf("list mysql tables: %v", err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				t.Fatalf("scan mysql table: %v", err)
			}
			tables = append(tables, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatalf("mysql table rows: %v", err)
		}
		if len(tables) > 0 {
			if _, err := db.ExecContext(ctx, `SET FOREIGN_KEY_CHECKS=0`); err != nil {
				t.Fatalf("disable mysql fk checks: %v", err)
			}
			for _, name := range tables {
				if _, err := db.ExecContext(ctx,
					"TRUNCATE TABLE `"+strings.ReplaceAll(name, "`", "``")+"`"); err != nil {
					t.Fatalf("truncate mysql table %s: %v", name, err)
				}
			}
			if _, err := db.ExecContext(ctx, `SET FOREIGN_KEY_CHECKS=1`); err != nil {
				t.Fatalf("enable mysql fk checks: %v", err)
			}
		}
	default:
		rows, err := db.QueryContext(ctx,
			`SELECT name FROM sqlite_master WHERE type='table'
			 AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migrations'`)
		if err != nil {
			t.Fatalf("list sqlite tables: %v", err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				t.Fatalf("scan sqlite table: %v", err)
			}
			tables = append(tables, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatalf("sqlite table rows: %v", err)
		}
		for _, name := range tables {
			if _, err := db.ExecContext(ctx, `DELETE FROM `+dialect.QuoteIdent(name)); err != nil {
				t.Fatalf("delete sqlite table %s: %v", name, err)
			}
		}
	}
}

func mustNoErr(t *testing.T, err error, msg string, args ...any) {
	t.Helper()
	if err != nil {
		t.Fatalf(msg+": %v", append(args, err)...)
	}
}

func testCriticalAuthRepository(t *testing.T, _ *Store, db *sql.DB, dialect database.Dialect) {
	ctx := context.Background()
	repo := auth.NewSQLRepository(db)
	repo.SetDialect(dialect)

	n, err := repo.CountUsers(ctx)
	mustNoErr(t, err, "CountUsers empty")
	if n != 0 {
		t.Fatalf("CountUsers = %d, want 0", n)
	}

	superID, err := repo.CreateUser(ctx, auth.User{
		Username: "root", Email: "root@example.com", PasswordHash: "hash-root",
		Role: "super_admin", Status: "active", DisplayName: "超级管理员",
		IsBuiltin: true, CreatedAt: "2026-01-01T00:00:00", UpdatedAt: "2026-01-01T00:00:00",
	})
	mustNoErr(t, err, "CreateUser super")
	if superID <= 0 {
		t.Fatalf("super id = %d", superID)
	}
	if _, err := repo.CreateUser(ctx, auth.User{
		Username: "root", Email: "other@example.com", PasswordHash: "h",
		Role: "admin", Status: "active", CreatedAt: "t", UpdatedAt: "t",
	}); !errors.Is(err, auth.ErrDuplicateUser) {
		t.Fatalf("duplicate username err = %v, want ErrDuplicateUser", err)
	}
	adminID, err := repo.CreateUser(ctx, auth.User{
		Username: "manager", Email: "manager@example.com", PasswordHash: "hash-admin",
		Role: "admin", Status: "active", DisplayName: "管理员",
		CreatedAt: "2026-01-01T00:00:00", UpdatedAt: "2026-01-01T00:00:00",
	})
	mustNoErr(t, err, "CreateUser admin")
	if _, err := repo.CreateUser(ctx, auth.User{
		Username: "manager2", Email: "manager@example.com", PasswordHash: "h",
		Role: "viewer", Status: "active", CreatedAt: "t", UpdatedAt: "t",
	}); !errors.Is(err, auth.ErrDuplicateUser) {
		t.Fatalf("duplicate email err = %v, want ErrDuplicateUser", err)
	}

	if n, err := repo.CountUsers(ctx); err != nil || n != 2 {
		t.Fatalf("CountUsers = %d, %v", n, err)
	}
	users, err := repo.ListUsers(ctx)
	mustNoErr(t, err, "ListUsers")
	if len(users) != 2 || users[0].ID != superID || users[1].ID != adminID || !users[0].IsBuiltin {
		t.Fatalf("ListUsers = %+v", users)
	}
	for _, account := range []string{"root", "root@example.com"} {
		u, err := repo.FindUserByAccount(ctx, account)
		mustNoErr(t, err, "FindUserByAccount %s", account)
		if u == nil || u.ID != superID {
			t.Fatalf("FindUserByAccount(%s) = %+v", account, u)
		}
	}
	if _, err := repo.FindUserByAccount(ctx, "missing"); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("missing user err = %v", err)
	}
	u, err := repo.GetUser(ctx, adminID)
	mustNoErr(t, err, "GetUser admin")
	if u.Username != "manager" || u.Role != "admin" || u.DisplayName != "管理员" {
		t.Fatalf("GetUser admin = %+v", u)
	}

	email, display := "boss@example.com", "新管理员"
	mustNoErr(t, repo.UpdateUser(ctx, adminID, auth.UserChanges{
		Email: &email, DisplayName: &display,
	}, "2026-01-02T00:00:00"), "UpdateUser")
	u, err = repo.GetUser(ctx, adminID)
	mustNoErr(t, err, "GetUser updated")
	if u.Email != email || u.DisplayName != display || u.UpdatedAt != "2026-01-02T00:00:00" {
		t.Fatalf("updated admin = %+v", u)
	}
	taken := "root@example.com"
	if err := repo.UpdateUser(ctx, adminID, auth.UserChanges{Email: &taken}, "2026-01-02T00:00:01"); !errors.Is(err, auth.ErrDuplicateUser) {
		t.Fatalf("UpdateUser duplicate email err = %v, want ErrDuplicateUser", err)
	}
	mustNoErr(t, repo.SetPassword(ctx, adminID, "hash-new", "2026-01-02T00:00:02"), "SetPassword")
	mustNoErr(t, repo.TouchLogin(ctx, adminID, "2026-01-03T09:00:00"), "TouchLogin")
	u, err = repo.GetUser(ctx, adminID)
	mustNoErr(t, err, "GetUser after password/login")
	if u.PasswordHash != "hash-new" || u.LastLoginAt != "2026-01-03T09:00:00" {
		t.Fatalf("after password/login = %+v", u)
	}
	if count, err := repo.CountActiveSuperAdmins(ctx); err != nil || count != 1 {
		t.Fatalf("CountActiveSuperAdmins = %d, %v", count, err)
	}

	mustNoErr(t, repo.CreateSession(ctx, auth.Session{
		TokenHash: "active-token", UserID: adminID, ExpiresAt: "2026-01-10T00:00:00", CreatedAt: "2026-01-03T09:00:00",
	}), "CreateSession active")
	mustNoErr(t, repo.CreateSession(ctx, auth.Session{
		TokenHash: "expired-token", UserID: adminID, ExpiresAt: "2026-01-04T00:00:00", CreatedAt: "2026-01-03T09:00:00",
	}), "CreateSession expired")
	mustNoErr(t, repo.CreateSession(ctx, auth.Session{
		TokenHash: "other-token", UserID: superID, ExpiresAt: "2026-01-10T00:00:00", CreatedAt: "2026-01-03T09:00:00",
	}), "CreateSession super")
	sess, err := repo.GetSession(ctx, "active-token")
	mustNoErr(t, err, "GetSession active")
	if sess == nil || sess.UserID != adminID || sess.CreatedAt != "2026-01-03T09:00:00" {
		t.Fatalf("GetSession active = %+v", sess)
	}
	if sess, err := repo.GetSession(ctx, "missing"); err != nil || sess != nil {
		t.Fatalf("GetSession missing = %+v, %v", sess, err)
	}
	mustNoErr(t, repo.PurgeExpiredSessions(ctx, "2026-01-05T00:00:00"), "PurgeExpiredSessions")
	if sess, err := repo.GetSession(ctx, "expired-token"); err != nil || sess != nil {
		t.Fatalf("expired session still present: %+v, %v", sess, err)
	}
	if sess, err := repo.GetSession(ctx, "active-token"); err != nil || sess == nil {
		t.Fatalf("active session missing: %+v, %v", sess, err)
	}
	mustNoErr(t, repo.DeleteSession(ctx, "active-token"), "DeleteSession")
	mustNoErr(t, repo.DeleteUserSessions(ctx, superID), "DeleteUserSessions")
	if sess, err := repo.GetSession(ctx, "other-token"); err != nil || sess != nil {
		t.Fatalf("other-token still present: %+v, %v", sess, err)
	}
	mustNoErr(t, repo.DeleteUser(ctx, adminID), "DeleteUser")
	if _, err := repo.GetUser(ctx, adminID); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("deleted user err = %v", err)
	}
}

func testCriticalWencaiStore(t *testing.T, st *Store, db *sql.DB, _ database.Dialect) {
	ctx := context.Background()

	fav1, err := st.AddWencaiFavorite(ctx, "今日涨停", "stock", "hash-a", "复盘")
	mustNoErr(t, err, "AddWencaiFavorite")
	if fav1.ID <= 0 || fav1.Question != "今日涨停" || fav1.Note != "复盘" || fav1.CreatedAt == "" {
		t.Fatalf("fav1 = %+v", fav1)
	}
	again, err := st.AddWencaiFavorite(ctx, "改过的问句", "stock", "hash-a", "新备注")
	mustNoErr(t, err, "AddWencaiFavorite duplicate")
	if again.ID != fav1.ID || again.Question != "今日涨停" || again.Note != "复盘" {
		t.Fatalf("duplicate favorite = %+v, want original %+v", again, fav1)
	}
	fav2, err := st.AddWencaiFavorite(ctx, "主力净流入", "stock", "hash-b", "")
	mustNoErr(t, err, "AddWencaiFavorite second")
	got, err := st.GetWencaiFavoriteByHash(ctx, "hash-a")
	mustNoErr(t, err, "GetWencaiFavoriteByHash")
	if got == nil || got.ID != fav1.ID {
		t.Fatalf("GetWencaiFavoriteByHash = %+v", got)
	}
	favs, err := st.ListWencaiFavorites(ctx)
	mustNoErr(t, err, "ListWencaiFavorites")
	if len(favs) != 2 || favs[0].ID != fav2.ID || favs[1].ID != fav1.ID {
		t.Fatalf("favs = %+v", favs)
	}
	deleted, err := st.DeleteWencaiFavorite(ctx, fav2.ID)
	mustNoErr(t, err, "DeleteWencaiFavorite")
	if !deleted {
		t.Fatal("DeleteWencaiFavorite = false, want true")
	}
	if deleted, err := st.DeleteWencaiFavorite(ctx, fav2.ID); err != nil || deleted {
		t.Fatalf("DeleteWencaiFavorite again = %v, %v", deleted, err)
	}

	sub1, err := st.CreateWencaiSubscription(ctx, WencaiSubscription{
		Name: "涨停策略", Question: "今日涨停", QueryType: "stock", QuestionHash: "sub-a", Enabled: true,
	})
	mustNoErr(t, err, "CreateWencaiSubscription")
	if sub1.ID <= 0 || sub1.CreatedAt == "" || sub1.UpdatedAt == "" {
		t.Fatalf("sub1 = %+v", sub1)
	}
	sub2, err := st.CreateWencaiSubscription(ctx, WencaiSubscription{
		Name: "停用策略", Question: "主力净流入", QueryType: "stock", QuestionHash: "sub-b", Enabled: false,
	})
	mustNoErr(t, err, "CreateWencaiSubscription second")
	subs, err := st.ListWencaiSubscriptions(ctx)
	mustNoErr(t, err, "ListWencaiSubscriptions")
	if len(subs) != 2 || subs[0].ID != sub2.ID || subs[1].ID != sub1.ID || subs[1].Enabled != true || subs[0].Enabled != false {
		t.Fatalf("subs = %+v", subs)
	}
	enabled, err := st.ListEnabledWencaiSubscriptions(ctx)
	mustNoErr(t, err, "ListEnabledWencaiSubscriptions")
	if len(enabled) != 1 || enabled[0].ID != sub1.ID {
		t.Fatalf("enabled subs = %+v", enabled)
	}
	byID, err := st.GetWencaiSubscription(ctx, sub1.ID)
	if err != nil || byID == nil || byID.QuestionHash != "sub-a" {
		t.Fatalf("GetWencaiSubscription = %+v, %v", byID, err)
	}
	byHash, err := st.GetWencaiSubscriptionByHash(ctx, "sub-a")
	if err != nil || byHash == nil || byHash.ID != sub1.ID {
		t.Fatalf("GetWencaiSubscriptionByHash = %+v, %v", byHash, err)
	}
	if missing, err := st.GetWencaiSubscription(ctx, 999999); err != nil || missing != nil {
		t.Fatalf("missing subscription = %+v, %v", missing, err)
	}
	ok, err := st.UpdateWencaiSubscription(ctx, sub1.ID, "涨停策略v2", "今日涨停", "stock", "sub-a2", false, true, "")
	mustNoErr(t, err, "UpdateWencaiSubscription")
	if !ok {
		t.Fatal("UpdateWencaiSubscription = false")
	}
	updated, err := st.GetWencaiSubscription(ctx, sub1.ID)
	if err != nil || updated == nil || updated.Name != "涨停策略v2" || updated.QuestionHash != "sub-a2" || updated.Enabled {
		t.Fatalf("updated subscription = %+v, %v", updated, err)
	}
	ok, err = st.UpdateWencaiSubscription(ctx, 999999, "x", "x", "stock", "x", true, false, "")
	if err != nil || ok {
		t.Fatalf("UpdateWencaiSubscription missing = %v, %v", ok, err)
	}

	price, chg := 12.34, 5.6
	runID, err := st.SaveWencaiSubscriptionRun(ctx, WencaiSubscriptionRun{
		SubscriptionID: sub1.ID, TradeDate: "20260106", Question: "今日涨停", QueryType: "stock",
		Status: "success", RowCount: 1, PickedCount: 1, Attempts: 1, Message: "ok",
		StartedAt: "20260106T15:01:00", FinishedAt: "20260106T15:01:05",
	}, []WencaiSubscriptionPick{{
		Code: "600000", Name: "浦发银行", PickPrice: &price, ChangePct: &chg, ExtraJSON: `{"rank":1}`,
	}})
	mustNoErr(t, err, "SaveWencaiSubscriptionRun")
	if runID <= 0 {
		t.Fatalf("run id = %d", runID)
	}
	subAfter, err := st.GetWencaiSubscription(ctx, sub1.ID)
	mustNoErr(t, err, "GetWencaiSubscription after run")
	if subAfter == nil || subAfter.LastRunDate != "20260106" || subAfter.LastStatus != "success" ||
		subAfter.LastMessage != "ok" || subAfter.LastRowCount != 1 {
		t.Fatalf("subscription after run = %+v", subAfter)
	}
	run, err := st.GetWencaiSubscriptionRunByDate(ctx, sub1.ID, "20260106")
	mustNoErr(t, err, "GetWencaiSubscriptionRunByDate")
	if run == nil || run.ID != runID || run.RowCount != 1 || run.StartedAt != "20260106T15:01:00" {
		t.Fatalf("run by date = %+v", run)
	}
	byRunID, err := st.GetWencaiSubscriptionRun(ctx, sub1.ID, runID)
	if err != nil || byRunID == nil || byRunID.ID != runID {
		t.Fatalf("GetWencaiSubscriptionRun = %+v, %v", byRunID, err)
	}
	picks, err := st.ListWencaiSubscriptionPicks(ctx, runID)
	mustNoErr(t, err, "ListWencaiSubscriptionPicks")
	if len(picks) != 1 || picks[0].Code != "600000" || picks[0].PickPrice == nil || *picks[0].PickPrice != price ||
		picks[0].ChangePct == nil || *picks[0].ChangePct != chg || picks[0].ExtraJSON != `{"rank":1}` {
		t.Fatalf("picks = %+v", picks)
	}

	// 同一订阅同一天重跑：覆盖同一条运行记录与选股快照。
	runID2, err := st.SaveWencaiSubscriptionRun(ctx, WencaiSubscriptionRun{
		SubscriptionID: sub1.ID, TradeDate: "20260106", Question: "今日涨停", QueryType: "stock",
		Status: "success", RowCount: 2, PickedCount: 2, Attempts: 2, Message: "retry", FinishedAt: "20260106T15:02:00",
	}, []WencaiSubscriptionPick{{Code: "000001", Name: "平安银行"}, {Code: "600000", Name: "浦发银行"}})
	mustNoErr(t, err, "SaveWencaiSubscriptionRun rerun")
	if runID2 != runID {
		t.Fatalf("rerun id = %d, want %d", runID2, runID)
	}
	picks, err = st.ListWencaiSubscriptionPicks(ctx, runID)
	mustNoErr(t, err, "ListWencaiSubscriptionPicks after rerun")
	if len(picks) != 2 || picks[0].Code != "000001" || picks[1].Code != "600000" {
		t.Fatalf("picks after rerun = %+v", picks)
	}
	secondRunID, err := st.SaveWencaiSubscriptionRun(ctx, WencaiSubscriptionRun{
		SubscriptionID: sub1.ID, TradeDate: "20260105", Question: "今日涨停", QueryType: "stock",
		Status: "error", RowCount: 0, PickedCount: 0, Attempts: 1, Message: "upstream",
	}, nil)
	mustNoErr(t, err, "SaveWencaiSubscriptionRun second day")
	runs, err := st.ListWencaiSubscriptionRuns(ctx, sub1.ID, 10)
	mustNoErr(t, err, "ListWencaiSubscriptionRuns")
	if len(runs) != 2 || runs[0].TradeDate != "20260106" || runs[1].ID != secondRunID {
		t.Fatalf("runs = %+v", runs)
	}
	allPicks, err := st.ListWencaiSubscriptionPicksForRuns(ctx, []int64{runID, secondRunID})
	mustNoErr(t, err, "ListWencaiSubscriptionPicksForRuns")
	if len(allPicks) != 2 || allPicks[0].RunID != runID || allPicks[1].RunID != runID {
		t.Fatalf("all picks = %+v", allPicks)
	}
	if empty, err := st.ListWencaiSubscriptionPicksForRuns(ctx, nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty run ids = %+v, %v", empty, err)
	}

	deletedSub, err := st.DeleteWencaiSubscription(ctx, sub1.ID)
	mustNoErr(t, err, "DeleteWencaiSubscription")
	if !deletedSub {
		t.Fatal("DeleteWencaiSubscription = false")
	}
	if run, err := st.GetWencaiSubscriptionRunByDate(ctx, sub1.ID, "20260106"); err != nil || run != nil {
		t.Fatalf("run after cascade delete = %+v, %v", run, err)
	}
	if picks, err := st.ListWencaiSubscriptionPicks(ctx, runID); err != nil || len(picks) != 0 {
		t.Fatalf("picks after cascade delete = %+v, %v", picks, err)
	}

	_, err = db.ExecContext(ctx, `INSERT INTO trade_calendar(cal_date, is_open) VALUES ('20260106',1), ('20260107',0)`)
	mustNoErr(t, err, "seed calendar")
	day, err := st.LatestOpenDayOnOrBefore(ctx, "20260107")
	if err != nil || day != "20260106" {
		t.Fatalf("LatestOpenDayOnOrBefore = %q, %v", day, err)
	}
	if _, err := st.LatestOpenDayOnOrBefore(ctx, "20260101"); err == nil {
		t.Fatal("LatestOpenDayOnOrBefore uncovered date should error")
	}
}

func testCriticalWatchlistStore(t *testing.T, st *Store, db *sql.DB, _ database.Dialect) {
	ctx := context.Background()

	addPrice := 10.5
	wid, err := st.AddWatchlist(ctx, "600000", "浦发银行", "stock", &addPrice)
	mustNoErr(t, err, "AddWatchlist")
	if wid <= 0 {
		t.Fatalf("watchlist id = %d", wid)
	}
	if again, err := st.AddWatchlist(ctx, "600000", "重复", "stock", nil); err != nil || again != wid {
		t.Fatalf("duplicate AddWatchlist = %d, %v, want %d", again, err, wid)
	}
	if _, err := st.AddWatchlist(ctx, "830799", "北交所", "stock", nil); err == nil {
		t.Fatal("北交所代码应被拒绝")
	}
	wid2, err := st.AddWatchlist(ctx, "000001", "平安银行", "stock", nil)
	mustNoErr(t, err, "AddWatchlist second")
	list, err := st.ListWatchlist(ctx)
	mustNoErr(t, err, "ListWatchlist")
	if len(list) != 2 || asInt64(list[0]["id"]) != wid || asInt64(list[1]["id"]) != wid2 {
		t.Fatalf("watchlist = %+v", list)
	}
	if list[0]["code"] != "600000" || list[0]["name"] != "浦发银行" {
		t.Fatalf("watchlist first = %+v", list[0])
	}
	if got := dbvalFloat(list[0]["add_price"]); got != addPrice {
		t.Fatalf("add_price = %v, want %v", got, addPrice)
	}

	up, down, price, priceDown, ma := 5.5, -3.2, 12.0, 9.5, 20
	dir := "up"
	mustNoErr(t, st.SetWatchlistAlerts(ctx, wid, WatchlistAlerts{
		PctUp: &up, PctDown: &down, Price: &price, PriceDown: &priceDown, MA: &ma, MADir: &dir,
	}), "SetWatchlistAlerts")
	list, err = st.ListWatchlist(ctx)
	mustNoErr(t, err, "ListWatchlist after alerts")
	if got := dbvalFloat(list[0]["alert_pct_up"]); got != up {
		t.Fatalf("alert_pct_up = %v, want %v", got, up)
	}
	if list[0]["alert_ma_dir"] != "up" {
		t.Fatalf("alert_ma_dir = %v", list[0]["alert_ma_dir"])
	}

	gid, err := st.CreateWatchlistGroup(ctx, "核心观察")
	mustNoErr(t, err, "CreateWatchlistGroup")
	if _, err := st.CreateWatchlistGroup(ctx, "  "); err == nil {
		t.Fatal("空分组名应报错")
	}
	newName := "核心自选"
	sortOrder := 7
	ok, err := st.UpdateWatchlistGroup(ctx, gid, &newName, &sortOrder)
	mustNoErr(t, err, "UpdateWatchlistGroup")
	if !ok {
		t.Fatal("UpdateWatchlistGroup = false")
	}
	if ok, err := st.UpdateWatchlistGroup(ctx, gid, nil, nil); err != nil || ok {
		t.Fatalf("UpdateWatchlistGroup no fields = %v, %v", ok, err)
	}
	add1, err := st.AddToWatchlistGroup(ctx, gid, wid)
	mustNoErr(t, err, "AddToWatchlistGroup")
	if !add1 {
		t.Fatal("AddToWatchlistGroup = false")
	}
	if again, err := st.AddToWatchlistGroup(ctx, gid, wid); err != nil || !again {
		t.Fatalf("duplicate AddToWatchlistGroup = %v, %v", again, err)
	}
	if _, err := st.AddToWatchlistGroup(ctx, gid, wid2); err != nil {
		t.Fatal(err)
	}
	groups, err := st.ListWatchlistGroups(ctx)
	mustNoErr(t, err, "ListWatchlistGroups")
	if len(groups) != 1 || groups[0]["name"] != newName || asInt64(groups[0]["sort_order"]) != int64(sortOrder) {
		t.Fatalf("groups = %+v", groups)
	}
	items, _ := groups[0]["items"].([]map[string]any)
	if len(items) != 2 || items[0]["code"] != "600000" || items[1]["code"] != "000001" {
		t.Fatalf("group items = %+v", groups[0]["items"])
	}

	// 批量导入：非法与北交所进入 invalid，不阻断整批；已有代码复用。
	res, err := st.ImportWatchlist(ctx,
		[]ImportGroup{{Name: "导入组", Stocks: []ImportStock{{Code: "600000", Name: "浦发银行"}, {Code: "830799", Name: "北交所"}}}},
		[]ImportStock{{Code: "000002", Name: "万科A"}, {Code: "bad", Name: "非法"}}, nil, map[string]*float64{"000002": &addPrice})
	mustNoErr(t, err, "ImportWatchlist")
	if res.Imported != 1 || res.GroupsCreated != 1 || len(res.Invalid) != 2 || res.Skipped != 2 {
		t.Fatalf("import result = %+v", res)
	}
	list, err = st.ListWatchlist(ctx)
	mustNoErr(t, err, "ListWatchlist after import")
	if len(list) != 3 {
		t.Fatalf("watchlist after import = %d, want 3", len(list))
	}

	// 均线与区间涨幅：真实日线 + 空复权事件表。
	for i, closePx := range []float64{10, 11, 12, 13, 14} {
		_, err := db.ExecContext(ctx,
			`INSERT INTO daily_kline(code, date, close) VALUES (?, ?, ?)`,
			"000001", fmt.Sprintf("2026010%d", i+1), closePx)
		mustNoErr(t, err, "seed daily_kline")
	}
	closes, err := st.RecentCloses(ctx, "000001", 3)
	mustNoErr(t, err, "RecentCloses")
	if len(closes) != 3 || closes[0] != 12 || closes[1] != 13 || closes[2] != 14 {
		t.Fatalf("RecentCloses = %v", closes)
	}
	maMap, pctMap, err := st.KlineRecentMAPct(ctx, "000001", []int{3}, []int{2})
	mustNoErr(t, err, "KlineRecentMAPct")
	if maMap["ma3"] != float64(13) {
		t.Fatalf("ma3 = %v, want 13", maMap["ma3"])
	}
	if pctMap["pct_2"] != float64(16.67) {
		t.Fatalf("pct_2 = %v, want 16.67", pctMap["pct_2"])
	}

	removedGroup, err := st.DeleteWatchlistGroup(ctx, gid)
	mustNoErr(t, err, "DeleteWatchlistGroup")
	if !removedGroup {
		t.Fatal("DeleteWatchlistGroup = false")
	}
	n, err := st.RemoveWatchlistMany(ctx, []int64{wid, wid2, wid, 0, -1})
	mustNoErr(t, err, "RemoveWatchlistMany")
	if n != 2 {
		t.Fatalf("RemoveWatchlistMany = %d, want 2", n)
	}
	ok, err = st.RemoveWatchlist(ctx, wid)
	mustNoErr(t, err, "RemoveWatchlist missing")
	if ok {
		t.Fatal("RemoveWatchlist missing = true")
	}
}

func testCriticalDiaryStore(t *testing.T, st *Store, _ *sql.DB, _ database.Dialect) {
	ctx := context.Background()

	id1, err := st.SaveDiary(ctx, map[string]any{
		"date": "2026-01-05", "mood": "warm", "rating": 4, "market_note": "指数修复",
		"trade_note": "低吸", "reflect": "控制仓位", "plan": "观察", "tags": "复盘,计划",
		"profit_pct": 1.25, "unknown_col": "ignored",
	})
	mustNoErr(t, err, "SaveDiary insert")
	if id1 <= 0 {
		t.Fatalf("diary id = %d", id1)
	}
	id1Again, err := st.SaveDiary(ctx, map[string]any{
		"date": "2026-01-05", "mood": "climax", "rating": 5, "market_note": "更新", "plan": "减仓",
		"tags": "复盘,计划", "profit_pct": 2.5,
	})
	mustNoErr(t, err, "SaveDiary update")
	if id1Again != id1 {
		t.Fatalf("SaveDiary update id = %d, want %d", id1Again, id1)
	}
	id2, err := st.SaveDiary(ctx, map[string]any{
		"date": "2026-01-06", "mood": "calm", "rating": 3, "market_note": "震荡",
		"tags": "复盘", "profit_pct": -0.5,
	})
	mustNoErr(t, err, "SaveDiary second")

	d, err := st.GetDiary(ctx, "2026-01-05")
	mustNoErr(t, err, "GetDiary")
	if d == nil || d["mood"] != "climax" || asInt64(d["rating"]) != 5 || d["market_note"] != "更新" ||
		dbvalFloat(d["profit_pct"]) != 2.5 {
		t.Fatalf("GetDiary = %+v", d)
	}
	if missing, err := st.GetDiary(ctx, "2026-01-01"); err != nil || missing != nil {
		t.Fatalf("missing diary = %+v, %v", missing, err)
	}
	if _, err := st.SaveDiary(ctx, map[string]any{"mood": "calm"}); err == nil {
		t.Fatal("SaveDiary missing date should error")
	}

	all, err := st.ListDiaries(ctx, DiaryFilter{}, 10, 0)
	mustNoErr(t, err, "ListDiaries all")
	if len(all) != 2 || all[0]["date"] != "2026-01-06" || all[1]["date"] != "2026-01-05" {
		t.Fatalf("diaries = %+v", all)
	}
	filtered, err := st.ListDiaries(ctx, DiaryFilter{Start: "2026-01-05", End: "2026-01-05", Mood: "climax", Tag: "计划"}, 10, 0)
	mustNoErr(t, err, "ListDiaries filtered")
	if len(filtered) != 1 || filtered[0]["date"] != "2026-01-05" {
		t.Fatalf("filtered diaries = %+v", filtered)
	}
	if n, err := st.CountDiaries(ctx, DiaryFilter{Tag: "复盘"}); err != nil || n != 2 {
		t.Fatalf("CountDiaries all tag = %d, %v", n, err)
	}
	if n, err := st.CountDiaries(ctx, DiaryFilter{Mood: "climax"}); err != nil || n != 1 {
		t.Fatalf("CountDiaries mood = %d, %v", n, err)
	}
	series, err := st.ProfitSeries(ctx)
	mustNoErr(t, err, "ProfitSeries")
	if len(series) != 2 || series[0]["date"] != "2026-01-05" || dbvalFloat(series[0]["profit_pct"]) != 2.5 {
		t.Fatalf("profit series = %+v", series)
	}
	exported, err := st.ExportAllDiaries(ctx)
	mustNoErr(t, err, "ExportAllDiaries")
	if len(exported) != 2 {
		t.Fatalf("exported diaries = %d", len(exported))
	}
	imported, err := st.ImportDiaries(ctx, []map[string]any{
		{"no_date": "skipped"},
		{"date": "2026-01-05", "market_note": "导入覆盖", "mood": "ebb"},
		{"date": "2026-01-07", "market_note": "导入新增", "mood": "calm"},
	})
	mustNoErr(t, err, "ImportDiaries")
	if imported != 2 {
		t.Fatalf("ImportDiaries = %d, want 2", imported)
	}
	d, _ = st.GetDiary(ctx, "2026-01-05")
	if d["market_note"] != "导入覆盖" || d["mood"] != "ebb" {
		t.Fatalf("imported update = %+v", d)
	}
	deleted, err := st.DeleteDiary(ctx, "2026-01-06")
	mustNoErr(t, err, "DeleteDiary")
	if !deleted {
		t.Fatal("DeleteDiary = false")
	}
	if deleted, err := st.DeleteDiary(ctx, "2026-01-06"); err != nil || deleted {
		t.Fatalf("DeleteDiary again = %v, %v", deleted, err)
	}
	cleared, err := st.ClearDiaries(ctx)
	mustNoErr(t, err, "ClearDiaries")
	if cleared != 2 {
		t.Fatalf("ClearDiaries = %d, want 2", cleared)
	}
	_ = id2
}

func testCriticalPortfolioStore(t *testing.T, st *Store, db *sql.DB, _ database.Dialect) {
	ctx := context.Background()

	pid, err := st.CreatePortfolio(ctx, "主组合", 100000)
	mustNoErr(t, err, "CreatePortfolio")
	if pid <= 0 {
		t.Fatalf("portfolio id = %d", pid)
	}
	p, err := st.GetPortfolio(ctx, pid)
	mustNoErr(t, err, "GetPortfolio")
	if p == nil || p["name"] != "主组合" || dbvalFloat(p["capital"]) != 100000 ||
		dbvalFloat(p["cash"]) != 100000 || p["status"] != "active" {
		t.Fatalf("GetPortfolio = %+v", p)
	}
	if missing, err := st.GetPortfolio(ctx, 999999); err != nil || missing != nil {
		t.Fatalf("missing portfolio = %+v, %v", missing, err)
	}
	if list, err := st.ListPortfolios(ctx, 10, 0); err != nil || len(list) != 1 {
		t.Fatalf("ListPortfolios = %d, %v", len(list), err)
	}
	if n, err := st.CountPortfolios(ctx); err != nil || n != 1 {
		t.Fatalf("CountPortfolios = %d, %v", n, err)
	}
	mustNoErr(t, st.UpdatePortfolio(ctx, pid, map[string]any{
		"name": "主组合v2", "cash": 88000.0, "realized": 125.5, "status": "active", "ignored": "x",
	}), "UpdatePortfolio")
	p, err = st.GetPortfolio(ctx, pid)
	mustNoErr(t, err, "GetPortfolio updated")
	if p["name"] != "主组合v2" || dbvalFloat(p["cash"]) != 88000 || dbvalFloat(p["realized"]) != 125.5 {
		t.Fatalf("updated portfolio = %+v", p)
	}
	mustNoErr(t, st.UpdatePortfolio(ctx, pid, map[string]any{"ignored": "x"}), "UpdatePortfolio no allowed fields")

	mustNoErr(t, st.UpsertPortfolioPosition(ctx, pid, "600000", "浦发银行", "stock", 1000, 10, "20260102"), "UpsertPortfolioPosition")
	// 再次 upsert 同一持仓应更新而非新增。
	mustNoErr(t, st.UpsertPortfolioPosition(ctx, pid, "600000", "浦发银行", "stock", 1200, 10.25, "20260102"), "UpsertPortfolioPosition update")
	mustNoErr(t, st.UpsertPortfolioPosition(ctx, pid, "000001", "平安银行", "stock", 500, 11, "20260103"), "UpsertPortfolioPosition second")
	positions, err := st.PortfolioPositions(ctx, pid)
	mustNoErr(t, err, "PortfolioPositions")
	if len(positions) != 2 || positions[0]["code"] != "600000" || asInt64(positions[0]["shares"]) != 1200 ||
		dbvalFloat(positions[0]["avg_cost"]) != 10.25 {
		t.Fatalf("positions = %+v", positions)
	}

	lastPrice, lastDate := 12.5, "20260106"
	mustNoErr(t, st.SetPortfolioPositionPrice(ctx, pid, "600000", &lastPrice, &lastDate), "SetPortfolioPositionPrice")
	price2, date2 := 11.8, "20260106"
	mustNoErr(t, st.SetPortfolioPositionPrices(ctx, []PortfolioPositionPrice{
		{PortfolioID: pid, Code: "000001", Price: &price2, Date: &date2},
		{PortfolioID: pid, Code: "600000", Price: &lastPrice, Date: &lastDate},
	}), "SetPortfolioPositionPrices")
	positions, err = st.PortfolioPositions(ctx, pid)
	mustNoErr(t, err, "PortfolioPositions priced")
	if dbvalFloat(positions[0]["last_price"]) != lastPrice || positions[0]["last_date"] != lastDate ||
		dbvalFloat(positions[1]["last_price"]) != price2 {
		t.Fatalf("priced positions = %+v", positions)
	}

	pnl := 250.0
	mustNoErr(t, st.AddPortfolioTrade(ctx, pid, PortfolioTrade{
		Code: "600000", Name: "浦发银行", Side: "sell", Date: "20260106", Price: 12.5, Shares: 200,
		Amount: 2500, Fee: 1.25, PnL: &pnl,
	}), "AddPortfolioTrade")
	trades, err := st.PortfolioTrades(ctx, pid)
	mustNoErr(t, err, "PortfolioTrades")
	if len(trades) != 1 || trades[0]["side"] != "sell" || asInt64(trades[0]["shares"]) != 200 ||
		dbvalFloat(trades[0]["pnl"]) != pnl {
		t.Fatalf("trades = %+v", trades)
	}

	mustNoErr(t, st.SavePortfolioNAV(ctx, pid, "20260105", 1.0, 88000, 13000), "SavePortfolioNAV")
	mustNoErr(t, st.SavePortfolioNAV(ctx, pid, "20260105", 1.01, 88000, 13100), "SavePortfolioNAV upsert")
	mustNoErr(t, st.SavePortfolioNAV(ctx, pid, "20260106", 1.02, 88000, 13300), "SavePortfolioNAV second")
	navs, err := st.PortfolioNAV(ctx, pid)
	mustNoErr(t, err, "PortfolioNAV")
	if len(navs) != 2 || navs[0]["date"] != "20260105" || dbvalFloat(navs[0]["nav"]) != 1.01 ||
		dbvalFloat(navs[0]["position_value"]) != 13100 {
		t.Fatalf("navs = %+v", navs)
	}

	// 公司行动幂等入账：第二次返回 false，不重复更新或写账本。
	act := PortfolioCorporateAction{
		PortfolioID: pid, Code: "600000", Name: "浦发银行", ExDate: "20260107",
		Fenhong: 0.5, SharesBefore: 1200, CashDelta: 600, DividendCash: 600,
		AvgCostBefore: 10.25, AvgCostAfter: 9.75, Status: "applied", Note: "分红",
		PositionChanged: true, NewShares: 1200, NewAvgCost: 9.75,
		PortfolioChanged: true, NewCash: 88600, NewRealized: 125.5,
	}
	applied, err := st.ApplyPortfolioCorporateAction(ctx, act)
	mustNoErr(t, err, "ApplyPortfolioCorporateAction")
	if !applied {
		t.Fatal("first ApplyPortfolioCorporateAction = false")
	}
	applied, err = st.ApplyPortfolioCorporateAction(ctx, act)
	mustNoErr(t, err, "ApplyPortfolioCorporateAction duplicate")
	if applied {
		t.Fatal("duplicate ApplyPortfolioCorporateAction = true")
	}
	positions, _ = st.PortfolioPositions(ctx, pid)
	if dbvalFloat(positions[0]["avg_cost"]) != 9.75 {
		t.Fatalf("position after corporate action = %+v", positions[0])
	}
	p, _ = st.GetPortfolio(ctx, pid)
	if dbvalFloat(p["cash"]) != 88600 {
		t.Fatalf("portfolio cash after corporate action = %+v", p)
	}
	actions, err := st.PortfolioCorporateActions(ctx, pid)
	mustNoErr(t, err, "PortfolioCorporateActions")
	if len(actions) != 1 || actions[0]["code"] != "600000" || dbvalFloat(actions[0]["dividend_cash"]) != 600 {
		t.Fatalf("corporate actions = %+v", actions)
	}
	if income, err := st.PortfolioDividendIncome(ctx, pid); err != nil || income != 600 {
		t.Fatalf("PortfolioDividendIncome = %v, %v", income, err)
	}

	_, err = db.ExecContext(ctx, `INSERT INTO daily_kline(code, date, close, volume) VALUES
		('600000','20260105',10.0,100), ('600000','20260106',12.5,200)`)
	mustNoErr(t, err, "seed kline")
	_, err = db.ExecContext(ctx, `INSERT INTO stock_list(code, name) VALUES ('600000','浦发银行'), ('000001','平安银行'), ('830799','北交所')`)
	mustNoErr(t, err, "seed stock_list")
	if k, err := st.LatestKline(ctx, "600000"); err != nil || k == nil || k["date"] != "20260106" {
		t.Fatalf("LatestKline = %+v, %v", k, err)
	}
	if k, err := st.KlineOn(ctx, "600000", "20260105"); err != nil || k == nil || dbvalFloat(k["close"]) != 10 {
		t.Fatalf("KlineOn = %+v, %v", k, err)
	}
	if k, err := st.LatestKline(ctx, "830799"); err != nil || k != nil {
		t.Fatalf("LatestKline excluded = %+v, %v", k, err)
	}
	if name, err := st.StockName(ctx, "600000"); err != nil || name != "浦发银行" {
		t.Fatalf("StockName = %q, %v", name, err)
	}
	if name, err := st.StockName(ctx, "999999"); err != nil || name != "" {
		t.Fatalf("StockName missing = %q, %v", name, err)
	}
	if name, err := st.StockName(ctx, "830799"); err != nil || name != "" {
		t.Fatalf("StockName excluded = %q, %v", name, err)
	}
	found, err := st.SearchStockList(ctx, "浦发", 10)
	mustNoErr(t, err, "SearchStockList by name")
	if len(found) != 1 || found[0]["code"] != "600000" {
		t.Fatalf("SearchStockList = %+v", found)
	}
	found, err = st.SearchStockList(ctx, "0000", 10)
	mustNoErr(t, err, "SearchStockList by code")
	if len(found) != 1 || found[0]["code"] != "000001" {
		t.Fatalf("SearchStockList code = %+v", found)
	}

	mustNoErr(t, st.RemovePortfolioPosition(ctx, pid, "000001"), "RemovePortfolioPosition")
	removed, err := st.DeletePortfolio(ctx, pid)
	mustNoErr(t, err, "DeletePortfolio")
	if removed != 1 {
		t.Fatalf("DeletePortfolio = %d, want 1", removed)
	}
	for _, table := range []string{"portfolio_position", "portfolio_trade", "portfolio_nav", "portfolio_corporate_action"} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE portfolio_id = ?`, pid).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if n != 0 {
			t.Fatalf("%s rows after delete = %d", table, n)
		}
	}
}

func testCriticalNationalTmStore(t *testing.T, st *Store, _ *sql.DB, _ database.Dialect) {
	ctx := context.Background()

	mustNoErr(t, st.UpsertNTStockBasic(ctx, "600000", "浦发银行"), "UpsertNTStockBasic")
	mustNoErr(t, st.UpsertNTStockBasic(ctx, "830799", "北交所"), "UpsertNTStockBasic excluded")
	mustNoErr(t, st.UpsertNTStockBasics(ctx, []map[string]any{
		{"ts_code": "600000", "name": "浦发银行新"},
		{"ts_code": "000001", "name": "平安银行"},
		{"ts_code": "830799", "name": "北交所"},
	}), "UpsertNTStockBasics")

	inserted, err := st.UpsertNTMarketData(ctx, []map[string]any{
		{"ts_code": "600000", "trade_date": "20260105", "open": 10.0, "close": 10.5, "high": 10.8, "low": 9.9, "volume": 100.0, "amount": 1000.0},
		{"ts_code": "600000", "trade_date": "20260106", "open": 10.5, "close": 11.0, "high": 11.2, "low": 10.4, "volume": 200.0, "amount": 2200.0},
		{"ts_code": "000001", "trade_date": "20260106", "open": 12.0, "close": 12.5, "high": 12.8, "low": 11.9, "volume": 300.0, "amount": 3750.0},
		{"ts_code": "830799", "trade_date": "20260106", "open": 5.0, "close": 5.5, "high": 5.6, "low": 4.9, "volume": 10.0, "amount": 55.0},
	})
	mustNoErr(t, err, "UpsertNTMarketData")
	if inserted != 3 {
		t.Fatalf("UpsertNTMarketData = %d, want 3", inserted)
	}
	// 冲突更新：同 (ts_code, trade_date) 覆盖收盘价。
	_, err = st.UpsertNTMarketData(ctx, []map[string]any{
		{"ts_code": "600000", "trade_date": "20260106", "open": 10.5, "close": 11.2, "high": 11.4, "low": 10.4, "volume": 250.0, "amount": 2800.0},
	})
	mustNoErr(t, err, "UpsertNTMarketData update")

	inserted, err = st.UpsertNTShareholders(ctx, []map[string]any{
		{"ts_code": "600000", "ann_date": "20260131", "end_date": "20251231", "report_type": "TOP10", "holder_name": "中央汇金资产管理有限责任公司", "hold_amount": 100.0, "hold_ratio": 5.0, "chg_amount": 10.0, "rank": 1},
		{"ts_code": "600000", "ann_date": "20260131", "end_date": "20250630", "report_type": "TOP10", "holder_name": "中央汇金资产管理有限责任公司", "hold_amount": 90.0, "hold_ratio": 4.5, "chg_amount": 0.0, "rank": 2},
		{"ts_code": "000001", "ann_date": "20260131", "end_date": "20251231", "report_type": "TOP10", "holder_name": "中国证券金融股份有限公司", "hold_amount": 50.0, "hold_ratio": 2.0, "chg_amount": -5.0, "rank": 3},
		{"ts_code": "830799", "ann_date": "20260131", "end_date": "20251231", "report_type": "TOP10", "holder_name": "中央汇金", "hold_amount": 10.0, "hold_ratio": 1.0, "chg_amount": 0.0, "rank": 1},
	})
	mustNoErr(t, err, "UpsertNTShareholders")
	if inserted != 3 {
		t.Fatalf("UpsertNTShareholders = %d, want 3", inserted)
	}
	_, err = st.UpsertNTFundamentals(ctx, []map[string]any{
		{"ts_code": "600000", "curr_price": 11.2, "total_mv": 1000.0, "pe_ttm": 6.5, "pb": 0.8, "update_date": "20260106"},
		{"ts_code": "000001", "curr_price": 12.5, "total_mv": 2000.0, "pe_ttm": 7.0, "pb": 0.9, "update_date": "20260106"},
	})
	mustNoErr(t, err, "UpsertNTFundamentals")

	mustNoErr(t, st.ReplaceNTPositions(ctx, []map[string]any{
		{"ts_code": "600000", "holder_name": "中央汇金资产管理有限责任公司", "period_end": "20251231", "hold_amount": 100.0, "est_cost": 9.0, "est_cost_opt": 8.8, "est_cost_con": 9.2, "cost_source": "历史成本", "confidence": "high", "curr_price": 11.2, "profit_rate": 0.2444, "profit_rate_opt": 0.2727, "profit_rate_con": 0.2174, "status": "持有", "first_buy_date": "20250101", "is_latest": 1, "update_time": "2026-01-06T16:00:00"},
		{"ts_code": "600000", "holder_name": "中央汇金资产管理有限责任公司", "period_end": "20250630", "hold_amount": 90.0, "est_cost": 8.5, "cost_source": "历史成本", "confidence": "high", "curr_price": 11.2, "profit_rate": 0.3176, "status": "持有", "is_latest": 0, "update_time": "2026-01-05T16:00:00"},
		{"ts_code": "000001", "holder_name": "中国证券金融股份有限公司", "period_end": "20251231", "hold_amount": 50.0, "est_cost": 10.0, "cost_source": "近期估算", "confidence": "low", "curr_price": 12.5, "profit_rate": 0.25, "status": "增持", "first_buy_date": "20250601", "is_latest": 1, "update_time": "2026-01-06T16:00:00"},
		{"ts_code": "830799", "holder_name": "中央汇金", "period_end": "20251231", "hold_amount": 10.0, "est_cost": 5.0, "cost_source": "历史成本", "confidence": "high", "curr_price": 5.5, "profit_rate": 0.10, "status": "持有", "is_latest": 1, "update_time": "2026-01-06T16:00:00"},
	}), "ReplaceNTPositions")

	mustNoErr(t, st.UpsertNTHistoryCost(ctx, "600000", "中央汇金资产管理有限责任公司", NTHistoryCostRecord{
		HistCost: 9.0, TotalInvest: 9000.0, TotalShares: 1000.0, FirstBuy: "20250101",
		BasisDate: "20251231", CalcDate: "2026-01-06T16:00:00", CalcVersion: 2,
	}), "UpsertNTHistoryCost")

	// 读路径：概览/筛选/排序/分页/详情/排行榜。
	if n, err := st.NTLatestPositionCount(ctx); err != nil || n != 2 {
		t.Fatalf("NTLatestPositionCount = %d, %v", n, err)
	}
	if n, err := st.NTCountByHolderPatterns(ctx, []string{"*汇金*"}); err != nil || n != 1 {
		t.Fatalf("NTCountByHolderPatterns = %d, %v", n, err)
	}
	if statuses, err := st.NTStatuses(ctx); err != nil || len(statuses) != 2 || statuses[0] != "增持" || statuses[1] != "持有" {
		t.Fatalf("NTStatuses = %+v, %v", statuses, err)
	}
	conf, err := st.NTConfidenceCounts(ctx)
	mustNoErr(t, err, "NTConfidenceCounts")
	if conf["high"] != 1 || conf["low"] != 1 {
		t.Fatalf("NTConfidenceCounts = %+v", conf)
	}
	if v, err := st.NTLatestUpdate(ctx); err != nil || v != "2026-01-06T16:00:00" {
		t.Fatalf("NTLatestUpdate = %q, %v", v, err)
	}

	rank, err := st.NTHolderRank(ctx, 10, "total_profit")
	mustNoErr(t, err, "NTHolderRank")
	if len(rank) != 2 || rank[0]["holder_name"] != "中央汇金资产管理有限责任公司" ||
		dbvalFloat(rank[0]["total_profit"]) <= 0 {
		t.Fatalf("NTHolderRank = %+v", rank)
	}
	agg, err := st.NTOverviewAggregate(ctx, "中央汇金资产管理有限责任公司", nil, nil, nil)
	mustNoErr(t, err, "NTOverviewAggregate holder")
	if agg.TotalHoldings != 1 || agg.ProfitCount != 1 || agg.TotalPosition.Float64 != 11200000 {
		t.Fatalf("overview holder = %+v", agg)
	}
	agg, err = st.NTOverviewAggregate(ctx, "", []string{"*汇金*", "*证券金融*"}, []string{"持有"}, []string{"high"})
	mustNoErr(t, err, "NTOverviewAggregate patterns")
	if agg.TotalHoldings != 1 || agg.TotalCost.Float64 != 9000000 {
		t.Fatalf("overview patterns = %+v", agg)
	}

	items, total, err := st.NTPositions(ctx, NTPositionFilter{
		GroupPatterns: []string{"*汇金*", "*证券金融*"}, Status: []string{"持有", "增持"},
		Page: 1, PageSize: 10, SortBy: "profit_rate", SortDir: "asc",
	})
	mustNoErr(t, err, "NTPositions")
	if total != 2 || len(items) != 2 || items[0]["ts_code"] != "600000" || items[1]["ts_code"] != "000001" {
		t.Fatalf("NTPositions = total %d items %+v", total, items)
	}
	if _, ok := items[0]["hold_weight"]; !ok {
		t.Fatalf("hold_weight missing: %+v", items[0])
	}
	items, total, err = st.NTPositions(ctx, NTPositionFilter{
		Search: "浦发", Page: 2, PageSize: 1, SortBy: "hold_amount", SortDir: "asc",
	})
	mustNoErr(t, err, "NTPositions search page")
	if total != 1 || len(items) != 0 {
		t.Fatalf("NTPositions page2 = total %d items %+v", total, items)
	}
	portfolioRows, err := st.NTHolderPortfolioRows(ctx, "中央汇金资产管理有限责任公司", []string{"持有"}, []string{"high"})
	mustNoErr(t, err, "NTHolderPortfolioRows")
	if len(portfolioRows) != 1 || portfolioRows[0]["ts_code"] != "600000" ||
		dbvalFloat(portfolioRows[0]["position_val"]) != 11200000 {
		t.Fatalf("NTHolderPortfolioRows = %+v", portfolioRows)
	}
	detail, err := st.NTStockDetail(ctx, "600000", "20260101")
	mustNoErr(t, err, "NTStockDetail")
	pos, _ := detail["positions"].([]map[string]any)
	klines, _ := detail["klines"].([]map[string]any)
	costs, _ := detail["history_costs"].([]map[string]any)
	fund, _ := detail["fundamentals"].(map[string]any)
	if len(pos) != 1 || len(klines) != 2 || len(costs) != 1 || fund["pe_ttm"] == nil {
		t.Fatalf("NTStockDetail = positions %d klines %d costs %d fund %+v", len(pos), len(klines), len(costs), fund)
	}
	if excluded, err := st.NTStockDetail(ctx, "830799", "20260101"); err != nil {
		t.Fatal(err)
	} else if len(excluded["positions"].([]map[string]any)) != 0 {
		t.Fatalf("excluded detail = %+v", excluded)
	}
	history, err := st.NTPositionHistory(ctx, "600000", "中央汇金资产管理有限责任公司")
	mustNoErr(t, err, "NTPositionHistory")
	if len(history) != 2 || history[0]["period_end"] != "20250630" {
		t.Fatalf("NTPositionHistory = %+v", history)
	}
	histCosts, err := st.NTHistoryCosts(ctx, "600000")
	mustNoErr(t, err, "NTHistoryCosts")
	if len(histCosts) != 1 || dbvalFloat(histCosts[0]["hist_cost"]) != 9 {
		t.Fatalf("NTHistoryCosts = %+v", histCosts)
	}
	cost, buy, err := st.NTHistoryCostOf(ctx, "600000", "中央汇金资产管理有限责任公司")
	mustNoErr(t, err, "NTHistoryCostOf")
	if cost != 9 || buy == nil || *buy != "20250101" {
		t.Fatalf("NTHistoryCostOf = %v, %v, %v", cost, buy, err)
	}
	first, err := st.NTFirstObsDate(ctx, "600000", "中央汇金资产管理有限责任公司")
	if err != nil || first == nil || *first != "20250630" {
		t.Fatalf("NTFirstObsDate = %v, %v", first, err)
	}

	totalNT, withHistory, needFix, err := st.NTRepairStatus(ctx)
	mustNoErr(t, err, "NTRepairStatus")
	if totalNT != 2 || withHistory != 1 || needFix != 1 {
		t.Fatalf("NTRepairStatus = %d/%d/%d, want 2/1/1", totalNT, withHistory, needFix)
	}
	latestEnd, latestAnn, err := st.NTShareholderReportDates(ctx)
	mustNoErr(t, err, "NTShareholderReportDates")
	if latestEnd != "20251231" || latestAnn != "20260131" {
		t.Fatalf("report dates = %q, %q", latestEnd, latestAnn)
	}
	holders, err := st.NTShareholderStocks(ctx, "end_date", "20251231", 10)
	mustNoErr(t, err, "NTShareholderStocks end_date")
	if len(holders) != 2 {
		t.Fatalf("shareholder stocks = %+v", holders)
	}
	if _, err := st.NTShareholderStocks(ctx, "bad", "20251231", 10); err == nil {
		t.Fatal("NTShareholderStocks invalid column should error")
	}
	prices, err := st.NTLatestPrices(ctx)
	mustNoErr(t, err, "NTLatestPrices")
	if len(prices) != 2 || prices["600000"] != 11.2 || prices["000001"] != 12.5 {
		t.Fatalf("NTLatestPrices = %+v", prices)
	}
	dates, err := st.NTLatestDates(ctx)
	mustNoErr(t, err, "NTLatestDates")
	if len(dates) != 2 || dates["600000"] != "20260106" {
		t.Fatalf("NTLatestDates = %+v", dates)
	}
	rangeRows, err := st.NTMarketRowsRange(ctx, "600000", "20260105", "20260105")
	mustNoErr(t, err, "NTMarketRowsRange")
	if len(rangeRows) != 1 || rangeRows[0]["trade_date"] != "20260105" {
		t.Fatalf("NTMarketRowsRange = %+v", rangeRows)
	}
	allRows, err := st.NTMarketRows(ctx, "600000")
	mustNoErr(t, err, "NTMarketRows")
	if len(allRows) != 2 {
		t.Fatalf("NTMarketRows = %+v", allRows)
	}
	amount, volume, err := st.NTVWAP(ctx, "600000", "20260105", "20260106")
	mustNoErr(t, err, "NTVWAP")
	if !amount.Valid || amount.Float64 != 3800 || !volume.Valid || volume.Float64 != 350 {
		t.Fatalf("NTVWAP = %+v, %+v", amount, volume)
	}
	latestPx, err := st.NTLatestPrice(ctx, "600000")
	if err != nil || latestPx != 11.2 {
		t.Fatalf("NTLatestPrice = %v, %v", latestPx, err)
	}
	costRows, err := st.NTHistoryCostRows(ctx)
	mustNoErr(t, err, "NTHistoryCostRows")
	if len(costRows) != 1 {
		t.Fatalf("NTHistoryCostRows = %+v", costRows)
	}
	namedHolders, err := st.NTShareholdersWithName(ctx)
	mustNoErr(t, err, "NTShareholdersWithName")
	if len(namedHolders) != 3 {
		t.Fatalf("NTShareholdersWithName = %+v", namedHolders)
	}
	for _, h := range namedHolders {
		if h["ts_code"] == "830799" {
			t.Fatalf("NTShareholdersWithName leaked excluded code: %+v", namedHolders)
		}
	}
	codes, err := st.NTTargetCodesFromShareholders(ctx)
	mustNoErr(t, err, "NTTargetCodesFromShareholders")
	if len(codes) != 2 || codes[0] != "000001" || codes[1] != "600000" {
		t.Fatalf("NTTargetCodesFromShareholders = %+v", codes)
	}

	// 写路径：单条与批量成本更新、考古目标筛选。
	latestPos, err := st.NTLatestPositions(ctx)
	mustNoErr(t, err, "NTLatestPositions")
	if len(latestPos) != 2 {
		t.Fatalf("NTLatestPositions = %d", len(latestPos))
	}
	po, pc := 0.30, 0.20
	mustNoErr(t, st.UpdateNTPositionCosts(ctx, asInt64(latestPos[0]["id"]), 8.9, 9.1, &po, &pc), "UpdateNTPositionCosts")
	mustNoErr(t, st.UpdateNTPositionCostsBatch(ctx, []NTPositionCostUpdate{
		{ID: asInt64(latestPos[0]["id"]), OptCost: 8.7, ConCost: 9.3, ProfitOpt: &po, ProfitCon: &pc},
		{ID: asInt64(latestPos[1]["id"]), OptCost: 9.8, ConCost: 10.2, ProfitOpt: &po, ProfitCon: &pc},
	}), "UpdateNTPositionCostsBatch")
	items, _, err = st.NTPositions(ctx, NTPositionFilter{Search: "600000"})
	mustNoErr(t, err, "NTPositions after cost update")
	if dbvalFloat(items[0]["est_cost_opt"]) != 8.7 || dbvalFloat(items[0]["est_cost_con"]) != 9.3 {
		t.Fatalf("cost update = %+v", items[0])
	}

	fullTargets, err := st.NTHistoryTraceTargets(ctx, "full")
	mustNoErr(t, err, "NTHistoryTraceTargets full")
	if len(fullTargets) != 2 {
		t.Fatalf("full trace targets = %+v", fullTargets)
	}
	needTargets, err := st.NTHistoryTraceTargets(ctx, "missing")
	mustNoErr(t, err, "NTHistoryTraceTargets missing")
	if len(needTargets) != 1 || needTargets[0]["ts_code"] != "000001" {
		t.Fatalf("missing trace targets = %+v", needTargets)
	}

	// 排除北交所写入与读取均不生效。
	if err := st.UpsertNTHistoryCost(ctx, "830799", "中央汇金", NTHistoryCostRecord{HistCost: 1}); err != nil {
		t.Fatal(err)
	}
	costRows, _ = st.NTHistoryCostRows(ctx)
	if len(costRows) != 1 {
		t.Fatalf("excluded history cost leaked: %+v", costRows)
	}
	if n, _ := st.NTLatestPositionCount(ctx); n != 2 {
		t.Fatalf("excluded position leaked: %d", n)
	}
}

// testCriticalStoreConcurrencyBoundaries 覆盖并发写入边界：
// 唯一键幂等、同日日记 upsert 不产生重复行、公司行动幂等入账只生效一次、成交记录不丢失。
func testCriticalStoreConcurrencyBoundaries(t *testing.T, st *Store, _ *sql.DB, _ database.Dialect) {
	ctx := context.Background()
	const workers = 8

	// 1) 同一问财收藏并发写入：只保留一行，所有调用拿到同一 ID。
	favIDs := make([]int64, workers)
	favErrs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			f, err := st.AddWencaiFavorite(ctx, "并发收藏", "stock", "concurrent-hash", "")
			favErrs[i] = err
			if err == nil {
				favIDs[i] = f.ID
			}
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		mustNoErr(t, favErrs[i], "concurrent AddWencaiFavorite[%d]", i)
		if favIDs[i] == 0 || favIDs[i] != favIDs[0] {
			t.Fatalf("concurrent favorite ids = %v", favIDs)
		}
	}
	favs, err := st.ListWencaiFavorites(ctx)
	mustNoErr(t, err, "ListWencaiFavorites after concurrent add")
	if len(favs) != 1 {
		t.Fatalf("concurrent favorites rows = %d, want 1", len(favs))
	}

	// 2) 同一日期日记并发保存：只保留一行，不丢写、不重复。
	diaryErrs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := st.SaveDiary(ctx, map[string]any{
				"date": "2026-01-08", "mood": "calm", "market_note": fmt.Sprintf("worker-%d", i),
			})
			diaryErrs[i] = err
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		mustNoErr(t, diaryErrs[i], "concurrent SaveDiary[%d]", i)
	}
	if n, err := st.CountDiaries(ctx, DiaryFilter{}); err != nil || n != 1 {
		t.Fatalf("concurrent diary rows = %d, %v, want 1", n, err)
	}
	d, err := st.GetDiary(ctx, "2026-01-08")
	mustNoErr(t, err, "GetDiary concurrent")
	if d == nil || !strings.HasPrefix(fmt.Sprint(d["market_note"]), "worker-") {
		t.Fatalf("concurrent diary = %+v", d)
	}

	// 3) 同一公司行动并发入账：恰好一个调用返回 applied=true，其余幂等跳过。
	pid, err := st.CreatePortfolio(ctx, "并发组合", 100000)
	mustNoErr(t, err, "CreatePortfolio")
	mustNoErr(t, st.UpsertPortfolioPosition(ctx, pid, "600000", "浦发银行", "stock", 1000, 10, "20260102"), "UpsertPortfolioPosition")
	act := PortfolioCorporateAction{
		PortfolioID: pid, Code: "600000", Name: "浦发银行", ExDate: "20260108",
		Fenhong: 0.5, SharesBefore: 1000, CashDelta: 500, DividendCash: 500,
		AvgCostBefore: 10, AvgCostAfter: 9.5, Status: "applied",
		PositionChanged: true, NewShares: 1000, NewAvgCost: 9.5,
		PortfolioChanged: true, NewCash: 100500, NewRealized: 0,
	}
	appliedCount := 0
	var appliedMu sync.Mutex
	actionErrs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			applied, err := st.ApplyPortfolioCorporateAction(ctx, act)
			actionErrs[i] = err
			if err == nil && applied {
				appliedMu.Lock()
				appliedCount++
				appliedMu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		mustNoErr(t, actionErrs[i], "concurrent ApplyPortfolioCorporateAction[%d]", i)
	}
	if appliedCount != 1 {
		t.Fatalf("concurrent corporate action applied = %d, want 1", appliedCount)
	}
	actions, err := st.PortfolioCorporateActions(ctx, pid)
	mustNoErr(t, err, "PortfolioCorporateActions concurrent")
	if len(actions) != 1 {
		t.Fatalf("corporate action rows = %d, want 1", len(actions))
	}
	p, err := st.GetPortfolio(ctx, pid)
	mustNoErr(t, err, "GetPortfolio concurrent")
	if dbvalFloat(p["cash"]) != 100500 {
		t.Fatalf("portfolio cash after concurrent action = %v, want 100500", p["cash"])
	}

	// 4) 并发追加成交：所有记录都落库，不因并发丢失。
	tradeErrs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tradeErrs[i] = st.AddPortfolioTrade(ctx, pid, PortfolioTrade{
				Code: "600000", Name: "浦发银行", Side: "buy", Date: "20260108",
				Price: 10, Shares: 1, Amount: 10, Fee: 0,
			})
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		mustNoErr(t, tradeErrs[i], "concurrent AddPortfolioTrade[%d]", i)
	}
	trades, err := st.PortfolioTrades(ctx, pid)
	mustNoErr(t, err, "PortfolioTrades concurrent")
	if len(trades) != workers {
		t.Fatalf("concurrent trades = %d, want %d", len(trades), workers)
	}
}
