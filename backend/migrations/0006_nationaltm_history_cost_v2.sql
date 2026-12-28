-- 006: 国家队历史成本口径 v2（K-051）
-- basis_date: hist_cost/total_shares/total_invest 对应的成本基准报告期（YYYYMMDD）；
-- calc_version: 1=旧 first_buy_date 复权基准口径，2=实际披露股数/名义现金净成本口径。
ALTER TABLE nt_history_cost ADD COLUMN basis_date VARCHAR(16);
ALTER TABLE nt_history_cost ADD COLUMN calc_version INTEGER NOT NULL DEFAULT 1;
