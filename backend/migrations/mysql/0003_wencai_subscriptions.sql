-- 由 scripts/gen_mysql_schema.py 从 0003_wencai_subscriptions.sql 生成，请勿手工修改。
-- 003: 问财收藏与策略订阅
-- wencai_favorite：用户收藏的固定问句（按 user_id + 问句哈希唯一）。
-- wencai_subscription：每个交易日收盘后自动执行固定问句并保存选股结果。
CREATE TABLE IF NOT EXISTS `wencai_favorite` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `user_id` INTEGER NOT NULL DEFAULT 0,
    `question` TEXT NOT NULL,
    `query_type` VARCHAR(16) NOT NULL DEFAULT 'stock',
    `question_hash` VARCHAR(64) NOT NULL,
    `note` VARCHAR(200),
    `created_at` VARCHAR(64) NOT NULL,
    CONSTRAINT `uq_wencai_favorite` UNIQUE (`user_id`, `question_hash`)
);
CREATE INDEX `idx_wencai_favorite_user` ON `wencai_favorite` (`user_id`);

CREATE TABLE IF NOT EXISTS `wencai_subscription` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `user_id` INTEGER NOT NULL DEFAULT 0,
    `name` VARCHAR(120) NOT NULL DEFAULT '',
    `question` TEXT NOT NULL,
    `query_type` VARCHAR(16) NOT NULL DEFAULT 'stock',
    `question_hash` VARCHAR(64) NOT NULL,
    `enabled` INTEGER NOT NULL DEFAULT 1,
    `last_run_date` VARCHAR(16),
    `last_status` VARCHAR(24),
    `last_message` TEXT,
    `last_row_count` INTEGER NOT NULL DEFAULT 0,
    `created_at` VARCHAR(64) NOT NULL,
    `updated_at` VARCHAR(64) NOT NULL,
    CONSTRAINT `uq_wencai_subscription` UNIQUE (`user_id`, `question_hash`)
);
CREATE INDEX `idx_wencai_subscription_enabled` ON `wencai_subscription` (`enabled`);

CREATE TABLE IF NOT EXISTS `wencai_subscription_run` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `subscription_id` INTEGER NOT NULL,
    `trade_date` VARCHAR(16) NOT NULL,
    `question` TEXT NOT NULL,
    `query_type` VARCHAR(16) NOT NULL DEFAULT 'stock',
    `status` VARCHAR(24) NOT NULL,
    `row_count` INTEGER NOT NULL DEFAULT 0,
    `picked_count` INTEGER NOT NULL DEFAULT 0,
    `attempts` INTEGER NOT NULL DEFAULT 0,
    `message` TEXT,
    `started_at` VARCHAR(64),
    `finished_at` VARCHAR(64),
    CONSTRAINT `uq_wencai_subscription_run` UNIQUE (`subscription_id`, `trade_date`)
);
CREATE INDEX `idx_wencai_subscription_run_date` ON `wencai_subscription_run` (`trade_date`);

CREATE TABLE IF NOT EXISTS `wencai_subscription_pick` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `run_id` INTEGER NOT NULL,
    `subscription_id` INTEGER NOT NULL,
    `trade_date` VARCHAR(16) NOT NULL,
    `code` VARCHAR(16) NOT NULL,
    `name` VARCHAR(120) NOT NULL DEFAULT '',
    `pick_price` DOUBLE,
    `change_pct` DOUBLE,
    `extra_json` TEXT,
    `created_at` VARCHAR(64) NOT NULL,
    CONSTRAINT `uq_wencai_subscription_pick` UNIQUE (`run_id`, `code`)
);
CREATE INDEX `idx_wencai_subscription_pick_sub` ON `wencai_subscription_pick` (`subscription_id`, `trade_date`);
