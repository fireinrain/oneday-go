-- 由 scripts/gen_mysql_schema.py 从 0004_adjust_factor.sql 生成，请勿手工修改。
-- 004: 复权因子（按除权除息日记录，日线保持不复权原始价）。
-- fenhong/peigujia/songzhuangu/peigu 原样保留通达信 GBBQ(XRXD) 口径，单位为「每 10 股」。
-- qfq_mul/qfq_add 是单次事件把「除权前价格」换算到「除权后价格」的仿射系数：
--   P_after = qfq_mul * P_before + qfq_add
-- 多事件按时间顺序复合；hfq 用其逆变换回溯。这样现金分红（非纯比例）也能精确复权。
CREATE TABLE IF NOT EXISTS `adjust_factor` (
    `code` VARCHAR(191) NOT NULL,
    `date` VARCHAR(191) NOT NULL,
    `fenhong` DOUBLE NOT NULL DEFAULT 0,
    `peigujia` DOUBLE NOT NULL DEFAULT 0,
    `songzhuangu` DOUBLE NOT NULL DEFAULT 0,
    `peigu` DOUBLE NOT NULL DEFAULT 0,
    `qfq_mul` DOUBLE NOT NULL DEFAULT 1,
    `qfq_add` DOUBLE NOT NULL DEFAULT 0,
    `source` VARCHAR(191) NOT NULL DEFAULT '',
    `updated_at` VARCHAR(191) NOT NULL DEFAULT '',
    PRIMARY KEY (`code`, `date`)
);
CREATE INDEX `idx_adjust_factor_date` ON `adjust_factor` (`date`);

-- 因子同步状态：code='*' 表示全市场批量同步；其余为单只股票按需同步。
CREATE TABLE IF NOT EXISTS `adjust_factor_sync` (
    `code` VARCHAR(191) PRIMARY KEY,
    `source` VARCHAR(191) NOT NULL DEFAULT '',
    `synced_at` VARCHAR(191) NOT NULL DEFAULT '',
    `event_count` INTEGER NOT NULL DEFAULT 0
);