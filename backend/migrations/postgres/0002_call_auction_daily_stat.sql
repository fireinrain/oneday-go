-- 由 scripts/gen_pg_schema.py 从 0002_call_auction_daily_stat.sql 生成，请勿手工修改。
-- 002: call_auction_daily_stat
-- 原 Python 项目靠启动时的 create_all 建这张表，基线库（0001）里没有。
-- 结构以 backend/app/data/tables.py 的定义为准。
CREATE TABLE IF NOT EXISTS call_auction_daily_stat (
    date         VARCHAR(64) NOT NULL PRIMARY KEY,  -- YYYYMMDD
    "count"      INTEGER,                          -- 当日快照只数
    avg_gap      DOUBLE PRECISION,                            -- 平均高开幅度 %
    gap_up       INTEGER,                          -- 高开家数
    gap_down     INTEGER,                          -- 低开家数
    total_amount DOUBLE PRECISION,                            -- 竞价总额（元）
    total_vol    DOUBLE PRECISION                             -- 竞价总量（手）
);
