-- 0001_baseline.sql
-- 原 Python 项目数据库结构基线（仅 schema，不含数据）。
-- 来源：fight-for-stock/backend/data/stock.db（SQLite）
-- 生成日期：2026-12-21

CREATE TABLE limit_up_pool (
    date         TEXT NOT NULL,
    code         TEXT NOT NULL,
    name         TEXT,
    pct          REAL,
    price        REAL,
    amount       REAL,       -- 成交额(元)
    float_mv     REAL,       -- 流通市值(元)
    total_mv     REAL,       -- 总市值(元)
    turnover     REAL,       -- 换手率(%)
    seal_amt     REAL,       -- 封板资金(元)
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
    pct          REAL,
    price        REAL,
    limit_price  REAL,
    amount       REAL,
    float_mv     REAL,
    total_mv     REAL,
    turnover     REAL,
    first_seal   TEXT,
    break_count  INTEGER,
    amplitude    REAL,
    industry     TEXT,
    PRIMARY KEY (date, code)
);
CREATE TABLE limit_down_pool (
    date         TEXT NOT NULL,
    code         TEXT NOT NULL,
    name         TEXT,
    pct          REAL,
    price        REAL,
    amount       REAL,
    float_mv     REAL,
    total_mv     REAL,
    turnover     REAL,
    seal_amt     REAL,
    seal_time    TEXT,
    break_count  INTEGER,
    industry     TEXT,
    PRIMARY KEY (date, code)
);
CREATE TABLE daily_kline (
    code    TEXT NOT NULL,
    date    TEXT NOT NULL,
    open    REAL,
    close   REAL,
    high    REAL,
    low     REAL,
    volume  REAL,       -- 手
    turnover REAL,      -- 换手率(小数, 0.0322 即 3.22%)
    amount  REAL,       -- 成交额(元)
    PRIMARY KEY (code, date)
);
CREATE TABLE backtest_runs (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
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
    sh_amount    REAL,      -- 沪市成交额(亿元)
    sz_amount    REAL,      -- 深市成交额(亿元)
    total_amount REAL       -- 两市合计(亿元)
);
CREATE TABLE market_snapshot (
    date      TEXT NOT NULL,
    code      TEXT NOT NULL,
    name      TEXT,
    price     REAL,         -- 收盘价
    pct       REAL,         -- 涨跌幅(%)
    amount    REAL,         -- 成交额(元)
    volume    REAL,         -- 成交量(手)
    turnover  REAL,         -- 换手率(%)
    float_mv  REAL,         -- 流通市值(元)
    total_mv  REAL,         -- 总市值(元)
    amplitude REAL,         -- 振幅(%)
    PRIMARY KEY (date, code)
);
CREATE TABLE stock_list (
    code    TEXT PRIMARY KEY,   -- 6位代码
    name    TEXT,
    market  TEXT,               -- sh / sz / bj
    updated TEXT
);
CREATE TABLE game_session (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    code          TEXT NOT NULL,
    name          TEXT,
    capital       REAL,             -- 初始资金
    days          INTEGER,          -- 本轮交易日数
    day_index     INTEGER,          -- 当前已决策的天数
    position      INTEGER,          -- 持仓股数(整百)
    cash          REAL,             -- 可用资金
    cost_basis    REAL,             -- 当前持仓成本(含费用)
    status        TEXT,             -- active / finished
    start_date    TEXT,
    end_date      TEXT,             -- 本轮最后一根K线日期
    final_assets  REAL,
    final_ret_pct REAL,
    metrics_json  TEXT,             -- 胜率/交易数/最大回撤等
    created_at    TEXT,
    finished_at   TEXT
, mode TEXT DEFAULT 'daily', blind INTEGER DEFAULT 1, warm_start INTEGER DEFAULT 20, style TEXT DEFAULT 'verdict');
CREATE TABLE game_step (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id INTEGER NOT NULL,
    day        INTEGER NOT NULL,   -- 0 起
    date       TEXT,
    close      REAL,
    action     TEXT,               -- init / buy / sell / hold / settle
    position   INTEGER,
    cash       REAL,
    assets     REAL,               -- 持仓市值+现金
    realized   REAL, predict TEXT, hit INTEGER,               -- 累计已实现盈亏
    UNIQUE (session_id, day)
);
CREATE TABLE game_trade (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id  INTEGER NOT NULL,
    buy_date    TEXT,
    sell_date   TEXT,
    buy_price   REAL,
    sell_price  REAL,
    shares      INTEGER,
    pnl         REAL,              -- 已实现盈亏(含费用)
    pnl_pct     REAL               -- 相对成本的收益率%
);
CREATE TABLE game_bar (
    session_id  INTEGER NOT NULL,
    day         INTEGER NOT NULL,  -- 0 起
    date        TEXT,
    open        REAL,
    high        REAL,
    low         REAL,
    close       REAL,
    volume      REAL,
    amount      REAL,
    PRIMARY KEY (session_id, day)
);
CREATE TABLE sector_fund_flow (
    date       TEXT NOT NULL,       -- 交易日(YYYYMMDD)
    biz        TEXT NOT NULL,       -- industry 行业板块 / concept 概念板块
    code       TEXT NOT NULL,       -- 东财板块代码 BKxxxx
    name       TEXT,                -- 板块名称
    index_price REAL,               -- 板块指数点位
    pct        REAL,                -- 板块当日涨跌幅(%)
    main_net   REAL,                -- 当日主力净流入(元)
    main_ratio REAL,                -- 当日主力净占比(%)
    super_net  REAL,                -- 超大单净额(元)
    big_net    REAL,                -- 大单净额(元)
    mid_net    REAL,                -- 中单净额(元)
    small_net  REAL,                -- 小单净额(元)
    net_5d     REAL,                -- 5日主力净额(东财口径)
    net_10d    REAL,                -- 10日主力净额(东财口径)
    PRIMARY KEY (date, biz, code)
);
CREATE TABLE track_pool (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    code            TEXT NOT NULL,
    name            TEXT,
    zt_date         TEXT NOT NULL,
    zt_close        REAL,
    zt_open         REAL,
    zt_low          REAL,
    zt_volume       REAL,
    zt_amount       REAL,
    zt_turnover     REAL,
    zt_consecutive  INTEGER,
    zt_first_seal   TEXT,
    zt_break_count  INTEGER,
    zt_industry     TEXT,
    support_close   REAL,
    support_half    REAL,
    support_open    REAL,
    support_low     REAL,
    status          TEXT DEFAULT 'watching',
    days_since_zt   INTEGER DEFAULT 0,
    latest_date     TEXT,
    latest_close    REAL,
    pull_pct        REAL,
    vol_ratio       REAL,
    avg_vol_ratio   REAL,
    support_level   TEXT,
    entry_signal    TEXT,
    entry_score     REAL,
    entry_price     REAL,
    entry_stop      REAL,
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
    open            REAL,
    high            REAL,
    low             REAL,
    close           REAL,
    volume          REAL,
    amount          REAL,
    turnover        REAL,
    pull_pct        REAL,
    vol_ratio       REAL,
    above_support   TEXT,
    lower_shadow    REAL,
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
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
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
    seal_rate   REAL,              -- 冗余: 炸板率
    total_amount REAL,             -- 冗余: 两市成交额(亿)
    created_at  TEXT,
    updated_at  TEXT
, profit_pct REAL);
CREATE TABLE portfolio (
	id INTEGER NOT NULL, 
	name VARCHAR NOT NULL, 
	capital FLOAT NOT NULL, 
	cash FLOAT NOT NULL, 
	realized FLOAT DEFAULT '0', 
	status VARCHAR DEFAULT 'active', 
	created_at VARCHAR, 
	updated_at VARCHAR, 
	PRIMARY KEY (id)
);
CREATE TABLE portfolio_position (
	id INTEGER NOT NULL, 
	portfolio_id INTEGER NOT NULL, 
	code VARCHAR NOT NULL, 
	name VARCHAR, 
	kind VARCHAR DEFAULT 'stock', 
	shares INTEGER NOT NULL, 
	avg_cost FLOAT NOT NULL, 
	last_price FLOAT, 
	last_date VARCHAR, 
	PRIMARY KEY (id), 
	CONSTRAINT uq_portfolio_position_pid_code UNIQUE (portfolio_id, code)
);
CREATE TABLE portfolio_trade (
	id INTEGER NOT NULL, 
	portfolio_id INTEGER NOT NULL, 
	code VARCHAR NOT NULL, 
	name VARCHAR, 
	side VARCHAR NOT NULL, 
	date VARCHAR NOT NULL, 
	price FLOAT NOT NULL, 
	shares INTEGER NOT NULL, 
	amount FLOAT NOT NULL, 
	fee FLOAT DEFAULT '0' NOT NULL, 
	pnl FLOAT, 
	created_at VARCHAR, 
	PRIMARY KEY (id)
);
CREATE TABLE portfolio_nav (
	portfolio_id INTEGER NOT NULL, 
	date VARCHAR NOT NULL, 
	nav FLOAT NOT NULL, 
	cash FLOAT, 
	position_value FLOAT, 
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
	pct FLOAT, 
	rank_chg INTEGER, 
	hot_rank_chg INTEGER, price REAL, 
	PRIMARY KEY (snap_ts, source, code)
);
CREATE TABLE watchlist (
	id INTEGER NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	kind VARCHAR(64) DEFAULT 'stock', 
	sort_order INTEGER DEFAULT 0, 
	alert_pct_up FLOAT, 
	alert_pct_down FLOAT, 
	alert_price FLOAT, 
	created_at VARCHAR(64), 
	updated_at VARCHAR(64), alert_price_down REAL, alert_ma INTEGER, alert_ma_dir TEXT DEFAULT 'both', add_price REAL, 
	PRIMARY KEY (id), 
	CONSTRAINT uq_watchlist_code UNIQUE (code)
);
CREATE TABLE yesterday_zt_perf (
	date VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	price FLOAT, 
	zt_price FLOAT, 
	change_pct FLOAT, 
	amount FLOAT, 
	turnover_rate FLOAT, 
	amplitude FLOAT, 
	open_ratio FLOAT, 
	yesterday_cont FLOAT, 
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
	index_price FLOAT, 
	pct FLOAT, 
	main_net FLOAT, 
	main_ratio FLOAT, 
	super_net FLOAT, 
	big_net FLOAT, 
	mid_net FLOAT, 
	small_net FLOAT, 
	net_5d FLOAT, 
	net_10d FLOAT, 
	PRIMARY KEY (date, biz, code)
);
CREATE TABLE strategy_pick_perf (
	signal_date VARCHAR(64) NOT NULL, 
	strategy VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	mode VARCHAR(64), 
	score FLOAT, 
	tradeable INTEGER, 
	cycle VARCHAR(64), 
	meta_json TEXT, 
	buy_date VARCHAR(64), 
	sell_date VARCHAR(64), 
	open_1 FLOAT, 
	close_1 FLOAT, 
	open_2 FLOAT, 
	close_2 FLOAT, 
	r_oo FLOAT, 
	r_oc FLOAT, 
	r_co FLOAT, 
	r_cc FLOAT, 
	status VARCHAR(64), 
	created_at VARCHAR(64), 
	updated_at VARCHAR(64), n_oo REAL, n_oc REAL, n_co REAL, n_cc REAL, untradable INTEGER, pending_reason VARCHAR(32), 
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
	weight FLOAT, 
	rank INTEGER, 
	updated_at VARCHAR(32), 
	PRIMARY KEY (weight_date, code)
);
CREATE TABLE ff_amount_top (
	date VARCHAR(16) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	rank INTEGER, 
	price FLOAT, 
	pct FLOAT, 
	amount FLOAT, 
	total_mv FLOAT, 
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
	id INTEGER NOT NULL, 
	ts_code VARCHAR(16) NOT NULL, 
	ann_date VARCHAR(16), 
	end_date VARCHAR(16) NOT NULL, 
	report_type VARCHAR(32) DEFAULT 'TOP10', 
	holder_name VARCHAR(128) NOT NULL, 
	hold_amount FLOAT, 
	hold_ratio FLOAT, 
	chg_amount FLOAT, 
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
	open FLOAT, 
	close FLOAT, 
	high FLOAT, 
	low FLOAT, 
	volume FLOAT, 
	amount FLOAT, 
	CONSTRAINT uq_nt_market_code_date UNIQUE (ts_code, trade_date)
);
CREATE INDEX idx_nt_mkt_code_date ON nt_market_data (ts_code, trade_date);
CREATE TABLE nt_stock_fundamentals (
	ts_code VARCHAR(16) NOT NULL, 
	curr_price FLOAT, 
	total_mv FLOAT, 
	pe_ttm FLOAT, 
	pe_dyn FLOAT, 
	pb FLOAT, 
	roe FLOAT, 
	revenue_growth FLOAT, 
	net_profit_growth FLOAT, 
	gross_margin FLOAT, 
	net_margin FLOAT, 
	div_rate FLOAT, 
	update_date VARCHAR(16), 
	PRIMARY KEY (ts_code)
);
CREATE TABLE nt_positions_analysis (
	id INTEGER NOT NULL, 
	ts_code VARCHAR(16) NOT NULL, 
	holder_name VARCHAR(128) NOT NULL, 
	period_end VARCHAR(16) NOT NULL, 
	hold_amount FLOAT, 
	est_cost FLOAT, 
	est_cost_opt FLOAT, 
	est_cost_con FLOAT, 
	cost_source VARCHAR(32), 
	confidence VARCHAR(8), 
	curr_price FLOAT, 
	profit_rate FLOAT, 
	profit_rate_opt FLOAT, 
	profit_rate_con FLOAT, 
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
	bonus_ratio FLOAT, 
	transfer_ratio FLOAT, 
	cash_dividend FLOAT, 
	rights_ratio FLOAT, 
	rights_price FLOAT, 
	ann_date VARCHAR(16), 
	CONSTRAINT uq_ca_code_date UNIQUE (ts_code, ex_date)
);
CREATE INDEX idx_ca_code ON nt_corporate_actions (ts_code);
CREATE TABLE nt_history_cost (
	ts_code VARCHAR(16) NOT NULL, 
	holder_name VARCHAR(128) NOT NULL, 
	hist_cost FLOAT, 
	total_invest FLOAT, 
	total_shares FLOAT, 
	first_buy_date VARCHAR(16), 
	calc_date VARCHAR(32), 
	CONSTRAINT uq_nt_hist_cost_key UNIQUE (ts_code, holder_name)
);
CREATE INDEX idx_nt_hist_code ON nt_history_cost (ts_code);
CREATE TABLE bank_rsi_daily (
	ts_code VARCHAR(16) NOT NULL, 
	trade_date VARCHAR(16) NOT NULL, 
	close FLOAT, 
	open FLOAT, 
	rsi FLOAT, 
	price_change FLOAT, 
	rsi_change FLOAT, 
	trend_status VARCHAR(16), 
	name VARCHAR(64), 
	CONSTRAINT uq_rsi_code_date UNIQUE (ts_code, trade_date)
);
CREATE INDEX idx_rsi_code_date ON bank_rsi_daily (ts_code, trade_date);
CREATE TABLE watchlist_group (
	id INTEGER NOT NULL, 
	name VARCHAR(64) NOT NULL, 
	sort_order INTEGER DEFAULT 0, 
	created_at VARCHAR(64), 
	updated_at VARCHAR(64), 
	PRIMARY KEY (id)
);
CREATE TABLE watchlist_group_item (
	id INTEGER NOT NULL, 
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
	id INTEGER NOT NULL, 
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
	price FLOAT, 
	pre_close FLOAT, 
	gap_pct FLOAT, 
	vol FLOAT, 
	amount FLOAT, 
	turnover FLOAT, 
	volume_ratio FLOAT, 
	captured_at VARCHAR(64), float_mv REAL, free_float_mv REAL, 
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
	price FLOAT, 
	pct FLOAT, 
	amount FLOAT, 
	volume FLOAT, 
	ratio FLOAT, 
	PRIMARY KEY (date, code)
);
CREATE INDEX idx_cb_volume_code_date ON cb_volume_pool (code, date);
CREATE TABLE cls_industry_board_snapshot (
	snap_ts VARCHAR(64) NOT NULL, 
	code VARCHAR(64) NOT NULL, 
	name VARCHAR(64), 
	pct FLOAT, 
	main_net FLOAT, 
	up_count INTEGER, 
	down_count INTEGER, 
	limit_up_num INTEGER, 
	limit_down_num INTEGER, 
	leader_code VARCHAR(64), 
	leader_name VARCHAR(64), 
	leader_pct FLOAT, 
	PRIMARY KEY (snap_ts, code)
);
CREATE INDEX idx_cls_industry_snap_ts ON cls_industry_board_snapshot (snap_ts);
