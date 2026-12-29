package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestPurgeBeijingData(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		`CREATE TABLE daily_kline(code TEXT, date TEXT, close REAL, volume REAL)`,
		`CREATE TABLE stock_list(code TEXT, name TEXT, market TEXT)`,
		`CREATE TABLE kline_year_stat(year TEXT, dates INT, codes INT, rows INT, refreshed_at TEXT)`,
		`CREATE TABLE kline_year_code_cnt(year TEXT, code TEXT, cnt INT)`,
		`CREATE TABLE call_auction_snapshot(date TEXT, code TEXT, gap_pct REAL, vol REAL, amount REAL)`,
		`CREATE TABLE call_auction_daily_stat(date TEXT PRIMARY KEY, count INT, avg_gap REAL, gap_up INT, gap_down INT, total_amount REAL, total_vol REAL)`,
		`CREATE TABLE game_session(id INTEGER PRIMARY KEY, code TEXT, name TEXT)`,
		`CREATE TABLE game_step(id INTEGER PRIMARY KEY, session_id INT)`,
		`CREATE TABLE track_pool(id INTEGER PRIMARY KEY, code TEXT, name TEXT)`,
		`CREATE TABLE track_daily(track_id INT, date TEXT)`,
		`CREATE TABLE watchlist(id INTEGER PRIMARY KEY, code TEXT, name TEXT)`,
		`CREATE TABLE watchlist_group(id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE watchlist_group_item(id INTEGER PRIMARY KEY, group_id INT, watchlist_id INT)`,
		`CREATE TABLE wencai_favorite(id INTEGER PRIMARY KEY, question TEXT)`,
		`CREATE TABLE wencai_subscription(id INTEGER PRIMARY KEY, name TEXT, question TEXT)`,
		`CREATE TABLE wencai_subscription_run(id INTEGER PRIMARY KEY, subscription_id INT, question TEXT)`,
		`CREATE TABLE wencai_subscription_pick(id INTEGER PRIMARY KEY, run_id INT, subscription_id INT, code TEXT, name TEXT)`,
		`CREATE TABLE strategy_pick_perf(signal_date TEXT, strategy TEXT, code TEXT, tradeable INT)`,
		`CREATE TABLE pick_perf_snapshot(signal_date TEXT, strategy TEXT, signal_count INT, tradeable_count INT)`,
		`CREATE TABLE sector_fund_flow(date TEXT, code TEXT, name TEXT)`,
		`CREATE TABLE cb_volume_pool(date TEXT, code TEXT, name TEXT, stock_code TEXT, stock_name TEXT)`,
		`CREATE TABLE portfolio_position(id INTEGER PRIMARY KEY, code TEXT, name TEXT)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("create table: %v", err)
		}
	}
	seed := []string{
		`INSERT INTO daily_kline VALUES ('600000','20260105',10,1),('830001','20260105',5,1),('920001','20260105',5,1),(' 830001 ','20260105',5,1),('830001.BJ','20260105',5,1),('000001.BJ','20260105',5,1),('BJ830001','20260105',5,1)`,
		`INSERT INTO stock_list VALUES ('600000','浦发银行','sh'),('830001','北交所样本','bj'),('BJ830001','前缀样本','bj')`,
		`INSERT INTO kline_year_stat VALUES ('2026',1,3,3,'x')`,
		`INSERT INTO kline_year_code_cnt VALUES ('2026','600000',1),('2026','830001',1)`,
		`INSERT INTO call_auction_snapshot VALUES ('20260105','600000',1,100,100),('20260105','830001',2,50,50)`,
		`INSERT INTO call_auction_daily_stat VALUES ('20260105',2,1.5,2,0,150,150)`,
		`INSERT INTO game_session VALUES (1,'600000','正常'),(2,'830001','北交所')`,
		`INSERT INTO game_step VALUES (1,1),(2,2)`,
		`INSERT INTO track_pool VALUES (1,'600000','正常'),(2,'830001','北交所')`,
		`INSERT INTO track_daily VALUES (1,'20260105'),(2,'20260105')`,
		`INSERT INTO watchlist VALUES (1,'600000','正常'),(2,'830001','北交所')`,
		`INSERT INTO watchlist_group VALUES (1,'默认')`,
		`INSERT INTO watchlist_group_item VALUES (1,1,1),(2,1,2)`,
		`INSERT INTO wencai_favorite VALUES (1,'今日涨停'),(2,'北交所今日涨停')`,
		`INSERT INTO wencai_subscription VALUES (1,'正常策略','今日涨停'),(2,'北交所策略','北证50成份股')`,
		`INSERT INTO wencai_subscription_run VALUES (1,1,'今日涨停'),(2,2,'北证50成份股')`,
		`INSERT INTO wencai_subscription_pick VALUES (1,1,1,'600000','正常'),(2,2,2,'600000','正常'),(3,1,1,'830001','北交所')`,
		`INSERT INTO strategy_pick_perf VALUES ('20260105','s','600000',1),('20260105','s','830001',1)`,
		`INSERT INTO pick_perf_snapshot VALUES ('20260105','s',2,2)`,
		`INSERT INTO sector_fund_flow VALUES ('20260105','BK0425','银行'),('20260105','BK9999','北交所概念')`,
		`INSERT INTO cb_volume_pool VALUES ('20260105','110081','转债一','600000','正常正股'),('20260105','110082','转债二','830001','北交所正股')`,
		`INSERT INTO portfolio_position VALUES (1,'600000','正常'),(2,'920001','北交所')`,
	}
	for _, q := range seed {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	st := New(db)
	var stages []string
	lastProgress := -1
	res, err := st.PurgeBeijingDataWithProgress(context.Background(), func(stage string, percent int) {
		stages = append(stages, stage)
		lastProgress = percent
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(stages) == 0 || lastProgress != 100 {
		t.Errorf("progress stages = %v, last = %d, want stages and 100", stages, lastProgress)
	}
	checkCount := func(table string, want int) {
		t.Helper()
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if n != want {
			t.Errorf("%s count = %d, want %d", table, n, want)
		}
	}
	checkCount("daily_kline", 1)
	checkCount("stock_list", 1)
	checkCount("kline_year_code_cnt", 1)
	checkCount("call_auction_snapshot", 1)
	checkCount("call_auction_daily_stat", 1)
	checkCount("game_session", 1)
	checkCount("game_step", 1)
	checkCount("track_pool", 1)
	checkCount("track_daily", 1)
	checkCount("watchlist", 1)
	checkCount("watchlist_group_item", 1)
	checkCount("watchlist_group", 1)
	checkCount("wencai_favorite", 1)
	checkCount("wencai_subscription", 1)
	checkCount("wencai_subscription_run", 1)
	checkCount("wencai_subscription_pick", 1)
	checkCount("strategy_pick_perf", 1)
	checkCount("sector_fund_flow", 1)
	checkCount("cb_volume_pool", 1)
	checkCount("portfolio_position", 1)

	var cnt, tradeable int
	if err := db.QueryRow(`SELECT signal_count, tradeable_count FROM pick_perf_snapshot WHERE signal_date='20260105'`).Scan(&cnt, &tradeable); err != nil {
		t.Fatal(err)
	}
	if cnt != 1 || tradeable != 1 {
		t.Errorf("pick_perf_snapshot = %d/%d, want 1/1", cnt, tradeable)
	}
	var yearRows int
	if err := db.QueryRow(`SELECT rows FROM kline_year_stat WHERE year='2026'`).Scan(&yearRows); err != nil {
		t.Fatal(err)
	}
	if yearRows != 1 {
		t.Errorf("kline_year_stat rows = %d, want 1", yearRows)
	}
	if res.TotalDeleted <= 0 || res.Tables["daily_kline"] != 6 {
		t.Errorf("result = %+v", res)
	}
}

func TestPurgeBeijingDataSkipsKlineRefreshWhenNoResidual(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		`CREATE TABLE daily_kline(code TEXT, date TEXT, close REAL, volume REAL)`,
		`CREATE TABLE kline_year_stat(year TEXT, dates INT, codes INT, rows INT, refreshed_at TEXT)`,
		`CREATE TABLE kline_year_code_cnt(year TEXT, code TEXT, cnt INT)`,
		`INSERT INTO daily_kline VALUES ('600000','20260105',10,1)`,
		`INSERT INTO kline_year_stat VALUES ('2026', 99, 99, 99, 'keep')`,
		`INSERT INTO kline_year_code_cnt VALUES ('2026','600000',1)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("prepare: %v", err)
		}
	}
	res, err := New(db).PurgeBeijingData(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalDeleted != 0 {
		t.Fatalf("total_deleted = %d, want 0", res.TotalDeleted)
	}
	refreshed, _ := res.Refreshed["kline_year_stat"].(map[string]any)
	if refreshed == nil || refreshed["skipped"] != true {
		t.Fatalf("kline_year_stat refresh = %#v, want skipped", res.Refreshed["kline_year_stat"])
	}
	var rows int
	if err := db.QueryRow(`SELECT rows FROM kline_year_stat WHERE year='2026'`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 99 {
		t.Fatalf("kline_year_stat was unexpectedly rebuilt, rows = %d", rows)
	}
}
