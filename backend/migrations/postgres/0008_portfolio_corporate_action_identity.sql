-- 008: 修正 PostgreSQL 上 portfolio_corporate_action.id 未绑定自增序列的问题（0005 建表遗漏）。
CREATE SEQUENCE IF NOT EXISTS portfolio_corporate_action_id_seq;
ALTER TABLE portfolio_corporate_action
    ALTER COLUMN id SET DEFAULT nextval('portfolio_corporate_action_id_seq');
ALTER SEQUENCE portfolio_corporate_action_id_seq OWNED BY portfolio_corporate_action.id;
SELECT setval('portfolio_corporate_action_id_seq',
              COALESCE((SELECT MAX(id) FROM portfolio_corporate_action), 0) + 1,
              false);
