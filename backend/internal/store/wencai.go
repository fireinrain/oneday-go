package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// WencaiFavorite 是用户收藏的问财问句。
type WencaiFavorite struct {
	ID           int64
	UserID       int64
	Question     string
	QueryType    string
	QuestionHash string
	Note         string
	CreatedAt    string
}

// WencaiSubscription 是一个问财策略订阅（固定问句，盘后自动运行）。
type WencaiSubscription struct {
	ID           int64
	UserID       int64
	Name         string
	Question     string
	QueryType    string
	QuestionHash string
	Enabled      bool
	LastRunDate  string
	LastStatus   string
	LastMessage  string
	LastRowCount int64
	CreatedAt    string
	UpdatedAt    string
}

// WencaiSubscriptionRun 是订阅某一天的运行记录（同一订阅同一天只保留一条，重跑覆盖）。
type WencaiSubscriptionRun struct {
	ID             int64
	SubscriptionID int64
	TradeDate      string
	Question       string
	QueryType      string
	Status         string
	RowCount       int64
	PickedCount    int
	Attempts       int
	Message        string
	StartedAt      string
	FinishedAt     string
}

// WencaiSubscriptionPick 是订阅某次运行选出的股票快照。
type WencaiSubscriptionPick struct {
	ID             int64
	RunID          int64
	SubscriptionID int64
	TradeDate      string
	Code           string
	Name           string
	PickPrice      *float64
	ChangePct      *float64
	ExtraJSON      string
	CreatedAt      string
}

func (s *Store) wencaiNow() string {
	return s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
}

func scanWencaiFavorite(sc interface{ Scan(...any) error }) (WencaiFavorite, error) {
	var f WencaiFavorite
	var note sql.NullString
	err := sc.Scan(&f.ID, &f.UserID, &f.Question, &f.QueryType, &f.QuestionHash, &note, &f.CreatedAt)
	f.Note = note.String
	return f, err
}

// ListWencaiFavorites 返回某用户收藏的问句（新 → 旧）。
func (s *Store) ListWencaiFavorites(ctx context.Context, userID int64) ([]WencaiFavorite, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, user_id, question, query_type, question_hash, note, created_at
		 FROM wencai_favorite WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WencaiFavorite{}
	for rows.Next() {
		f, err := scanWencaiFavorite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetWencaiFavoriteByHash 查询某用户是否已收藏同一问句；不存在返回 nil, nil。
func (s *Store) GetWencaiFavoriteByHash(ctx context.Context, userID int64, hash string) (*WencaiFavorite, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, user_id, question, query_type, question_hash, note, created_at
		 FROM wencai_favorite WHERE user_id = ? AND question_hash = ?`, userID, hash)
	f, err := scanWencaiFavorite(row)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &f, nil
}

// AddWencaiFavorite 插入收藏（已存在同一问句时幂等返回原记录）。
func (s *Store) AddWencaiFavorite(ctx context.Context, userID int64, question, queryType, hash, note string) (WencaiFavorite, error) {
	now := s.wencaiNow()
	conflict := []string{"user_id", "question_hash"}
	suffix := s.Dialect().UpsertSuffix(conflict, nil)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO wencai_favorite (user_id, question, query_type, question_hash, note, created_at)
		 VALUES (?, ?, ?, ?, ?, ?) `+suffix,
		userID, question, queryType, hash, note, now)
	if err != nil {
		return WencaiFavorite{}, err
	}
	got, err := s.GetWencaiFavoriteByHash(ctx, userID, hash)
	if err != nil {
		return WencaiFavorite{}, err
	}
	if got == nil {
		return WencaiFavorite{}, sql.ErrNoRows
	}
	return *got, nil
}

// DeleteWencaiFavorite 删除某用户的一条收藏；返回是否实际删除。
func (s *Store) DeleteWencaiFavorite(ctx context.Context, userID, id int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM wencai_favorite WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func scanWencaiSubscription(sc interface{ Scan(...any) error }) (WencaiSubscription, error) {
	var sub WencaiSubscription
	var enabled int
	var lastRunDate, lastStatus, lastMessage sql.NullString
	var lastRowCount sql.NullInt64
	err := sc.Scan(&sub.ID, &sub.UserID, &sub.Name, &sub.Question, &sub.QueryType, &sub.QuestionHash,
		&enabled, &lastRunDate, &lastStatus, &lastMessage, &lastRowCount, &sub.CreatedAt, &sub.UpdatedAt)
	sub.Enabled = enabled == 1
	sub.LastRunDate = lastRunDate.String
	sub.LastStatus = lastStatus.String
	sub.LastMessage = lastMessage.String
	sub.LastRowCount = lastRowCount.Int64
	return sub, err
}

const wencaiSubCols = `id, user_id, name, question, query_type, question_hash, enabled,
	last_run_date, last_status, last_message, last_row_count, created_at, updated_at`

// ListWencaiSubscriptions 返回某用户的全部策略订阅（新 → 旧）。
func (s *Store) ListWencaiSubscriptions(ctx context.Context, userID int64) ([]WencaiSubscription, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+wencaiSubCols+` FROM wencai_subscription WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanWencaiSubscriptions(rows)
}

// ListEnabledWencaiSubscriptions 返回所有启用的策略订阅（按 id 升序，供盘后任务逐个运行）。
func (s *Store) ListEnabledWencaiSubscriptions(ctx context.Context) ([]WencaiSubscription, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+wencaiSubCols+` FROM wencai_subscription WHERE enabled = 1 ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanWencaiSubscriptions(rows)
}

func scanWencaiSubscriptions(rows *sql.Rows) ([]WencaiSubscription, error) {
	out := []WencaiSubscription{}
	for rows.Next() {
		sub, err := scanWencaiSubscription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// GetWencaiSubscription 按 id 查询订阅；不存在返回 nil, nil。
func (s *Store) GetWencaiSubscription(ctx context.Context, id int64) (*WencaiSubscription, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+wencaiSubCols+` FROM wencai_subscription WHERE id = ?`, id)
	sub, err := scanWencaiSubscription(row)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &sub, nil
}

// GetWencaiSubscriptionByHash 查询某用户是否已订阅同一问句；不存在返回 nil, nil。
func (s *Store) GetWencaiSubscriptionByHash(ctx context.Context, userID int64, hash string) (*WencaiSubscription, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+wencaiSubCols+` FROM wencai_subscription WHERE user_id = ? AND question_hash = ?`, userID, hash)
	sub, err := scanWencaiSubscription(row)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &sub, nil
}

// CreateWencaiSubscription 创建订阅并回填 id。
func (s *Store) CreateWencaiSubscription(ctx context.Context, sub WencaiSubscription) (WencaiSubscription, error) {
	now := s.wencaiNow()
	if sub.CreatedAt == "" {
		sub.CreatedAt = now
	}
	if sub.UpdatedAt == "" {
		sub.UpdatedAt = now
	}
	enabled := 0
	if sub.Enabled {
		enabled = 1
	}
	id, err := s.insertID(ctx, s.db,
		`INSERT INTO wencai_subscription
		 (user_id, name, question, query_type, question_hash, enabled, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sub.UserID, sub.Name, sub.Question, sub.QueryType, sub.QuestionHash, enabled, sub.CreatedAt, sub.UpdatedAt)
	if err != nil {
		return WencaiSubscription{}, err
	}
	sub.ID = id
	return sub, nil
}

// UpdateWencaiSubscription 更新订阅的基础信息；resetLast 为 true 时清空最近运行状态（问句已变更）。
func (s *Store) UpdateWencaiSubscription(ctx context.Context, id int64, name, question, queryType, hash string,
	enabled bool, resetLast bool, updatedAt string) (bool, error) {
	if updatedAt == "" {
		updatedAt = s.wencaiNow()
	}
	en := 0
	if enabled {
		en = 1
	}
	q := `UPDATE wencai_subscription SET name = ?, question = ?, query_type = ?, question_hash = ?,
		enabled = ?, updated_at = ?`
	args := []any{name, question, queryType, hash, en, updatedAt}
	if resetLast {
		q += `, last_run_date = NULL, last_status = NULL, last_message = NULL, last_row_count = 0`
	}
	q += ` WHERE id = ?`
	args = append(args, id)
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DeleteWencaiSubscription 删除订阅及其运行记录、选股快照（事务）。
func (s *Store) DeleteWencaiSubscription(ctx context.Context, id int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM wencai_subscription_pick WHERE subscription_id = ?`, id); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM wencai_subscription_run WHERE subscription_id = ?`, id); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM wencai_subscription WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n > 0, nil
}

const wencaiRunCols = `id, subscription_id, trade_date, question, query_type, status,
	row_count, picked_count, attempts, message, started_at, finished_at`

func scanWencaiRun(sc interface{ Scan(...any) error }) (WencaiSubscriptionRun, error) {
	var r WencaiSubscriptionRun
	var message, startedAt, finishedAt sql.NullString
	err := sc.Scan(&r.ID, &r.SubscriptionID, &r.TradeDate, &r.Question, &r.QueryType, &r.Status,
		&r.RowCount, &r.PickedCount, &r.Attempts, &message, &startedAt, &finishedAt)
	r.Message = message.String
	r.StartedAt = startedAt.String
	r.FinishedAt = finishedAt.String
	return r, err
}

// GetWencaiSubscriptionRunByDate 查询某订阅某交易日的运行记录；不存在返回 nil, nil。
func (s *Store) GetWencaiSubscriptionRunByDate(ctx context.Context, subscriptionID int64, tradeDate string) (*WencaiSubscriptionRun, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+wencaiRunCols+` FROM wencai_subscription_run WHERE subscription_id = ? AND trade_date = ?`,
		subscriptionID, tradeDate)
	r, err := scanWencaiRun(row)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

// GetWencaiSubscriptionRun 按 id 查询某订阅的运行记录；不存在返回 nil, nil。
func (s *Store) GetWencaiSubscriptionRun(ctx context.Context, subscriptionID, runID int64) (*WencaiSubscriptionRun, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+wencaiRunCols+` FROM wencai_subscription_run WHERE id = ? AND subscription_id = ?`,
		runID, subscriptionID)
	r, err := scanWencaiRun(row)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

// ListWencaiSubscriptionRuns 返回某订阅的运行记录（新 → 旧），limit <= 0 时默认 60。
func (s *Store) ListWencaiSubscriptionRuns(ctx context.Context, subscriptionID int64, limit int) ([]WencaiSubscriptionRun, error) {
	if limit <= 0 {
		limit = 60
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+wencaiRunCols+` FROM wencai_subscription_run
		 WHERE subscription_id = ? ORDER BY trade_date DESC, id DESC LIMIT ?`, subscriptionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WencaiSubscriptionRun{}
	for rows.Next() {
		r, err := scanWencaiRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveWencaiSubscriptionRun 保存一次订阅运行（同一订阅同一天覆盖旧记录与旧选股快照），
// 并同步更新订阅的最近运行字段。返回 run id。
func (s *Store) SaveWencaiSubscriptionRun(ctx context.Context, run WencaiSubscriptionRun, picks []WencaiSubscriptionPick) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.wencaiNow()

	var existingID int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM wencai_subscription_run WHERE subscription_id = ? AND trade_date = ?`,
		run.SubscriptionID, run.TradeDate).Scan(&existingID)
	switch {
	case err == nil:
		if _, err := tx.ExecContext(ctx,
			`UPDATE wencai_subscription_run SET question = ?, query_type = ?, status = ?, row_count = ?,
			 picked_count = ?, attempts = ?, message = ?, started_at = ?, finished_at = ?
			 WHERE id = ?`,
			run.Question, run.QueryType, run.Status, run.RowCount, run.PickedCount, run.Attempts,
			run.Message, run.StartedAt, run.FinishedAt, existingID); err != nil {
			return 0, err
		}
		run.ID = existingID
		if _, err := tx.ExecContext(ctx, `DELETE FROM wencai_subscription_pick WHERE run_id = ?`, existingID); err != nil {
			return 0, err
		}
	case isNotFound(err):
		id, err := s.insertID(ctx, tx,
			`INSERT INTO wencai_subscription_run
			 (subscription_id, trade_date, question, query_type, status, row_count, picked_count,
			  attempts, message, started_at, finished_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.SubscriptionID, run.TradeDate, run.Question, run.QueryType, run.Status, run.RowCount,
			run.PickedCount, run.Attempts, run.Message, run.StartedAt, run.FinishedAt)
		if err != nil {
			return 0, err
		}
		run.ID = id
	default:
		return 0, err
	}

	for _, p := range picks {
		var price, chg any
		if p.PickPrice != nil {
			price = *p.PickPrice
		}
		if p.ChangePct != nil {
			chg = *p.ChangePct
		}
		extra := p.ExtraJSON
		if extra == "" {
			extra = "{}"
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO wencai_subscription_pick
			 (run_id, subscription_id, trade_date, code, name, pick_price, change_pct, extra_json, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID, run.SubscriptionID, run.TradeDate, p.Code, p.Name, price, chg, extra, now); err != nil {
			return 0, err
		}
	}

	var lastMsg any
	if run.Message != "" {
		lastMsg = run.Message
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE wencai_subscription SET last_run_date = ?, last_status = ?, last_message = ?,
		 last_row_count = ?, updated_at = ? WHERE id = ?`,
		run.TradeDate, run.Status, lastMsg, run.RowCount, now, run.SubscriptionID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return run.ID, nil
}

// ListWencaiSubscriptionPicks 返回某次运行选出的股票（保持入选顺序）。
func (s *Store) ListWencaiSubscriptionPicks(ctx context.Context, runID int64) ([]WencaiSubscriptionPick, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, run_id, subscription_id, trade_date, code, name, pick_price, change_pct, extra_json, created_at
		 FROM wencai_subscription_pick WHERE run_id = ? ORDER BY id ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanWencaiPicks(rows)
}

// ListWencaiSubscriptionPicksForRuns 批量返回多次运行的选股快照（按 run_id、id 升序）。
func (s *Store) ListWencaiSubscriptionPicksForRuns(ctx context.Context, runIDs []int64) ([]WencaiSubscriptionPick, error) {
	out := []WencaiSubscriptionPick{}
	if len(runIDs) == 0 {
		return out, nil
	}
	const chunkSize = 200
	for i := 0; i < len(runIDs); i += chunkSize {
		end := i + chunkSize
		if end > len(runIDs) {
			end = len(runIDs)
		}
		chunk := runIDs[i:end]
		ph := placeholders(len(chunk))
		args := make([]any, 0, len(chunk))
		for _, id := range chunk {
			args = append(args, id)
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT id, run_id, subscription_id, trade_date, code, name, pick_price, change_pct, extra_json, created_at
			 FROM wencai_subscription_pick WHERE run_id IN (`+ph+`) ORDER BY run_id ASC, id ASC`, args...)
		if err != nil {
			return nil, err
		}
		list, err := scanWencaiPicks(rows)
		rows.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	return out, nil
}

func scanWencaiPicks(rows *sql.Rows) ([]WencaiSubscriptionPick, error) {
	out := []WencaiSubscriptionPick{}
	for rows.Next() {
		var p WencaiSubscriptionPick
		var price, chg sql.NullFloat64
		var extra sql.NullString
		if err := rows.Scan(&p.ID, &p.RunID, &p.SubscriptionID, &p.TradeDate, &p.Code, &p.Name,
			&price, &chg, &extra, &p.CreatedAt); err != nil {
			return nil, err
		}
		if price.Valid {
			v := price.Float64
			p.PickPrice = &v
		}
		if chg.Valid {
			v := chg.Float64
			p.ChangePct = &v
		}
		p.ExtraJSON = extra.String
		out = append(out, p)
	}
	return out, rows.Err()
}

// EnsureTradeCalendarDate 辅助：返回日期前后最近交易日（供测试/文档引用时避免重复实现）。
func (s *Store) LatestOpenDayOnOrBefore(ctx context.Context, date string) (string, error) {
	var d sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT MAX(cal_date) FROM trade_calendar WHERE cal_date <= ? AND is_open = 1`, date).Scan(&d); err != nil {
		return "", err
	}
	if !d.Valid {
		return "", fmt.Errorf("交易日历未覆盖 %s", strings.TrimSpace(date))
	}
	return d.String, nil
}
