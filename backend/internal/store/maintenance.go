package store

import "context"

// CheckpointInfo 是 SQLite WAL checkpoint 的结果。
type CheckpointInfo struct {
	Busy         int `json:"busy"`
	Log          int `json:"log"`
	Checkpointed int `json:"checkpointed"`
}

// Checkpoint 执行 SQLite PRAGMA wal_checkpoint(TRUNCATE) 回收 WAL 边车文件。
// 非 SQLite 方言返回 (nil, nil)；有活跃读事务时 busy>0 属正常现象。
func (s *Store) Checkpoint(ctx context.Context) (*CheckpointInfo, error) {
	if s.Dialect().Name() != "sqlite" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var info CheckpointInfo
	if err := rows.Scan(&info.Busy, &info.Log, &info.Checkpointed); err != nil {
		return nil, err
	}
	return &info, rows.Err()
}
