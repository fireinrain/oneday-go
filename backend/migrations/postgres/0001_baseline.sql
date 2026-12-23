-- 由 scripts/gen_pg_schema.py 从 0001_baseline.sql 生成，请勿手工修改。
-- 0001_baseline.sql
-- 原 Python 项目数据库结构基线（仅 schema，不含数据）。
-- 来源：fight-for-stock/backend/data/stock.db（SQLite）
-- 生成日期：2026-12-21

CREATE TABLE limit_up_pool (
    date         TEXT NOT NULL,
    code         TEXT NOT NULL,
    name         TEXT,
    pct          DOUBLE PRECISION,
    price        DOUBLE PRECISION,
    amount       DOUBLE PRECISION,       -- 成交额(元)
    float_mv     DOUBLE PRECISION,       -- 流通市值(元)
    total_mv     DOUBLE PRECISION,       -- 总市值(元)
    turnover     DOUBLE PRECISION,       -- 换手率(%)
    seal_amt     DOUBLE PRECISION,       -- 封板资金(元)
    first_seal   TEXT,       -- 首次封板时间
    last_seal    TEXT,       -- 最后封板时间
    break_count  INTEGER,    -- 炸板次数
    up_count     TEXT,       -- 涨停统计 如 "3/3"
    consecutive  INTEGER,    -- 连板数
    industry     TEXT, up_reason TEXT,       -- 所属行业
    PRIMARY KEY (date, code)
);
CREATE TABLE break_pool (
    date         TEXT NOT NULL,
    code         TEXT NOT NULL,
    name         TEXT,
    pct          DOUBLE PRECISION,
    price        DOUBLE PRECISION,
    limit_price  DOUBLE PRECISION,
    amount       DOUBLE PRECISION,
    float_mv     DOUBLE PRECISION,
    total_mv     DOUBLE PRECISION,
    turnover     DOUBLE PRECISION,
    first_seal   TEXT,
    break_count  INTEGER,
    amplitude    DOUBLE PRECISION,
    industry     TEXT,
    PRIMARY KEY (date, code)
);
CREATE TABLE limit_down_pool (
    date         TEXT NOT NULL,
    code         TEXT NOT NULL,
    name         TEXT,
    pct          DOUBLE PRECISION,
    price        DOUBLE PRECISION,
    amount       DOUBLE PRECISION,
    float_mv     DOUBLE PRECISION,
    total_mv     DOUBLE PRECISION,
    turnover     DOUBLE PRECISION,
    seal_amt     DOUBLE PRECISION,
    seal_time    TEXT,
    break_count  INTEGER,
    industry     TEXT,
    PRIMARY KEY (date, code)
);
CREATE TABLE daily_kline (
    code    TEXT NOT NULL,
    date    TEXT NOT NULL,
    open    DOUBLE PRECISION,
    close   DOUBLE PRECISION,
    high    DOUBLE PRECISION,
    low     DOUBLE PRECISION,
    volume  DOUBLE PRECISION,       -- 手
    turnover DOUBLE PRECISION,      -- 换手率(小数, 0.0322 即 3.22%)
    amount  DOUBLE PRECISION,       -- 成交额(元)
    PRIMARY KEY (code, date)
);
CREATE TABLE backtest_runs (
    id           SERIAL PRIMARY KEY,
    strategy     TEXT,
    date_from    TEXT,
    date_to      TEXT,
    params_json  TEXT,
    metrics_json TEXT,
    created_at   TEXT
);
CREATE TABLE meta (
    key      TEXT PRIMARY KEY,
    value    TEXT
);
CREATE TABLE market_amount (
    date         TEXT PRIMARY KEY,
    sh_amount    DOUBLE PRECISION,      -- 沪市成交额(亿元)
    sz_amount    DOUBLE PRECISION,      -- 深市成交额(亿元)
    total_amount DOUBLE PRECISION       -- 两市合计(亿元)
);
CREATE TABLE market_snapshot (
    date      TEXT NOT NULL,
    code      TEXT NOT NULL,
    name      TEXT,
    price     DOUBLE PRECISION,         -- 收盘价
    pct       DOUBLE PRECISION,         -- 涨跌幅(%)
    amount    DOUBLE PRECISION,         -- 成交额(元)
    volume    DOUBLE PRECISION,         -- 成交量(手)
    turnover  DOUBLE PRECISION,         -- 换手率(%)
    float_mv  DOUBLE PRECISION,         -- 流通市值(元)
    total_mv  DOUBLE PRECISION,         -- 总市值(元)
    amplitude DOUBLE PRECISION,         -- 振幅(%)
    PRIMARY KEY (date, code)
);
CREATE TABLE stock_list (
    code    TEXT PRIMARY KEY,   -- 6位代码
    name    TEXT,
    market  TEXT,               -- sh / sz / bj
    updated TEXT
);
CREATE TABLE game_session (
    id            SERIAL PRIMARY KEY,
    code          TEXT NOT NULL,
    name          TEXT,
    capital       DOUBLE PRECISION,             -- 初始资金
    days          INTEGER,          -- 本轮交易日数
    day_index     INTEGER,          -- 当前已决策的天数
    position      INTEGER,          -- 持仓股数(整百)
    cash          DOUBLE PRECISION,             -- 可用资金
    cost_basis    DOUBLE PRECISION,             -- 当前持仓成本(含费用)
    status        TEXT,             -- active / finished
    start_date    TEXT,
    end_date      TEXT,             -- 本轮最后一根K线日期
    final_assets  DOUBLE PRECISION,
    final_ret_pct DOUBLE PRECISION,
    metrics_json  TEXT,             -- 胜率/交易数/最大回撤等
    created_at    TEXT,
    finished_at   TEXT
, mode TEXT DEFAULT 'daily', blind INTEGER DEFAULT 1, warm_start INTEGER DEFAULT 20, style TEXT DEFAULT 'verdict');
CREATE TABLE game_step (
    id         SERIAL PRIMARY KEY,
    session_id INTEGER NOT NULL,
    day        INTEGER NOT NULL,   -- 0 起
    date       TEXT,
    close      DOUBLE PRECISION,
    action     TEXT,               -- init / buy / sell / hold / settle
    position   INTEGER,
    cash       DOUBLE PRECISION,
    assets     DOUBLE PRECISION,               -- 持仓市值+现金
    realized   DOUBLE PRECISION, predict TEXT, hit INTEGER,               -- 累计已实现盈亏
    UNIQUE (session_id, day)
);
CREATE TABLE game_trade (
    id          SERIAL PRIMARY KEY,
    session_id  INTEGER NOT NULL,
    buy_date    TEXT,
    sell_date   TEXT,
    buy_price   DOUBLE PRECISION,
    sell_price  DOUBLE PRECISION,
    shares      INTEGER,
    pnl         DOUBLE PRECISION,              -- 已实现盈亏(含费用)
    pnl_pct     DOUBLE PRECISION               -- 相对成本的收益率%
);
CREATE TABLE game_bar (
    session_id  INTEGER NOT NULL,
    day         INTEGER NOT NULL,  -- 0 起
    date        TEXT,
    open        DOUBLE PRECISION,
    high        DOUBLE PRECISION,
    low         DOUBLE PRECISION,
    close       DOUBLE PRECISION,
    volume      DOUBLE PRECISION,
    amount      DOUBLE PRECISION,
    PRIMARY KEY (session_id, day)
);
CREATE TABLE sector_fund_flow (
    date       TEXT NOT NULL,       -- 交易日(YYYYMMDD)
    biz        TEXT NOT NULL,       -- industry 行业板块 / concept 概念板块
    code       TEXT NOT NULL,       -- 东财板块代码 BKxxxx
    name       TEXT,                -- 板块名称
    index_price DOUBLE PRECISION,               -- 板块指数点位
    pct        DOUBLE PRECISION,                -- 板块当日涨跌幅(%)
    main_net   DOUBLE PRECISION,                -- 当日主力净流入(元)
    main_ratio DOUBLE PRECISION,                -- 当日主力净占比(%)
    super_net  DOUBLE PRECISION,                -- 超大单净额(元)
    big_net    DOUBLE PRECISION,                -- 大单净额(元)
    mid_net    DOUBLE PRECISION,                -- 中单净额(元)
    small_net  DOUBLE PRECISION,                -- 小单净额(元)
    net_5d     DOUBLE PRECISION,                -- 5日主力净额(东财口径)
    net_10d    DOUBLE PRECISION,                -- 10日主力净额(东财口径)
    PRIMARY KEY (date, biz, code)
);
CREATE TABLE track_pool (
    id              SERIAL PRIMARY KEY,
    code            TEXT NOT NULL,
    name            TEXT,
    zt_date         TEXT NOT NULL,
    zt_close        DOUBLE PRECISION,
    zt_open         DOUBLE PRECISION,
    zt_low          DOUBLE PRECISION,
    zt_volume       DOUBLE PRECISION,
    zt_amount       DOUBLE PRECISION,
    zt_turnover     DOUBLE PRECISION,
    zt_consecutive  INTEGER,
    zt_first_seal   TEXT,
    zt_break_count  INTEGER,
    zt_industry     TEXT,
    support_close   DOUBLE PRECISION,
    support_half    DOUBLE PRECISION,
    support_open    DOUBLE PRECISION,
    support_low     DOUBLE PRECISION,
    status          TEXT DEFAULT 'watching',
    days_since_zt   INTEGER DEFAULT 0,
    latest_date     TEXT,
    latest_close    DOUBLE PRECISION,
    pull_pct        DOUBLE PRECISION,
    vol_ratio       DOUBLE PRECISION,
    avg_vol_ratio   DOUBLE PRECISION,
    support_level   TEXT,
    entry_signal    TEXT,
    entry_score     DOUBLE PRECISION,
    entry_price     DOUBLE PRECISION,
    entry_stop      DOUBLE PRECISION,
    entry_confirm   TEXT,
    exit_date       TEXT,
    exit_reason     TEXT,
    meta_json       TEXT,
    created_at      TEXT,
    updated_at      TEXT,
    UNIQUE (code, zt_date)
);
CREATE TABLE track_daily (
    track_id        INTEGER NOT NULL,
    date            TEXT NOT NULL,
    day_index       INTEGER NOT NULL,
    open            DOUBLE PRECISION,
    high            DOUBLE PRECISION,
    low             DOUBLE PRECISION,
    close           DOUBLE PRECISION,
    volume          DOUBLE PRECISION,
    amount          DOUBLE PRECISION,
    turnover        DOUBLE PRECISION,
    pull_pct        DOUBLE PRECISION,
    vol_ratio       DOUBLE PRECISION,
    above_support   TEXT,
    lower_shadow    DOUBLE PRECISION,
    is_doji         INTEGER DEFAULT 0,
    is_staple       INTEGER DEFAULT 0,
    above_ma5       INTEGER DEFAULT 0,
    above_ma10      INTEGER DEFAULT 0,
    is_fib_window   INTEGER DEFAULT 0,
    PRIMARY KEY (track_id, date)
);
CREATE TABLE trade_calendar (
    cal_date    TEXT NOT NULL PRIMARY KEY,
    is_open     INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE diary (
    id          SERIAL PRIMARY KEY,
    date        TEXT NOT NULL UNIQUE,
    mood        TEXT,              -- 市场情绪: climax/ebb/ice/calm/warm/rally
    rating      INTEGER,           -- 操作评级 1-5
    market_note TEXT,              -- 市场环境回顾
    trade_note  TEXT,              -- 操作回顾
    reflect     TEXT,              -- 心得反思
    plan        TEXT,              -- 明日计划
    tags        TEXT,              -- 逗号分隔标签
    zt_count    INTEGER,           -- 冗余: 当日涨停数(自动填充)
    dt_count    INTEGER,           -- 冗余: 当日跌停数
    seal_rate   DOUBLE PRECISION,              -- 冗余: 炸板率
    total_amount DOUBLE PRECISION,             -- 冗余: 两市成交额(亿)
    created_at  TEXT,
    updated_at  TEXT
, profit_pct DOUBLE PRECISION);
CREATE TABLE portfolio (
	id SERIAL NOT NULL, 
	name VARCHAR NOT NULL, 
	capital DOUBLE PRECISION NOT NULL, 
	cash DOUBLE PRECISION NOT NULL, 
	realized DOUBLE PRECISION DEFAULT '0', 
	status VARCHAR DEFAULT 'active', 
	created_at VARCHAR, 
	updated_at VARCHAR, 
	PRIMARY KEY (id)
);
CREATE TABLE portfolio_position (
	id SERIAL NOT NULL, 
	portfolio_id INTEGER NOT NULL, 
	code VARCHAR NOT NULL, 
	name VARCHAR, 
	kind VARCHAR DEFAULT 'stock', 
	shares INTEGER NOT NULL, 
	avg_cost DOUBLE PRECISION NOT NULL, 
	last_price DOUBLE PRECISION, 
	last_date VARCHAR, 
	PRIMARY KEY (id), 
	CONSTRAINT uq_portfolio_position_pid_code UNIQUE (portfolio_id, code)
);
CREATE TABLE portfolio_trade (
	id SERIAL NOT NULL, 
	portfolio_id INTEGER NOT NULL, 
	code VARCHAR NOT NULL, 
	name VARCHAR, 
	side VARCHAR NOT NULL, 
	date VARCHAR NOT NULL, 
	price DOUBLE PRECISION NOT NULL, 
	shares INTEGER NOT NULL, 
	amount DOUBLE PRECISION NOT NULL, 
	fee DOUBLE PRECISION DEFAULT '0' NOT NULL, 
	pnl DOUBLE PRECISION, 
	created_at VARCHAR, 
	PRIMARY KEY (id)
);
CREATE TABLE portfolio_nav (
	portfolio_id INTEGER NOT NULL, 
	date VARCHAR NOT NULL, 
	nav DOUBLE PRECISION NOT NULL, 
	cash DOUBLE PRECISION, 
	position_value DOUBLE PRECISION, 
	PRIMARY KEY (portfolio_id, date)
);
-- sqlite_stat1 是 SQLite 内部统计表，不属于业务 schema，已从基线移除。
CREATE TABLE hot_rank_snapshot (
	snap_ts VARCHAR(64) NOT NULL, 
	source VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	rank INTEGER, 
	name VARCHAR(64), 
	rate VARCHAR(64), 
	pct DOUBLE PRECISION, 
	rank_chg INTEGER, 
	hot_rank_chg INTEGER, price DOUBLE PRECISION, 
	PRIMARY KEY (snap_ts, source, code)
);
CREATE TABLE watchlist (
	id SERIAL NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	kind VARCHAR(64) DEFAULT 'stock', 
	sort_order INTEGER DEFAULT 0, 
	alert_pct_up DOUBLE PRECISION, 
	alert_pct_down DOUBLE PRECISION, 
	alert_price DOUBLE PRECISION, 
	created_at VARCHAR(64), 
	updated_at VARCHAR(64), alert_price_down DOUBLE PRECISION, alert_ma INTEGER, alert_ma_dir TEXT DEFAULT 'both', add_price DOUBLE PRECISION, 
	PRIMARY KEY (id), 
	CONSTRAINT uq_watchlist_code UNIQUE (code)
);
CREATE TABLE yesterday_zt_perf (
	date VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	price DOUBLE PRECISION, 
	zt_price DOUBLE PRECISION, 
	change_pct DOUBLE PRECISION, 
	amount DOUBLE PRECISION, 
	turnover_rate DOUBLE PRECISION, 
	amplitude DOUBLE PRECISION, 
	open_ratio DOUBLE PRECISION, 
	yesterday_cont DOUBLE PRECISION, 
	sector VARCHAR(64), 
	zt_days INTEGER, 
	zt_count INTEGER, 
	PRIMARY KEY (date, code)
);
CREATE TABLE sector_fund_flow_cls (
	date VARCHAR(64) NOT NULL, 
	biz VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	index_price DOUBLE PRECISION, 
	pct DOUBLE PRECISION, 
	main_net DOUBLE PRECISION, 
	main_ratio DOUBLE PRECISION, 
	super_net DOUBLE PRECISION, 
	big_net DOUBLE PRECISION, 
	mid_net DOUBLE PRECISION, 
	small_net DOUBLE PRECISION, 
	net_5d DOUBLE PRECISION, 
	net_10d DOUBLE PRECISION, 
	PRIMARY KEY (date, biz, code)
);
CREATE TABLE strategy_pick_perf (
	signal_date VARCHAR(64) NOT NULL, 
	strategy VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	mode VARCHAR(64), 
	score DOUBLE PRECISION, 
	tradeable INTEGER, 
	cycle VARCHAR(64), 
	meta_json TEXT, 
	buy_date VARCHAR(64), 
	sell_date VARCHAR(64), 
	open_1 DOUBLE PRECISION, 
	close_1 DOUBLE PRECISION, 
	open_2 DOUBLE PRECISION, 
	close_2 DOUBLE PRECISION, 
	r_oo DOUBLE PRECISION, 
	r_oc DOUBLE PRECISION, 
	r_co DOUBLE PRECISION, 
	r_cc DOUBLE PRECISION, 
	status VARCHAR(64), 
	created_at VARCHAR(64), 
	updated_at VARCHAR(64), n_oo DOUBLE PRECISION, n_oc DOUBLE PRECISION, n_co DOUBLE PRECISION, n_cc DOUBLE PRECISION, untradable INTEGER, pending_reason VARCHAR(32), 
	PRIMARY KEY (signal_date, strategy, code)
);
CREATE TABLE pick_perf_snapshot (
	signal_date VARCHAR(64) NOT NULL, 
	strategy VARCHAR(64) NOT NULL, 
	cycle VARCHAR(64), 
	signal_count INTEGER, 
	tradeable_count INTEGER, 
	empty_reason TEXT, 
	env_json TEXT, 
	created_at VARCHAR(64), 
	updated_at VARCHAR(64), 
	PRIMARY KEY (signal_date, strategy)
);
CREATE TABLE kline_year_stat (
	year VARCHAR(8) NOT NULL, 
	dates INTEGER, 
	codes INTEGER, 
	rows INTEGER, 
	refreshed_at VARCHAR(32), 
	PRIMARY KEY (year)
);
CREATE TABLE kline_year_code_cnt (
	year VARCHAR(8) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	cnt INTEGER NOT NULL, 
	PRIMARY KEY (year, code)
);
CREATE INDEX idx_sector_biz_code_date ON sector_fund_flow(biz, code, date);
CREATE INDEX idx_daily_kline_date ON daily_kline(date);
CREATE INDEX idx_sector_biz_code_date_cls ON sector_fund_flow_cls (biz, code, date);
CREATE INDEX idx_pick_perf_signal_date ON strategy_pick_perf(signal_date);
CREATE INDEX idx_daily_kline_date_amount ON daily_kline(date, amount);
CREATE INDEX idx_pick_perf_code_date ON strategy_pick_perf(code, signal_date);
CREATE INDEX idx_pick_perf_list ON strategy_pick_perf(signal_date, strategy, score);
CREATE INDEX idx_hot_rank_code_ts ON hot_rank_snapshot(code, source, snap_ts);
CREATE INDEX idx_portfolio_trade_pid ON portfolio_trade(portfolio_id, id);
CREATE INDEX idx_watchlist_sort ON watchlist(sort_order, id);
CREATE INDEX idx_game_trade_session ON game_trade(session_id);
CREATE INDEX idx_track_pool_status ON track_pool(status);
CREATE TABLE ff_cyb_weight (
	weight_date VARCHAR(16) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	industry VARCHAR(64), 
	weight DOUBLE PRECISION, 
	rank INTEGER, 
	updated_at VARCHAR(32), 
	PRIMARY KEY (weight_date, code)
);
CREATE TABLE ff_amount_top (
	date VARCHAR(16) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	rank INTEGER, 
	price DOUBLE PRECISION, 
	pct DOUBLE PRECISION, 
	amount DOUBLE PRECISION, 
	total_mv DOUBLE PRECISION, 
	industry VARCHAR(64), 
	updated_at VARCHAR(32), 
	PRIMARY KEY (date, code)
);
CREATE TABLE stock_industry (
	code VARCHAR(64) NOT NULL, 
	industry VARCHAR(64), 
	updated_at VARCHAR(32), 
	PRIMARY KEY (code)
);
CREATE TABLE nt_stock_basic (
	ts_code VARCHAR(16) NOT NULL, 
	name VARCHAR(64), 
	PRIMARY KEY (ts_code)
);
CREATE TABLE nt_shareholders (
	id SERIAL NOT NULL, 
	ts_code VARCHAR(16) NOT NULL, 
	ann_date VARCHAR(16), 
	end_date VARCHAR(16) NOT NULL, 
	report_type VARCHAR(32) DEFAULT 'TOP10', 
	holder_name VARCHAR(128) NOT NULL, 
	hold_amount DOUBLE PRECISION, 
	hold_ratio DOUBLE PRECISION, 
	chg_amount DOUBLE PRECISION, 
	rank INTEGER, 
	PRIMARY KEY (id), 
	CONSTRAINT uq_nt_holder_date_rpt UNIQUE (ts_code, holder_name, end_date, report_type)
);
CREATE UNIQUE INDEX idx_nt_holder_unique ON nt_shareholders (ts_code, holder_name, end_date, report_type);
CREATE INDEX idx_nt_holder_code ON nt_shareholders (ts_code);
CREATE INDEX idx_nt_holder_end ON nt_shareholders (end_date);
CREATE INDEX idx_nt_holder_rpt ON nt_shareholders (report_type);
CREATE TABLE nt_market_data (
	ts_code VARCHAR(16) NOT NULL, 
	trade_date VARCHAR(16) NOT NULL, 
	open DOUBLE PRECISION, 
	close DOUBLE PRECISION, 
	high DOUBLE PRECISION, 
	low DOUBLE PRECISION, 
	volume DOUBLE PRECISION, 
	amount DOUBLE PRECISION, 
	CONSTRAINT uq_nt_market_code_date UNIQUE (ts_code, trade_date)
);
CREATE INDEX idx_nt_mkt_code_date ON nt_market_data (ts_code, trade_date);
CREATE TABLE nt_stock_fundamentals (
	ts_code VARCHAR(16) NOT NULL, 
	curr_price DOUBLE PRECISION, 
	total_mv DOUBLE PRECISION, 
	pe_ttm DOUBLE PRECISION, 
	pe_dyn DOUBLE PRECISION, 
	pb DOUBLE PRECISION, 
	roe DOUBLE PRECISION, 
	revenue_growth DOUBLE PRECISION, 
	net_profit_growth DOUBLE PRECISION, 
	gross_margin DOUBLE PRECISION, 
	net_margin DOUBLE PRECISION, 
	div_rate DOUBLE PRECISION, 
	update_date VARCHAR(16), 
	PRIMARY KEY (ts_code)
);
CREATE TABLE nt_positions_analysis (
	id SERIAL NOT NULL, 
	ts_code VARCHAR(16) NOT NULL, 
	holder_name VARCHAR(128) NOT NULL, 
	period_end VARCHAR(16) NOT NULL, 
	hold_amount DOUBLE PRECISION, 
	est_cost DOUBLE PRECISION, 
	est_cost_opt DOUBLE PRECISION, 
	est_cost_con DOUBLE PRECISION, 
	cost_source VARCHAR(32), 
	confidence VARCHAR(8), 
	curr_price DOUBLE PRECISION, 
	profit_rate DOUBLE PRECISION, 
	profit_rate_opt DOUBLE PRECISION, 
	profit_rate_con DOUBLE PRECISION, 
	status VARCHAR(32), 
	first_buy_date VARCHAR(16), 
	change_analysis TEXT, 
	is_latest INTEGER DEFAULT '0', 
	update_time VARCHAR(32), 
	PRIMARY KEY (id)
);
CREATE INDEX idx_nt_pos_holder ON nt_positions_analysis (holder_name);
CREATE INDEX idx_nt_pos_conf ON nt_positions_analysis (confidence);
CREATE INDEX idx_nt_pos_latest ON nt_positions_analysis (is_latest);
CREATE INDEX idx_nt_pos_code ON nt_positions_analysis (ts_code);
CREATE TABLE nt_corporate_actions (
	ts_code VARCHAR(16) NOT NULL, 
	ex_date VARCHAR(16) NOT NULL, 
	bonus_ratio DOUBLE PRECISION, 
	transfer_ratio DOUBLE PRECISION, 
	cash_dividend DOUBLE PRECISION, 
	rights_ratio DOUBLE PRECISION, 
	rights_price DOUBLE PRECISION, 
	ann_date VARCHAR(16), 
	CONSTRAINT uq_ca_code_date UNIQUE (ts_code, ex_date)
);
CREATE INDEX idx_ca_code ON nt_corporate_actions (ts_code);
CREATE TABLE nt_history_cost (
	ts_code VARCHAR(16) NOT NULL, 
	holder_name VARCHAR(128) NOT NULL, 
	hist_cost DOUBLE PRECISION, 
	total_invest DOUBLE PRECISION, 
	total_shares DOUBLE PRECISION, 
	first_buy_date VARCHAR(16), 
	calc_date VARCHAR(32), 
	CONSTRAINT uq_nt_hist_cost_key UNIQUE (ts_code, holder_name)
);
CREATE INDEX idx_nt_hist_code ON nt_history_cost (ts_code);
CREATE TABLE bank_rsi_daily (
	ts_code VARCHAR(16) NOT NULL, 
	trade_date VARCHAR(16) NOT NULL, 
	close DOUBLE PRECISION, 
	open DOUBLE PRECISION, 
	rsi DOUBLE PRECISION, 
	price_change DOUBLE PRECISION, 
	rsi_change DOUBLE PRECISION, 
	trend_status VARCHAR(16), 
	name VARCHAR(64), 
	CONSTRAINT uq_rsi_code_date UNIQUE (ts_code, trade_date)
);
CREATE INDEX idx_rsi_code_date ON bank_rsi_daily (ts_code, trade_date);
CREATE TABLE watchlist_group (
	id SERIAL NOT NULL, 
	name VARCHAR(64) NOT NULL, 
	sort_order INTEGER DEFAULT 0, 
	created_at VARCHAR(64), 
	updated_at VARCHAR(64), 
	PRIMARY KEY (id)
);
CREATE TABLE watchlist_group_item (
	id SERIAL NOT NULL, 
	group_id INTEGER NOT NULL, 
	watchlist_id INTEGER NOT NULL, 
	sort_order INTEGER DEFAULT 0, 
	created_at VARCHAR(64), 
	PRIMARY KEY (id), 
	CONSTRAINT uq_watchlist_group_item UNIQUE (group_id, watchlist_id)
);
CREATE INDEX idx_watchlist_group_item_watchlist ON watchlist_group_item (watchlist_id);
CREATE INDEX idx_watchlist_group_item_group ON watchlist_group_item (group_id);
CREATE TABLE users (
	id SERIAL NOT NULL, 
	username VARCHAR(64) NOT NULL, 
	email VARCHAR(128) NOT NULL, 
	password_hash VARCHAR(256) NOT NULL, 
	role VARCHAR(32) DEFAULT 'viewer', 
	status VARCHAR(16) DEFAULT 'active', 
	display_name VARCHAR(64), 
	is_builtin INTEGER DEFAULT '0', 
	last_login_at VARCHAR(64), 
	created_at VARCHAR(64), 
	updated_at VARCHAR(64), 
	PRIMARY KEY (id), 
	CONSTRAINT uq_users_username UNIQUE (username), 
	CONSTRAINT uq_users_email UNIQUE (email)
);
CREATE TABLE auth_session (
	token_hash VARCHAR(64) NOT NULL, 
	user_id INTEGER NOT NULL, 
	expires_at VARCHAR(64) NOT NULL, 
	created_at VARCHAR(64), 
	PRIMARY KEY (token_hash)
);
CREATE INDEX idx_auth_session_user ON auth_session (user_id);
CREATE TABLE call_auction_snapshot (
	date VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	price DOUBLE PRECISION, 
	pre_close DOUBLE PRECISION, 
	gap_pct DOUBLE PRECISION, 
	vol DOUBLE PRECISION, 
	amount DOUBLE PRECISION, 
	turnover DOUBLE PRECISION, 
	volume_ratio DOUBLE PRECISION, 
	captured_at VARCHAR(64), float_mv DOUBLE PRECISION, free_float_mv DOUBLE PRECISION, 
	PRIMARY KEY (date, code)
);
CREATE INDEX idx_call_auction_code_date ON call_auction_snapshot (code, date);
CREATE TABLE cb_volume_pool (
	date VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	market INTEGER, 
	stock_code VARCHAR(64), 
	stock_name VARCHAR(64), 
	stock_market INTEGER, 
	price DOUBLE PRECISION, 
	pct DOUBLE PRECISION, 
	amount DOUBLE PRECISION, 
	volume DOUBLE PRECISION, 
	ratio DOUBLE PRECISION, 
	PRIMARY KEY (date, code)
);
CREATE INDEX idx_cb_volume_code_date ON cb_volume_pool (code, date);
CREATE TABLE cls_industry_board_snapshot (
	snap_ts VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	pct DOUBLE PRECISION, 
	main_net DOUBLE PRECISION, 
	up_count INTEGER, 
	down_count INTEGER, 
	limit_up_num INTEGER, 
	limit_down_num INTEGER, 
	leader_code VARCHAR(64), 
	leader_name VARCHAR(64), 
	leader_pct DOUBLE PRECISION, 
	PRIMARY KEY (snap_ts, code)
);
CREATE INDEX idx_cls_industry_snap_ts ON cls_industry_board_snapshot (snap_ts);
