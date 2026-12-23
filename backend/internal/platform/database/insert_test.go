package database

import (
	"context"
	"testing"
)

func TestInsertReturningIDSQLite(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE t(id INTEGER PRIMARY KEY AUTOINCREMENT, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id1, err := InsertReturningID(ctx, db, SQLiteDialect(), `INSERT INTO t(v) VALUES(?)`, "a")
	if err != nil || id1 != 1 {
		t.Fatalf("id1 = %d, %v", id1, err)
	}
	id2, err := InsertReturningID(ctx, db, SQLiteDialect(), `INSERT INTO t(v) VALUES(?)`, "b")
	if err != nil || id2 != 2 {
		t.Fatalf("id2 = %d, %v", id2, err)
	}
}
