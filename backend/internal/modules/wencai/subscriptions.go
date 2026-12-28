package wencai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

const (
	// MaxSubscriptionPicks 是单个策略订阅单日允许保存的最大股票数。
	// 问财单页上限为 100，超过即视为结果集过大、不适合作为策略订阅。
	MaxSubscriptionPicks = 100
	// MaxSubscriptionNameRunes 是订阅名称最大字符数。
	MaxSubscriptionNameRunes = 60
	// 订阅每天运行的状态取值。
	RunStatusSuccess  = "success"
	RunStatusEmpty    = "empty"
	RunStatusTooLarge = "too_large"
	RunStatusFailed   = "failed"

	// RunRetryLimit 是盘后任务对同一天失败订阅的最大尝试次数。
	RunRetryLimit = 3
	// RunRetryInterval 是失败订阅两次重试之间的最小间隔。
	RunRetryInterval = 15 * time.Minute
)

// Subscription 是策略订阅的对外视图。
type Subscription struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Question     string `json:"question"`
	QueryType    string `json:"query_type"`
	Enabled      bool   `json:"enabled"`
	LastRunDate  string `json:"last_run_date,omitempty"`
	LastStatus   string `json:"last_status,omitempty"`
	LastMessage  string `json:"last_message,omitempty"`
	LastRowCount int64  `json:"last_row_count"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// SubscriptionInput 是创建策略订阅的入参。
type SubscriptionInput struct {
	Name      string `json:"name,omitempty"`
	Question  string `json:"question"`
	QueryType string `json:"query_type,omitempty"`
	Enabled   *bool  `json:"enabled,omitempty"`
}

// SubscriptionUpdate 是修改策略订阅的入参（字段为 nil 表示不修改）。
type SubscriptionUpdate struct {
	Name      *string `json:"name,omitempty"`
	Question  *string `json:"question,omitempty"`
	QueryType *string `json:"query_type,omitempty"`
	Enabled   *bool   `json:"enabled,omitempty"`
}

// SubscriptionSaveResult 是创建/修改订阅的结果；Warning 用于向上游暂时无法确认等场景提示。
type SubscriptionSaveResult struct {
	Item    Subscription `json:"item"`
	Warning string       `json:"warning,omitempty"`
}

// RunStats 是某次运行入选股票「至今表现」的汇总。
type RunStats struct {
	PricedCount int      `json:"priced_count"`
	AvgReturn   *float64 `json:"avg_return,omitempty"`
	WinRate     *float64 `json:"win_rate,omitempty"`
	BestReturn  *float64 `json:"best_return,omitempty"`
	WorstReturn *float64 `json:"worst_return,omitempty"`
	LatestDate  string   `json:"latest_date,omitempty"`
}

// Run 是运行记录的对外视图。
type Run struct {
	ID             int64    `json:"id"`
	SubscriptionID int64    `json:"subscription_id"`
	TradeDate      string   `json:"trade_date"`
	Question       string   `json:"question"`
	QueryType      string   `json:"query_type"`
	Status         string   `json:"status"`
	RowCount       int64    `json:"row_count"`
	PickedCount    int      `json:"picked_count"`
	Attempts       int      `json:"attempts"`
	Message        string   `json:"message,omitempty"`
	StartedAt      string   `json:"started_at,omitempty"`
	FinishedAt     string   `json:"finished_at,omitempty"`
	Stats          RunStats `json:"stats"`
}

// Pick 是单个入选股票及其至今表现。
type Pick struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	PickPrice   *float64 `json:"pick_price,omitempty"`
	ChangePct   *float64 `json:"change_pct,omitempty"`
	LatestPrice *float64 `json:"latest_price,omitempty"`
	LatestDate  string   `json:"latest_date,omitempty"`
	ReturnPct   *float64 `json:"return_pct,omitempty"`
}

// SubscriptionStats 是订阅全部（最近 60 次）运行的整体回测汇总。
type SubscriptionStats struct {
	Runs        int      `json:"runs"`
	PickCount   int      `json:"pick_count"`
	PricedCount int      `json:"priced_count"`
	AvgReturn   *float64 `json:"avg_return,omitempty"`
	WinRate     *float64 `json:"win_rate,omitempty"`
	BestReturn  *float64 `json:"best_return,omitempty"`
	WorstReturn *float64 `json:"worst_return,omitempty"`
}

// SubscriptionDetail 是订阅详情（含最近运行汇总）。
type SubscriptionDetail struct {
	Subscription Subscription      `json:"subscription"`
	Runs         []Run             `json:"runs"`
	Stats        SubscriptionStats `json:"stats"`
}

// RunDetail 是某次运行及其入选明细。
type RunDetail struct {
	Run   Run    `json:"run"`
	Picks []Pick `json:"picks"`
}

func subscriptionView(sub store.WencaiSubscription) Subscription {
	return Subscription{
		ID: sub.ID, Name: sub.Name, Question: sub.Question, QueryType: sub.QueryType,
		Enabled: sub.Enabled, LastRunDate: sub.LastRunDate, LastStatus: sub.LastStatus,
		LastMessage: sub.LastMessage, LastRowCount: sub.LastRowCount,
		CreatedAt: sub.CreatedAt, UpdatedAt: sub.UpdatedAt,
	}
}

func runView(r store.WencaiSubscriptionRun) Run {
	return Run{
		ID: r.ID, SubscriptionID: r.SubscriptionID, TradeDate: r.TradeDate, Question: r.Question,
		QueryType: r.QueryType, Status: r.Status, RowCount: r.RowCount, PickedCount: r.PickedCount,
		Attempts: r.Attempts, Message: r.Message, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}
}

// cleanSubscriptionName 归一化订阅名称；为空时从问句派生默认名称。
func cleanSubscriptionName(name, question string) (string, error) {
	n := strings.Join(strings.Fields(strings.TrimSpace(name)), " ")
	if utf8.RuneCountInString(n) > MaxSubscriptionNameRunes {
		return "", apperr.Validation(fmt.Sprintf("订阅名称过长，请控制在 %d 字以内", MaxSubscriptionNameRunes))
	}
	if n == "" {
		n = defaultSubscriptionName(question)
	}
	return n, nil
}

func defaultSubscriptionName(question string) string {
	const maxRunes = 22
	rs := []rune(strings.TrimSpace(question))
	if len(rs) <= maxRunes {
		return string(rs)
	}
	return string(rs[:maxRunes]) + "…"
}

// normalizeSubscriptionQuery 校验问句并限制策略订阅仅支持 A 股（需要股票代码与日线回测）。
func normalizeSubscriptionQuery(question, queryType string) (QueryRequest, error) {
	req, err := normalizeQuestion(question, queryType)
	if err != nil {
		return QueryRequest{}, err
	}
	if req.QueryType != "stock" {
		return QueryRequest{}, apperr.Validation("策略订阅目前仅支持 A 股问句（股票列表 + 日线回测）")
	}
	return req, nil
}

// probeSubscriptionCount 在创建/修改订阅时先试查一次，返回当前命中的股票总数。
func (s *Service) probeSubscriptionCount(ctx context.Context, question, queryType string) (int64, error) {
	res, err := s.Query(ctx, QueryRequest{Question: question, QueryType: queryType, Page: 1, PerPage: 1, Refresh: true})
	if err != nil {
		return 0, err
	}
	return res.RowCount, nil
}

func isTransientProbeError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if ae, ok := apperr.As(err); ok {
		return ae.Status == 429 || ae.Status == 502 || ae.Status == 504
	}
	return false
}

func tooLargeMessage(count int64) string {
	return fmt.Sprintf("当前问句命中 %d 只股票，超过策略订阅上限 %d 只，结果集过大，不适合作为策略订阅；请收紧筛选条件后再试", count, MaxSubscriptionPicks)
}

// probeForSubscription 试查并校验结果规模；返回 warning（非致命提示）或 error（不可创建）。
func (s *Service) probeForSubscription(ctx context.Context, question, queryType string) (string, error) {
	count, err := s.probeSubscriptionCount(ctx, question, queryType)
	if err != nil {
		if isTransientProbeError(err) {
			msg := friendlyErrMessage(err)
			return "暂时无法确认当前问句的结果数量（" + msg + "），订阅已保存；盘后运行时会再次校验，结果集超过上限将不会保存股票列表。", nil
		}
		return "", err
	}
	if count > MaxSubscriptionPicks {
		return "", apperr.Validation(tooLargeMessage(count))
	}
	if count == 0 {
		return "当前问句在最近一个交易日没有选出股票；订阅已保存，后续交易日会自动运行。", nil
	}
	return "", nil
}

func friendlyErrMessage(err error) string {
	if err == nil {
		return ""
	}
	if ae, ok := apperr.As(err); ok {
		return ae.Message
	}
	return err.Error()
}

// ListSubscriptions 返回当前用户的策略订阅。
func (s *Service) ListSubscriptions(ctx context.Context, userID int64) ([]Subscription, error) {
	if err := s.requireStore(); err != nil {
		return nil, err
	}
	rows, err := s.store.ListWencaiSubscriptions(ctx, userID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	out := make([]Subscription, 0, len(rows))
	for _, r := range rows {
		if isExcludedQuestion(r.Question) || isExcludedQuestion(r.Name) {
			continue
		}
		out = append(out, subscriptionView(r))
	}
	return out, nil
}

// CreateSubscription 创建一个策略订阅：校验问句、试查结果集大小（过大直接拒绝并提示）。
func (s *Service) CreateSubscription(ctx context.Context, userID int64, in SubscriptionInput) (SubscriptionSaveResult, error) {
	if err := s.requireStore(); err != nil {
		return SubscriptionSaveResult{}, err
	}
	req, err := normalizeSubscriptionQuery(in.Question, in.QueryType)
	if err != nil {
		return SubscriptionSaveResult{}, err
	}
	name, err := cleanSubscriptionName(in.Name, req.Question)
	if err != nil {
		return SubscriptionSaveResult{}, err
	}
	hash := questionHash(req.Question, req.QueryType)
	existing, err := s.store.GetWencaiSubscriptionByHash(ctx, userID, hash)
	if err != nil {
		return SubscriptionSaveResult{}, apperr.Internal(err)
	}
	if existing != nil {
		return SubscriptionSaveResult{}, apperr.Conflict("你已订阅过该问句，可在策略订阅列表中查看或暂停")
	}
	all, err := s.store.ListWencaiSubscriptions(ctx, userID)
	if err != nil {
		return SubscriptionSaveResult{}, apperr.Internal(err)
	}
	if len(all) >= MaxSubscriptionsPerUser {
		return SubscriptionSaveResult{}, apperr.Validation(fmt.Sprintf("策略订阅数量已达上限（%d 个），请先删除不用的订阅", MaxSubscriptionsPerUser))
	}
	warning, err := s.probeForSubscription(ctx, req.Question, req.QueryType)
	if err != nil {
		return SubscriptionSaveResult{}, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	now := s.nowText()
	saved, err := s.store.CreateWencaiSubscription(ctx, store.WencaiSubscription{
		UserID: userID, Name: name, Question: req.Question, QueryType: req.QueryType,
		QuestionHash: hash, Enabled: enabled, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return SubscriptionSaveResult{}, apperr.Internal(err)
	}
	return SubscriptionSaveResult{Item: subscriptionView(saved), Warning: warning}, nil
}

func (s *Service) ownedSubscription(ctx context.Context, userID, id int64) (*store.WencaiSubscription, error) {
	if err := s.requireStore(); err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, apperr.Validation("策略订阅 ID 无效")
	}
	sub, err := s.store.GetWencaiSubscription(ctx, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if sub == nil || sub.UserID != userID || isExcludedQuestion(sub.Question) || isExcludedQuestion(sub.Name) {
		return nil, apperr.NotFound("策略订阅不存在或已被删除")
	}
	return sub, nil
}

// UpdateSubscription 修改订阅名称/启停/问句；问句变更时重新试查并校验结果规模。
func (s *Service) UpdateSubscription(ctx context.Context, userID, id int64, in SubscriptionUpdate) (SubscriptionSaveResult, error) {
	sub, err := s.ownedSubscription(ctx, userID, id)
	if err != nil {
		return SubscriptionSaveResult{}, err
	}
	newQuestion, newType := sub.Question, sub.QueryType
	if in.Question != nil || in.QueryType != nil {
		q := sub.Question
		if in.Question != nil {
			q = *in.Question
		}
		qt := sub.QueryType
		if in.QueryType != nil {
			qt = *in.QueryType
		}
		req, err := normalizeSubscriptionQuery(q, qt)
		if err != nil {
			return SubscriptionSaveResult{}, err
		}
		newQuestion, newType = req.Question, req.QueryType
	}
	name := sub.Name
	if in.Name != nil {
		name, err = cleanSubscriptionName(*in.Name, newQuestion)
		if err != nil {
			return SubscriptionSaveResult{}, err
		}
	}
	enabled := sub.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	hash := questionHash(newQuestion, newType)
	changed := hash != sub.QuestionHash
	warning := ""
	if changed {
		dup, err := s.store.GetWencaiSubscriptionByHash(ctx, userID, hash)
		if err != nil {
			return SubscriptionSaveResult{}, apperr.Internal(err)
		}
		if dup != nil && dup.ID != sub.ID {
			return SubscriptionSaveResult{}, apperr.Conflict("你已订阅过该问句，可在策略订阅列表中查看或暂停")
		}
		warning, err = s.probeForSubscription(ctx, newQuestion, newType)
		if err != nil {
			return SubscriptionSaveResult{}, err
		}
	}
	if name == sub.Name && newQuestion == sub.Question && newType == sub.QueryType &&
		enabled == sub.Enabled {
		return SubscriptionSaveResult{Item: subscriptionView(*sub), Warning: warning}, nil
	}
	ok, err := s.store.UpdateWencaiSubscription(ctx, sub.ID, name, newQuestion, newType, hash, enabled, changed, s.nowText())
	if err != nil {
		return SubscriptionSaveResult{}, apperr.Internal(err)
	}
	if !ok {
		return SubscriptionSaveResult{}, apperr.NotFound("策略订阅不存在或已被删除")
	}
	fresh, err := s.store.GetWencaiSubscription(ctx, sub.ID)
	if err != nil || fresh == nil {
		if err != nil {
			slog.Default().Warn("问财订阅: 重新读取失败", "id", sub.ID, "error", err)
		}
		sub.Name, sub.Question, sub.QueryType, sub.QuestionHash, sub.Enabled = name, newQuestion, newType, hash, enabled
		return SubscriptionSaveResult{Item: subscriptionView(*sub), Warning: warning}, nil
	}
	return SubscriptionSaveResult{Item: subscriptionView(*fresh), Warning: warning}, nil
}

// DeleteSubscription 删除当前用户的一个策略订阅及其历史运行/入选记录。
func (s *Service) DeleteSubscription(ctx context.Context, userID, id int64) error {
	if _, err := s.ownedSubscription(ctx, userID, id); err != nil {
		return err
	}
	ok, err := s.store.DeleteWencaiSubscription(ctx, id)
	if err != nil {
		return apperr.Internal(err)
	}
	if !ok {
		return apperr.NotFound("策略订阅不存在或已被删除")
	}
	return nil
}

// picksFromRows 从问财结果行中提取股票代码/名称/最新价/最新涨跌幅（按代码去重，保持顺序）。
func picksFromRows(rows []map[string]any) []store.WencaiSubscriptionPick {
	seen := make(map[string]struct{}, len(rows))
	out := make([]store.WencaiSubscriptionPick, 0, len(rows))
	for _, row := range rows {
		code := extractStockCode(row)
		if code == "" || stockcode.IsExcludedCode(code) || wencaiRowContainsBeijingContent(row) {
			continue
		}
		if _, ok := seen[code]; ok {
			continue
		}
		seen[code] = struct{}{}
		name := rowString(row, "股票简称", "证券简称", "名称", "简称")
		if name == "" {
			for k, v := range row {
				if strings.HasSuffix(k, "简称") {
					if s := strings.TrimSpace(valueText(v)); s != "" {
						name = s
						break
					}
				}
			}
		}
		out = append(out, store.WencaiSubscriptionPick{
			Code:      code,
			Name:      name,
			PickPrice: rowFloat(row, "最新价", "收盘价"),
			ChangePct: rowFloat(row, "最新涨跌幅", "涨跌幅"),
		})
	}
	return out
}

// executeSubscription 执行一次订阅（定时或手动），并把运行结果与入选快照落库。
func (s *Service) executeSubscription(ctx context.Context, sub store.WencaiSubscription, tradeDate string, force bool) (Run, error) {
	if isExcludedQuestion(sub.Question) || isExcludedQuestion(sub.Name) {
		return Run{}, apperr.Validation("系统已按规则排除北交所/北证/新三板内容，该订阅不再执行")
	}
	attempts := 1
	if existing, err := s.store.GetWencaiSubscriptionRunByDate(ctx, sub.ID, tradeDate); err == nil && existing != nil {
		if !force && existing.Attempts > 0 {
			attempts = existing.Attempts + 1
		} else if existing.Attempts > 0 {
			attempts = existing.Attempts + 1
		}
	}
	started := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
	res, qerr := s.Query(ctx, QueryRequest{
		Question: sub.Question, QueryType: sub.QueryType, Page: 1, PerPage: MaxSubscriptionPicks, Refresh: true,
	})
	finished := s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
	run := store.WencaiSubscriptionRun{
		SubscriptionID: sub.ID, TradeDate: tradeDate, Question: sub.Question, QueryType: sub.QueryType,
		Attempts: attempts, StartedAt: started, FinishedAt: finished,
	}
	if qerr != nil {
		if errors.Is(qerr, context.Canceled) {
			// 调用方主动取消（如页面关闭）不记为失败，避免污染当日运行记录
			return Run{}, qerr
		}
		run.Status = RunStatusFailed
		run.Message = friendlyErrMessage(qerr)
		if _, err := s.store.SaveWencaiSubscriptionRun(ctx, run, nil); err != nil {
			slog.Default().Warn("问财订阅: 保存失败记录出错", "subscription_id", sub.ID, "error", err)
		}
		return runView(run), qerr
	}
	run.RowCount = res.RowCount
	var picks []store.WencaiSubscriptionPick
	switch {
	case res.RowCount > MaxSubscriptionPicks:
		run.Status = RunStatusTooLarge
		run.Message = tooLargeMessage(res.RowCount)
	case res.RowCount == 0 || len(res.Rows) == 0:
		run.Status = RunStatusEmpty
		run.Message = "当日没有符合条件的股票"
	default:
		picks = picksFromRows(res.Rows)
		if len(picks) == 0 {
			run.Status = RunStatusEmpty
			run.Message = "问财返回了结果，但未识别到股票代码"
			picks = nil
		} else {
			run.Status = RunStatusSuccess
			if int64(len(picks)) < res.RowCount {
				run.Message = fmt.Sprintf("共命中 %d 只，本次记录 %d 只（部分行未识别到股票代码）", res.RowCount, len(picks))
			}
		}
	}
	run.PickedCount = len(picks)
	id, err := s.store.SaveWencaiSubscriptionRun(ctx, run, picks)
	if err != nil {
		return Run{}, apperr.Internal(err)
	}
	run.ID = id
	return runView(run), nil
}

// tradingDayStatus 判断 date 是否开市。交易日历通常只落库开市日（周末/节假日没有行），
// 因此 IsTradingDay 返回 nil 时再结合「不晚于当天的最近开市日」推断：
// 若最近开市日早于当天，说明当天不是交易日；若日历完全未覆盖，返回 nil 表示未知。
func (s *Service) tradingDayStatus(ctx context.Context, date string) *bool {
	open, err := s.store.IsTradingDay(ctx, date)
	if err == nil && open != nil {
		return open
	}
	if err != nil {
		return nil
	}
	d, err := s.store.LatestOpenDayOnOrBefore(ctx, date)
	if err != nil || strings.TrimSpace(d) == "" {
		return nil
	}
	v := strings.TrimSpace(d) == date
	return &v
}

// manualTradeDate 给手动运行确定归属交易日：交易日用当天，非交易日回落最近交易日。
func (s *Service) manualTradeDate(ctx context.Context, now time.Time) string {
	today := now.In(timeutil.CN).Format(timeutil.DateLayout)
	if status := s.tradingDayStatus(ctx, today); status != nil && !*status {
		if d, err := s.store.LatestOpenDayOnOrBefore(ctx, today); err == nil && strings.TrimSpace(d) != "" {
			return strings.TrimSpace(d)
		}
	}
	return today
}

// RunSubscriptionNow 手动立即运行一次订阅（不受收盘窗口限制，并强制刷新上游）。
func (s *Service) RunSubscriptionNow(ctx context.Context, userID, id int64) (Run, error) {
	sub, err := s.ownedSubscription(ctx, userID, id)
	if err != nil {
		return Run{}, err
	}
	tradeDate := s.manualTradeDate(ctx, s.now())
	run, err := s.executeSubscription(ctx, *sub, tradeDate, true)
	if err != nil {
		return Run{}, err
	}
	return run, nil
}

// RunDueSubscriptions 供盘后定时任务调用：运行所有启用订阅。
// 同一交易日成功的订阅跳过；失败最多重试 RunRetryLimit 次，每次间隔 RunRetryInterval。
func (s *Service) RunDueSubscriptions(ctx context.Context, now time.Time) error {
	if s == nil || s.store == nil || s.querier == nil {
		return nil
	}
	today := now.In(timeutil.CN).Format(timeutil.DateLayout)
	if status := s.tradingDayStatus(ctx, today); status != nil && !*status {
		return nil
	}
	subs, err := s.store.ListEnabledWencaiSubscriptions(ctx)
	if err != nil {
		return fmt.Errorf("读取问财订阅: %w", err)
	}
	var errs []string
	for _, sub := range subs {
		if isExcludedQuestion(sub.Question) || isExcludedQuestion(sub.Name) {
			slog.Default().Warn("问财订阅: 问句涉及北交所/北证/新三板，已跳过", "subscription_id", sub.ID)
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		existing, err := s.store.GetWencaiSubscriptionRunByDate(ctx, sub.ID, today)
		if err != nil {
			errs = append(errs, fmt.Sprintf("#%d 读取运行记录失败", sub.ID))
			continue
		}
		if existing != nil {
			switch existing.Status {
			case RunStatusSuccess, RunStatusEmpty, RunStatusTooLarge:
				continue
			}
			if existing.Attempts >= RunRetryLimit {
				continue
			}
			if t, err := time.ParseInLocation(timeutil.DateTimeLayout, existing.FinishedAt, timeutil.CN); err == nil &&
				now.Sub(t) < RunRetryInterval {
				continue
			}
		}
		if _, err := s.executeSubscription(ctx, sub, today, false); err != nil {
			slog.Default().Warn("问财订阅: 运行失败", "subscription_id", sub.ID, "error", err)
			errs = append(errs, fmt.Sprintf("#%d %s", sub.ID, friendlyErrMessage(err)))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("问财策略订阅部分失败: %s", strings.Join(errs, "; "))
	}
	return nil
}
