package dataadmin

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/fireinrain/fight-for-stock/backend/internal/platform/database"
)

// TestMySQLBackupIntegration 需要真实 MySQL；默认跳过。
//
//	运行：MYSQL_TEST_DSN='mysql://root:pass@127.0.0.1:3306/ffs' \
//	      go test ./internal/modules/dataadmin -run TestMySQLBackupIntegration -v
func TestMySQLBackupIntegration(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("设置 MYSQL_TEST_DSN 运行 MySQL 备份集成测试")
	}
	ctx := context.Background()
	db, dialect, err := database.OpenTarget(ctx, dsn, 5, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// 自备数据：中文、反斜杠、单引号（不依赖库里的既有行）。
	const sel = `code IN ('T900001', 'T900002')`
	if _, err := db.ExecContext(ctx, "DELETE FROM watchlist WHERE "+sel); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO watchlist(id, code, name) VALUES
		 (900001, 'T900001', '浦发银行'),
		 (900002, 'T900002', '中文\\反斜杠''引号')`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = db.ExecContext(ctx, "DELETE FROM watchlist WHERE "+sel) }()

	mgr := NewBackupManager(db, "")
	mgr.dir = t.TempDir()
	mgr.SetDialect(dialect)

	id := startAndWait(t, mgr)
	path, _, err := mgr.Download(id)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Release(id)

	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	var dataFile *zip.File
	for _, f := range zr.File {
		if f.Name == "data.sql" {
			dataFile = f
		}
	}
	if dataFile == nil {
		t.Fatal("zip 中缺少 data.sql")
	}
	rc, err := dataFile.Open()
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rc)
	rc.Close()
	text := string(body)

	// 中文、反斜杠双写、单引号双写，以及反引号标识符。
	for _, want := range []string{"浦发银行", `中文\\反斜杠''引号`, "`watchlist`"} {
		if !strings.Contains(text, want) {
			t.Fatalf("data.sql 缺少 %q\n%s", want, truncateText(text, 400))
		}
	}
}

func truncateText(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
