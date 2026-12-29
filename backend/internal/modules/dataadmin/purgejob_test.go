package dataadmin

import (
	"context"
	"testing"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/store"
)

func TestPurgeManagerAsync(t *testing.T) {
	_, db := newTestService(t)
	mgr := NewPurgeManager(store.New(db)).SetRootContext(context.Background())
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = mgr.Shutdown(ctx)
	}()

	start := mgr.Start()
	tid, _ := start["task_id"].(string)
	if tid == "" {
		t.Fatalf("start = %#v, want task_id", start)
	}

	deadline := time.Now().Add(5 * time.Second)
	var st PurgeStatus
	for {
		var err error
		st, err = mgr.Get(tid)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if st.Finished {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("purge task did not finish in time: %+v", st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.Status != "done" || st.Progress != 100 || st.Error != nil {
		t.Fatalf("status = %+v, want done/100/no error", st)
	}
	if st.TotalDeleted <= 0 {
		t.Fatalf("total_deleted = %d, want > 0", st.TotalDeleted)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM daily_kline WHERE code='830001'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("daily_kline still has BSE rows: %d", n)
	}
	if _, err := mgr.Get("not-exist"); err != ErrPurgeNotFound {
		t.Fatalf("get unknown err = %v, want ErrPurgeNotFound", err)
	}
}
