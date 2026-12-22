package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/timeutil"
)

// FetchMetaKey 返回抓取幂等标记的键：fetch:{kind}:{date}。
// 与旧系统共用数据库时必须保持该格式。
func FetchMetaKey(kind, date string) string {
	return "fetch:" + kind + ":" + date
}

// GetMeta 读取 meta 键；不存在返回 ("", false, nil)。
func (s *Store) GetMeta(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if err != nil {
		if isNotFound(err) {
			return "", false, nil
		}
		return "", false, err
	}
	return v, true, nil
}

// SetMeta 写入或更新 meta 键。
func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO meta(key, value) VALUES(?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// GetFetchMeta 读取某日某类抓取的完成标记。
func (s *Store) GetFetchMeta(ctx context.Context, date, kind string) (string, bool, error) {
	return s.GetMeta(ctx, FetchMetaKey(kind, date))
}

// SetFetchMeta 写入完成标记，值为东八区的 ISO 秒级时间（与旧系统一致）。
func (s *Store) SetFetchMeta(ctx context.Context, date, kind string) error {
	return s.SetMeta(ctx, FetchMetaKey(kind, date),
		s.now().In(timeutil.CN).Format("2006-01-02T15:04:05"))
}

func isNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
