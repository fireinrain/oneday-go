-- 007: 问财收藏与策略订阅改为全局共享（系统定位为个人使用，不按用户隔离）
-- 保留 id 最小的重复问句记录；重复订阅的运行记录与入选快照一并删除。
DELETE p FROM wencai_subscription_pick p
JOIN wencai_subscription s ON p.subscription_id = s.id
JOIN wencai_subscription k ON k.question_hash = s.question_hash AND k.id < s.id;
DELETE r FROM wencai_subscription_run r
JOIN wencai_subscription s ON r.subscription_id = s.id
JOIN wencai_subscription k ON k.question_hash = s.question_hash AND k.id < s.id;
DELETE s FROM wencai_subscription s
JOIN wencai_subscription k ON k.question_hash = s.question_hash AND k.id < s.id;
DELETE f FROM wencai_favorite f
JOIN wencai_favorite k ON k.question_hash = f.question_hash AND k.id < f.id;

ALTER TABLE wencai_favorite
    DROP INDEX uq_wencai_favorite,
    DROP INDEX idx_wencai_favorite_user,
    DROP COLUMN user_id,
    ADD CONSTRAINT uq_wencai_favorite UNIQUE (question_hash);

ALTER TABLE wencai_subscription
    DROP INDEX uq_wencai_subscription,
    DROP COLUMN user_id,
    ADD CONSTRAINT uq_wencai_subscription UNIQUE (question_hash);
