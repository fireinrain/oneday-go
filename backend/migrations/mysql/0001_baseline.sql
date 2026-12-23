-- 由 scripts/gen_mysql_schema.py 从 0001_baseline.sql 生成，请勿手工修改。
-- 0001_baseline.sql
-- 原 Python 项目数据库结构基线（仅 schema，不含数据）。
-- 来源：fight-for-stock/backend/data/stock.db（SQLite）
-- 生成日期：2026-12-21

CREATE TABLE `limit_up_pool` (
    `date` VARCHAR(191) NOT NULL,
    `code` VARCHAR(191) NOT NULL,
    `name` TEXT,
    `pct` DOUBLE,
    `price` DOUBLE,
    `amount` DOUBLE,
    `float_mv` DOUBLE,
    `total_mv` DOUBLE,
    `turnover` DOUBLE,
    `seal_amt` DOUBLE,
    `first_seal` TEXT,
    `last_seal` TEXT,
    `break_count` INTEGER,
    `up_count` TEXT,
    `consecutive` INTEGER,
    `industry` TEXT,
    `up_reason` TEXT,
    PRIMARY KEY (`date`, `code`)
);
CREATE TABLE `break_pool` (
    `date` VARCHAR(191) NOT NULL,
    `code` VARCHAR(191) NOT NULL,
    `name` TEXT,
    `pct` DOUBLE,
    `price` DOUBLE,
    `limit_price` DOUBLE,
    `amount` DOUBLE,
    `float_mv` DOUBLE,
    `total_mv` DOUBLE,
    `turnover` DOUBLE,
    `first_seal` TEXT,
    `break_count` INTEGER,
    `amplitude` DOUBLE,
    `industry` TEXT,
    PRIMARY KEY (`date`, `code`)
);
CREATE TABLE `limit_down_pool` (
    `date` VARCHAR(191) NOT NULL,
    `code` VARCHAR(191) NOT NULL,
    `name` TEXT,
    `pct` DOUBLE,
    `price` DOUBLE,
    `amount` DOUBLE,
    `float_mv` DOUBLE,
    `total_mv` DOUBLE,
    `turnover` DOUBLE,
    `seal_amt` DOUBLE,
    `seal_time` TEXT,
    `break_count` INTEGER,
    `industry` TEXT,
    PRIMARY KEY (`date`, `code`)
);
CREATE TABLE `daily_kline` (
    `code` VARCHAR(191) NOT NULL,
    `date` VARCHAR(191) NOT NULL,
    `open` DOUBLE,
    `close` DOUBLE,
    `high` DOUBLE,
    `low` DOUBLE,
    `volume` DOUBLE,
    `turnover` DOUBLE,
    `amount` DOUBLE,
    PRIMARY KEY (`code`, `date`)
);
CREATE TABLE `backtest_runs` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `strategy` TEXT,
    `date_from` TEXT,
    `date_to` TEXT,
    `params_json` TEXT,
    `metrics_json` TEXT,
    `created_at` TEXT
);
CREATE TABLE `meta` (
    `key` VARCHAR(191) PRIMARY KEY,
    `value` TEXT
);
CREATE TABLE `market_amount` (
    `date` VARCHAR(191) PRIMARY KEY,
    `sh_amount` DOUBLE,
    `sz_amount` DOUBLE,
    `total_amount` DOUBLE       -- 两市合计(亿元)
);
CREATE TABLE `market_snapshot` (
    `date` VARCHAR(191) NOT NULL,
    `code` VARCHAR(191) NOT NULL,
    `name` TEXT,
    `price` DOUBLE,
    `pct` DOUBLE,
    `amount` DOUBLE,
    `volume` DOUBLE,
    `turnover` DOUBLE,
    `float_mv` DOUBLE,
    `total_mv` DOUBLE,
    `amplitude` DOUBLE,
    PRIMARY KEY (`date`, `code`)
);
CREATE TABLE `stock_list` (
    `code` VARCHAR(191) PRIMARY KEY,
    `name` TEXT,
    `market` TEXT,
    `updated` TEXT
);
CREATE TABLE `game_session` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `code` TEXT NOT NULL,
    `name` TEXT,
    `capital` DOUBLE,
    `days` INTEGER,
    `day_index` INTEGER,
    `position` INTEGER,
    `cash` DOUBLE,
    `cost_basis` DOUBLE,
    `status` TEXT,
    `start_date` TEXT,
    `end_date` TEXT,
    `final_assets` DOUBLE,
    `final_ret_pct` DOUBLE,
    `metrics_json` TEXT,
    `created_at` TEXT,
    `finished_at` TEXT,
    `mode` VARCHAR(191) DEFAULT 'daily',
    `blind` INTEGER DEFAULT 1,
    `warm_start` INTEGER DEFAULT 20,
    `style` VARCHAR(191) DEFAULT 'verdict'
);
CREATE TABLE `game_step` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `session_id` INTEGER NOT NULL,
    `day` INTEGER NOT NULL,
    `date` TEXT,
    `close` DOUBLE,
    `action` TEXT,
    `position` INTEGER,
    `cash` DOUBLE,
    `assets` DOUBLE,
    `realized` DOUBLE,
    `predict` TEXT,
    `hit` INTEGER,
    UNIQUE (`session_id`, `day`)
);
CREATE TABLE `game_trade` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `session_id` INTEGER NOT NULL,
    `buy_date` TEXT,
    `sell_date` TEXT,
    `buy_price` DOUBLE,
    `sell_price` DOUBLE,
    `shares` INTEGER,
    `pnl` DOUBLE,
    `pnl_pct` DOUBLE               -- 相对成本的收益率%
);
CREATE TABLE `game_bar` (
    `session_id` INTEGER NOT NULL,
    `day` INTEGER NOT NULL,
    `date` TEXT,
    `open` DOUBLE,
    `high` DOUBLE,
    `low` DOUBLE,
    `close` DOUBLE,
    `volume` DOUBLE,
    `amount` DOUBLE,
    PRIMARY KEY (`session_id`, `day`)
);
CREATE TABLE `sector_fund_flow` (
    `date` VARCHAR(191) NOT NULL,
    `biz` VARCHAR(191) NOT NULL,
    `code` VARCHAR(191) NOT NULL,
    `name` TEXT,
    `index_price` DOUBLE,
    `pct` DOUBLE,
    `main_net` DOUBLE,
    `main_ratio` DOUBLE,
    `super_net` DOUBLE,
    `big_net` DOUBLE,
    `mid_net` DOUBLE,
    `small_net` DOUBLE,
    `net_5d` DOUBLE,
    `net_10d` DOUBLE,
    PRIMARY KEY (`date`, `biz`, `code`)
);
CREATE TABLE `track_pool` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `code` VARCHAR(191) NOT NULL,
    `name` TEXT,
    `zt_date` VARCHAR(191) NOT NULL,
    `zt_close` DOUBLE,
    `zt_open` DOUBLE,
    `zt_low` DOUBLE,
    `zt_volume` DOUBLE,
    `zt_amount` DOUBLE,
    `zt_turnover` DOUBLE,
    `zt_consecutive` INTEGER,
    `zt_first_seal` TEXT,
    `zt_break_count` INTEGER,
    `zt_industry` TEXT,
    `support_close` DOUBLE,
    `support_half` DOUBLE,
    `support_open` DOUBLE,
    `support_low` DOUBLE,
    `status` VARCHAR(191) DEFAULT 'watching',
    `days_since_zt` INTEGER DEFAULT 0,
    `latest_date` TEXT,
    `latest_close` DOUBLE,
    `pull_pct` DOUBLE,
    `vol_ratio` DOUBLE,
    `avg_vol_ratio` DOUBLE,
    `support_level` TEXT,
    `entry_signal` TEXT,
    `entry_score` DOUBLE,
    `entry_price` DOUBLE,
    `entry_stop` DOUBLE,
    `entry_confirm` TEXT,
    `exit_date` TEXT,
    `exit_reason` TEXT,
    `meta_json` TEXT,
    `created_at` TEXT,
    `updated_at` TEXT,
    UNIQUE (`code`, `zt_date`)
);
CREATE TABLE `track_daily` (
    `track_id` INTEGER NOT NULL,
    `date` VARCHAR(191) NOT NULL,
    `day_index` INTEGER NOT NULL,
    `open` DOUBLE,
    `high` DOUBLE,
    `low` DOUBLE,
    `close` DOUBLE,
    `volume` DOUBLE,
    `amount` DOUBLE,
    `turnover` DOUBLE,
    `pull_pct` DOUBLE,
    `vol_ratio` DOUBLE,
    `above_support` TEXT,
    `lower_shadow` DOUBLE,
    `is_doji` INTEGER DEFAULT 0,
    `is_staple` INTEGER DEFAULT 0,
    `above_ma5` INTEGER DEFAULT 0,
    `above_ma10` INTEGER DEFAULT 0,
    `is_fib_window` INTEGER DEFAULT 0,
    PRIMARY KEY (`track_id`, `date`)
);
CREATE TABLE `trade_calendar` (
    `cal_date` VARCHAR(191) NOT NULL PRIMARY KEY,
    `is_open` INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE `diary` (
    `id` INT AUTO_INCREMENT PRIMARY KEY,
    `date` VARCHAR(191) NOT NULL UNIQUE,
    `mood` TEXT,
    `rating` INTEGER,
    `market_note` TEXT,
    `trade_note` TEXT,
    `reflect` TEXT,
    `plan` TEXT,
    `tags` TEXT,
    `zt_count` INTEGER,
    `dt_count` INTEGER,
    `seal_rate` DOUBLE,
    `total_amount` DOUBLE,
    `created_at` TEXT,
    `updated_at` TEXT,
    `profit_pct` DOUBLE
);
CREATE TABLE `portfolio` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `name` VARCHAR(191) NOT NULL,
    `capital` DOUBLE NOT NULL,
    `cash` DOUBLE NOT NULL,
    `realized` DOUBLE DEFAULT '0',
    `status` VARCHAR(191) DEFAULT 'active',
    `created_at` VARCHAR(191),
    `updated_at` VARCHAR(191),
    PRIMARY KEY (`id`)
);
CREATE TABLE `portfolio_position` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `portfolio_id` INTEGER NOT NULL,
    `code` VARCHAR(191) NOT NULL,
    `name` VARCHAR(191),
    `kind` VARCHAR(191) DEFAULT 'stock',
    `shares` INTEGER NOT NULL,
    `avg_cost` DOUBLE NOT NULL,
    `last_price` DOUBLE,
    `last_date` VARCHAR(191),
    PRIMARY KEY (`id`),
    CONSTRAINT `uq_portfolio_position_pid_code` UNIQUE (`portfolio_id`, `code`)
);
CREATE TABLE `portfolio_trade` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `portfolio_id` INTEGER NOT NULL,
    `code` VARCHAR(191) NOT NULL,
    `name` VARCHAR(191),
    `side` VARCHAR(191) NOT NULL,
    `date` VARCHAR(191) NOT NULL,
    `price` DOUBLE NOT NULL,
    `shares` INTEGER NOT NULL,
    `amount` DOUBLE NOT NULL,
    `fee` DOUBLE DEFAULT '0' NOT NULL,
    `pnl` DOUBLE,
    `created_at` VARCHAR(191),
    PRIMARY KEY (`id`)
);
CREATE TABLE `portfolio_nav` (
    `portfolio_id` INTEGER NOT NULL,
    `date` VARCHAR(191) NOT NULL,
    `nav` DOUBLE NOT NULL,
    `cash` DOUBLE,
    `position_value` DOUBLE,
    PRIMARY KEY (`portfolio_id`, `date`)
);
-- sqlite_stat1 是 SQLite 内部统计表，不属于业务 schema，已从基线移除。
CREATE TABLE `hot_rank_snapshot` (
    `snap_ts` VARCHAR(64) NOT NULL,
    `source` VARCHAR(64) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `rank` INTEGER,
    `name` VARCHAR(64),
    `rate` VARCHAR(64),
    `pct` DOUBLE,
    `rank_chg` INTEGER,
    `hot_rank_chg` INTEGER,
    `price` DOUBLE,
    PRIMARY KEY (`snap_ts`, `source`, `code`)
);
CREATE TABLE `watchlist` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `code` VARCHAR(64) NOT NULL,
    `name` VARCHAR(64),
    `kind` VARCHAR(64) DEFAULT 'stock',
    `sort_order` INTEGER DEFAULT 0,
    `alert_pct_up` DOUBLE,
    `alert_pct_down` DOUBLE,
    `alert_price` DOUBLE,
    `created_at` VARCHAR(64),
    `updated_at` VARCHAR(64),
    `alert_price_down` DOUBLE,
    `alert_ma` INTEGER,
    `alert_ma_dir` VARCHAR(191) DEFAULT 'both',
    `add_price` DOUBLE,
    PRIMARY KEY (`id`),
    CONSTRAINT `uq_watchlist_code` UNIQUE (`code`)
);
CREATE TABLE `yesterday_zt_perf` (
    `date` VARCHAR(64) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `name` VARCHAR(64),
    `price` DOUBLE,
    `zt_price` DOUBLE,
    `change_pct` DOUBLE,
    `amount` DOUBLE,
    `turnover_rate` DOUBLE,
    `amplitude` DOUBLE,
    `open_ratio` DOUBLE,
    `yesterday_cont` DOUBLE,
    `sector` VARCHAR(64),
    `zt_days` INTEGER,
    `zt_count` INTEGER,
    PRIMARY KEY (`date`, `code`)
);
CREATE TABLE `sector_fund_flow_cls` (
    `date` VARCHAR(64) NOT NULL,
    `biz` VARCHAR(64) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `name` VARCHAR(64),
    `index_price` DOUBLE,
    `pct` DOUBLE,
    `main_net` DOUBLE,
    `main_ratio` DOUBLE,
    `super_net` DOUBLE,
    `big_net` DOUBLE,
    `mid_net` DOUBLE,
    `small_net` DOUBLE,
    `net_5d` DOUBLE,
    `net_10d` DOUBLE,
    PRIMARY KEY (`date`, `biz`, `code`)
);
CREATE TABLE `strategy_pick_perf` (
    `signal_date` VARCHAR(64) NOT NULL,
    `strategy` VARCHAR(64) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `name` VARCHAR(64),
    `mode` VARCHAR(64),
    `score` DOUBLE,
    `tradeable` INTEGER,
    `cycle` VARCHAR(64),
    `meta_json` TEXT,
    `buy_date` VARCHAR(64),
    `sell_date` VARCHAR(64),
    `open_1` DOUBLE,
    `close_1` DOUBLE,
    `open_2` DOUBLE,
    `close_2` DOUBLE,
    `r_oo` DOUBLE,
    `r_oc` DOUBLE,
    `r_co` DOUBLE,
    `r_cc` DOUBLE,
    `status` VARCHAR(64),
    `created_at` VARCHAR(64),
    `updated_at` VARCHAR(64),
    `n_oo` DOUBLE,
    `n_oc` DOUBLE,
    `n_co` DOUBLE,
    `n_cc` DOUBLE,
    `untradable` INTEGER,
    `pending_reason` VARCHAR(32),
    PRIMARY KEY (`signal_date`, `strategy`, `code`)
);
CREATE TABLE `pick_perf_snapshot` (
    `signal_date` VARCHAR(64) NOT NULL,
    `strategy` VARCHAR(64) NOT NULL,
    `cycle` VARCHAR(64),
    `signal_count` INTEGER,
    `tradeable_count` INTEGER,
    `empty_reason` TEXT,
    `env_json` TEXT,
    `created_at` VARCHAR(64),
    `updated_at` VARCHAR(64),
    PRIMARY KEY (`signal_date`, `strategy`)
);
CREATE TABLE `kline_year_stat` (
    `year` VARCHAR(8) NOT NULL,
    `dates` INTEGER,
    `codes` INTEGER,
    `rows` INTEGER,
    `refreshed_at` VARCHAR(32),
    PRIMARY KEY (`year`)
);
CREATE TABLE `kline_year_code_cnt` (
    `year` VARCHAR(8) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `cnt` INTEGER NOT NULL,
    PRIMARY KEY (`year`, `code`)
);
CREATE INDEX idx_sector_biz_code_date ON sector_fund_flow(biz, code, date);
CREATE INDEX idx_daily_kline_date ON daily_kline(date);
CREATE INDEX `idx_sector_biz_code_date_cls` ON `sector_fund_flow_cls` (`biz`, `code`, `date`);
CREATE INDEX idx_pick_perf_signal_date ON strategy_pick_perf(signal_date);
CREATE INDEX idx_daily_kline_date_amount ON daily_kline(date, amount);
CREATE INDEX idx_pick_perf_code_date ON strategy_pick_perf(code, signal_date);
CREATE INDEX idx_pick_perf_list ON strategy_pick_perf(signal_date, strategy, score);
CREATE INDEX idx_hot_rank_code_ts ON hot_rank_snapshot(code, source, snap_ts);
CREATE INDEX idx_portfolio_trade_pid ON portfolio_trade(portfolio_id, id);
CREATE INDEX idx_watchlist_sort ON watchlist(sort_order, id);
CREATE INDEX idx_game_trade_session ON game_trade(session_id);
CREATE INDEX idx_track_pool_status ON track_pool(status);
CREATE TABLE `ff_cyb_weight` (
    `weight_date` VARCHAR(16) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `name` VARCHAR(64),
    `industry` VARCHAR(64),
    `weight` DOUBLE,
    `rank` INTEGER,
    `updated_at` VARCHAR(32),
    PRIMARY KEY (`weight_date`, `code`)
);
CREATE TABLE `ff_amount_top` (
    `date` VARCHAR(16) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `name` VARCHAR(64),
    `rank` INTEGER,
    `price` DOUBLE,
    `pct` DOUBLE,
    `amount` DOUBLE,
    `total_mv` DOUBLE,
    `industry` VARCHAR(64),
    `updated_at` VARCHAR(32),
    PRIMARY KEY (`date`, `code`)
);
CREATE TABLE `stock_industry` (
    `code` VARCHAR(64) NOT NULL,
    `industry` VARCHAR(64),
    `updated_at` VARCHAR(32),
    PRIMARY KEY (`code`)
);
CREATE TABLE `nt_stock_basic` (
    `ts_code` VARCHAR(16) NOT NULL,
    `name` VARCHAR(64),
    PRIMARY KEY (`ts_code`)
);
CREATE TABLE `nt_shareholders` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `ts_code` VARCHAR(16) NOT NULL,
    `ann_date` VARCHAR(16),
    `end_date` VARCHAR(16) NOT NULL,
    `report_type` VARCHAR(32) DEFAULT 'TOP10',
    `holder_name` VARCHAR(128) NOT NULL,
    `hold_amount` DOUBLE,
    `hold_ratio` DOUBLE,
    `chg_amount` DOUBLE,
    `rank` INTEGER,
    PRIMARY KEY (`id`),
    CONSTRAINT `uq_nt_holder_date_rpt` UNIQUE (`ts_code`, `holder_name`, `end_date`, `report_type`)
);
CREATE UNIQUE INDEX `idx_nt_holder_unique` ON `nt_shareholders` (`ts_code`, `holder_name`, `end_date`, `report_type`);
CREATE INDEX `idx_nt_holder_code` ON `nt_shareholders` (`ts_code`);
CREATE INDEX `idx_nt_holder_end` ON `nt_shareholders` (`end_date`);
CREATE INDEX `idx_nt_holder_rpt` ON `nt_shareholders` (`report_type`);
CREATE TABLE `nt_market_data` (
    `ts_code` VARCHAR(16) NOT NULL,
    `trade_date` VARCHAR(16) NOT NULL,
    `open` DOUBLE,
    `close` DOUBLE,
    `high` DOUBLE,
    `low` DOUBLE,
    `volume` DOUBLE,
    `amount` DOUBLE,
    CONSTRAINT `uq_nt_market_code_date` UNIQUE (`ts_code`, `trade_date`)
);
CREATE INDEX `idx_nt_mkt_code_date` ON `nt_market_data` (`ts_code`, `trade_date`);
CREATE TABLE `nt_stock_fundamentals` (
    `ts_code` VARCHAR(16) NOT NULL,
    `curr_price` DOUBLE,
    `total_mv` DOUBLE,
    `pe_ttm` DOUBLE,
    `pe_dyn` DOUBLE,
    `pb` DOUBLE,
    `roe` DOUBLE,
    `revenue_growth` DOUBLE,
    `net_profit_growth` DOUBLE,
    `gross_margin` DOUBLE,
    `net_margin` DOUBLE,
    `div_rate` DOUBLE,
    `update_date` VARCHAR(16),
    PRIMARY KEY (`ts_code`)
);
CREATE TABLE `nt_positions_analysis` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `ts_code` VARCHAR(16) NOT NULL,
    `holder_name` VARCHAR(128) NOT NULL,
    `period_end` VARCHAR(16) NOT NULL,
    `hold_amount` DOUBLE,
    `est_cost` DOUBLE,
    `est_cost_opt` DOUBLE,
    `est_cost_con` DOUBLE,
    `cost_source` VARCHAR(32),
    `confidence` VARCHAR(8),
    `curr_price` DOUBLE,
    `profit_rate` DOUBLE,
    `profit_rate_opt` DOUBLE,
    `profit_rate_con` DOUBLE,
    `status` VARCHAR(32),
    `first_buy_date` VARCHAR(16),
    `change_analysis` TEXT,
    `is_latest` INTEGER DEFAULT '0',
    `update_time` VARCHAR(32),
    PRIMARY KEY (`id`)
);
CREATE INDEX `idx_nt_pos_holder` ON `nt_positions_analysis` (`holder_name`);
CREATE INDEX `idx_nt_pos_conf` ON `nt_positions_analysis` (`confidence`);
CREATE INDEX `idx_nt_pos_latest` ON `nt_positions_analysis` (`is_latest`);
CREATE INDEX `idx_nt_pos_code` ON `nt_positions_analysis` (`ts_code`);
CREATE TABLE `nt_corporate_actions` (
    `ts_code` VARCHAR(16) NOT NULL,
    `ex_date` VARCHAR(16) NOT NULL,
    `bonus_ratio` DOUBLE,
    `transfer_ratio` DOUBLE,
    `cash_dividend` DOUBLE,
    `rights_ratio` DOUBLE,
    `rights_price` DOUBLE,
    `ann_date` VARCHAR(16),
    CONSTRAINT `uq_ca_code_date` UNIQUE (`ts_code`, `ex_date`)
);
CREATE INDEX `idx_ca_code` ON `nt_corporate_actions` (`ts_code`);
CREATE TABLE `nt_history_cost` (
    `ts_code` VARCHAR(16) NOT NULL,
    `holder_name` VARCHAR(128) NOT NULL,
    `hist_cost` DOUBLE,
    `total_invest` DOUBLE,
    `total_shares` DOUBLE,
    `first_buy_date` VARCHAR(16),
    `calc_date` VARCHAR(32),
    CONSTRAINT `uq_nt_hist_cost_key` UNIQUE (`ts_code`, `holder_name`)
);
CREATE INDEX `idx_nt_hist_code` ON `nt_history_cost` (`ts_code`);
CREATE TABLE `bank_rsi_daily` (
    `ts_code` VARCHAR(16) NOT NULL,
    `trade_date` VARCHAR(16) NOT NULL,
    `close` DOUBLE,
    `open` DOUBLE,
    `rsi` DOUBLE,
    `price_change` DOUBLE,
    `rsi_change` DOUBLE,
    `trend_status` VARCHAR(16),
    `name` VARCHAR(64),
    CONSTRAINT `uq_rsi_code_date` UNIQUE (`ts_code`, `trade_date`)
);
CREATE INDEX `idx_rsi_code_date` ON `bank_rsi_daily` (`ts_code`, `trade_date`);
CREATE TABLE `watchlist_group` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `name` VARCHAR(64) NOT NULL,
    `sort_order` INTEGER DEFAULT 0,
    `created_at` VARCHAR(64),
    `updated_at` VARCHAR(64),
    PRIMARY KEY (`id`)
);
CREATE TABLE `watchlist_group_item` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `group_id` INTEGER NOT NULL,
    `watchlist_id` INTEGER NOT NULL,
    `sort_order` INTEGER DEFAULT 0,
    `created_at` VARCHAR(64),
    PRIMARY KEY (`id`),
    CONSTRAINT `uq_watchlist_group_item` UNIQUE (`group_id`, `watchlist_id`)
);
CREATE INDEX `idx_watchlist_group_item_watchlist` ON `watchlist_group_item` (`watchlist_id`);
CREATE INDEX `idx_watchlist_group_item_group` ON `watchlist_group_item` (`group_id`);
CREATE TABLE `users` (
    `id` INT NOT NULL AUTO_INCREMENT,
    `username` VARCHAR(64) NOT NULL,
    `email` VARCHAR(128) NOT NULL,
    `password_hash` VARCHAR(256) NOT NULL,
    `role` VARCHAR(32) DEFAULT 'viewer',
    `status` VARCHAR(16) DEFAULT 'active',
    `display_name` VARCHAR(64),
    `is_builtin` INTEGER DEFAULT '0',
    `last_login_at` VARCHAR(64),
    `created_at` VARCHAR(64),
    `updated_at` VARCHAR(64),
    PRIMARY KEY (`id`),
    CONSTRAINT `uq_users_username` UNIQUE (`username`),
    CONSTRAINT `uq_users_email` UNIQUE (`email`)
);
CREATE TABLE `auth_session` (
    `token_hash` VARCHAR(64) NOT NULL,
    `user_id` INTEGER NOT NULL,
    `expires_at` VARCHAR(64) NOT NULL,
    `created_at` VARCHAR(64),
    PRIMARY KEY (`token_hash`)
);
CREATE INDEX `idx_auth_session_user` ON `auth_session` (`user_id`);
CREATE TABLE `call_auction_snapshot` (
    `date` VARCHAR(64) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `name` VARCHAR(64),
    `price` DOUBLE,
    `pre_close` DOUBLE,
    `gap_pct` DOUBLE,
    `vol` DOUBLE,
    `amount` DOUBLE,
    `turnover` DOUBLE,
    `volume_ratio` DOUBLE,
    `captured_at` VARCHAR(64),
    `float_mv` DOUBLE,
    `free_float_mv` DOUBLE,
    PRIMARY KEY (`date`, `code`)
);
CREATE INDEX `idx_call_auction_code_date` ON `call_auction_snapshot` (`code`, `date`);
CREATE TABLE `cb_volume_pool` (
    `date` VARCHAR(64) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `name` VARCHAR(64),
    `market` INTEGER,
    `stock_code` VARCHAR(64),
    `stock_name` VARCHAR(64),
    `stock_market` INTEGER,
    `price` DOUBLE,
    `pct` DOUBLE,
    `amount` DOUBLE,
    `volume` DOUBLE,
    `ratio` DOUBLE,
    PRIMARY KEY (`date`, `code`)
);
CREATE INDEX `idx_cb_volume_code_date` ON `cb_volume_pool` (`code`, `date`);
CREATE TABLE `cls_industry_board_snapshot` (
    `snap_ts` VARCHAR(64) NOT NULL,
    `code` VARCHAR(64) NOT NULL,
    `name` VARCHAR(64),
    `pct` DOUBLE,
    `main_net` DOUBLE,
    `up_count` INTEGER,
    `down_count` INTEGER,
    `limit_up_num` INTEGER,
    `limit_down_num` INTEGER,
    `leader_code` VARCHAR(64),
    `leader_name` VARCHAR(64),
    `leader_pct` DOUBLE,
    PRIMARY KEY (`snap_ts`, `code`)
);
CREATE INDEX `idx_cls_industry_snap_ts` ON `cls_industry_board_snapshot` (`snap_ts`);
