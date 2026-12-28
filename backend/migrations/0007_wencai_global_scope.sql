-- 007: 问财收藏与策略订阅改为全局共享（系统定位为个人使用，不按用户隔离）
-- 目的：移除 wencai_favorite / wencai_subscription 的 user_id，并改为按 question_hash 全局唯一。
-- 若历史多账号数据存在同一问句的重复记录：保留 id 最小的一条；被合并掉的重复订阅，其运行记录与入选快照明细一并删除。
DELETE FROM wencai_subscription_pick
WHERE subscription_id IN (
    SELECT s.id FROM wencai_subscription s
    WHERE EXISTS (
        SELECT 1 FROM wencai_subscription k
        WHERE k.question_hash = s.question_hash AND k.id < s.id
    )
);
DELETE FROM wencai_subscription_run
WHERE subscription_id IN (
    SELECT s.id FROM wencai_subscription s
    WHERE EXISTS (
        SELECT 1 FROM wencai_subscription k
        WHERE k.question_hash = s.question_hash AND k.id < s.id
    )
);
DELETE FROM wencai_subscription
WHERE EXISTS (
    SELECT 1 FROM wencai_subscription k
    WHERE k.question_hash = wencai_subscription.question_hash
      AND k.id < wencai_subscription.id
);
DELETE FROM wencai_favorite
WHERE EXISTS (
    SELECT 1 FROM wencai_favorite k
    WHERE k.question_hash = wencai_favorite.question_hash
      AND k.id < wencai_favorite.id
);

DROP INDEX IF EXISTS idx_wencai_favorite_user;
CREATE TABLE wencai_favorite_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    question TEXT NOT NULL,
    query_type VARCHAR(16) NOT NULL DEFAULT 'stock',
    question_hash VARCHAR(64) NOT NULL,
    note VARCHAR(200),
    created_at VARCHAR(64) NOT NULL,
    CONSTRAINT uq_wencai_favorite UNIQUE (question_hash)
);
INSERT INTO wencai_favorite_new (id, question, query_type, question_hash, note, created_at)
SELECT id, question, query_type, question_hash, note, created_at FROM wencai_favorite;
DROP TABLE wencai_favorite;
ALTER TABLE wencai_favorite_new RENAME TO wencai_favorite;

DROP INDEX IF EXISTS idx_wencai_subscription_enabled;
CREATE TABLE wencai_subscription_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name VARCHAR(120) NOT NULL DEFAULT '',
    question TEXT NOT NULL,
    query_type VARCHAR(16) NOT NULL DEFAULT 'stock',
    question_hash VARCHAR(64) NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    last_run_date VARCHAR(16),
    last_status VARCHAR(24),
    last_message TEXT,
    last_row_count INTEGER NOT NULL DEFAULT 0,
    created_at VARCHAR(64) NOT NULL,
    updated_at VARCHAR(64) NOT NULL,
    CONSTRAINT uq_wencai_subscription UNIQUE (question_hash)
);
INSERT INTO wencai_subscription_new
    (id, name, question, query_type, question_hash, enabled, last_run_date, last_status, last_message, last_row_count, created_at, updated_at)
SELECT id, name, question, query_type, question_hash, enabled, last_run_date, last_status, last_message, last_row_count, created_at, updated_at
FROM wencai_subscription;
DROP TABLE wencai_subscription;
ALTER TABLE wencai_subscription_new RENAME TO wencai_subscription;
CREATE INDEX idx_wencai_subscription_enabled ON wencai_subscription (enabled);
