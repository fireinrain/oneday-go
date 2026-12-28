-- 由 scripts/gen_mysql_schema.py 从 0005_portfolio_corporate_actions.sql 生成，请勿手工修改。
-- 005: 组合公司行动账本（送转/配股/现金分红）
-- portfolio_position.opened_at 记录当前持仓段首次买入日，用于判断除权除息日是否有权参与。
ALTER TABLE portfolio_position ADD COLUMN opened_at VARCHAR(191);

UPDATE portfolio_position
SET opened_at = COALESCE((
    SELECT MIN(t.date) FROM portfolio_trade t
    WHERE t.portfolio_id = portfolio_position.portfolio_id
      AND t.code = portfolio_position.code
      AND t.side = 'buy'
), '');

CREATE TABLE IF NOT EXISTS `portfolio_corporate_action` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `portfolio_id` INTEGER NOT NULL,
    `code` VARCHAR(191) NOT NULL,
    `name` VARCHAR(191),
    `ex_date` VARCHAR(191) NOT NULL,
    `fenhong` DOUBLE NOT NULL DEFAULT 0,
    `peigujia` DOUBLE NOT NULL DEFAULT 0,
    `songzhuangu` DOUBLE NOT NULL DEFAULT 0,
    `peigu` DOUBLE NOT NULL DEFAULT 0,
    `shares_before` INTEGER NOT NULL,
    `shares_delta` INTEGER NOT NULL,
    `cash_delta` DOUBLE NOT NULL DEFAULT 0,
    `dividend_cash` DOUBLE NOT NULL DEFAULT 0,
    `avg_cost_before` DOUBLE NOT NULL DEFAULT 0,
    `avg_cost_after` DOUBLE NOT NULL DEFAULT 0,
    `status` VARCHAR(24) NOT NULL DEFAULT 'applied',
    `note` TEXT,
    `created_at` VARCHAR(191),
    PRIMARY KEY (`id`),
    CONSTRAINT `uq_portfolio_ca_pid_code_date` UNIQUE (`portfolio_id`, `code`, `ex_date`)
);
CREATE INDEX `idx_portfolio_ca_pid` ON `portfolio_corporate_action` (`portfolio_id`, `ex_date`);
