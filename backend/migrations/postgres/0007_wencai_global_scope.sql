-- 007: 问财收藏与策略订阅改为全局共享（系统定位为个人使用，不按用户隔离）
-- 保留 id 最小的重复问句记录；重复订阅的运行记录与入选快照一并删除。
DELETE FROM wencai_subscription_pick p
USING wencai_subscription s, wencai_subscription k
WHERE p.subscription_id = s.id
  AND k.question_hash = s.question_hash
  AND k.id < s.id;
DELETE FROM wencai_subscription_run r
USING wencai_subscription s, wencai_subscription k
WHERE r.subscription_id = s.id
  AND k.question_hash = s.question_hash
  AND k.id < s.id;
DELETE FROM wencai_subscription s
USING wencai_subscription k
WHERE k.question_hash = s.question_hash
  AND k.id < s.id;
DELETE FROM wencai_favorite f
USING wencai_favorite k
WHERE k.question_hash = f.question_hash
  AND k.id < f.id;

ALTER TABLE wencai_favorite DROP CONSTRAINT IF EXISTS uq_wencai_favorite;
DROP INDEX IF EXISTS idx_wencai_favorite_user;
ALTER TABLE wencai_favorite DROP COLUMN user_id;
ALTER TABLE wencai_favorite ADD CONSTRAINT uq_wencai_favorite UNIQUE (question_hash);

ALTER TABLE wencai_subscription DROP CONSTRAINT IF EXISTS uq_wencai_subscription;
ALTER TABLE wencai_subscription DROP COLUMN user_id;
ALTER TABLE wencai_subscription ADD CONSTRAINT uq_wencai_subscription UNIQUE (question_hash);
