// Package review 实现每日复盘：赚钱效应、连板梯队、情绪周期、板块生态。
//
// 口径与迁移前的 Python review/engine.py 一致：
//   - 涨停/炸板/跌停统计剔除 ST；
//   - 连板高度封顶 6 档；
//   - 封板率 = 涨停 / (涨停 + 炸板)；
//   - 晋级率 = 昨日 ≥2 板今日仍涨停 / 昨日 ≥2 板；
//   - 板块生态按行业聚合涨停家数。
package review

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

var errMissingRange = errors.New("缺少起止日期")

// Service 是复盘业务逻辑。
// 只依赖本模块定义的 Repository 小接口，不依赖具体存储实现。
type Service struct {
	repo         Repository
	ensureAmount func(ctx context.Context, date string) error
}

// NewService 创建服务。
// ensureAmount 可为 nil；非 nil 时，情绪序列会先尝试补齐当日两市成交额
// （失败忽略，与原实现一致）。
func NewService(repo Repository, ensureAmount func(ctx context.Context, date string) error) *Service {
	return &Service{repo: repo, ensureAmount: ensureAmount}
}

// Dates 返回有池数据的交易日（升序）。
func (s *Service) Dates(ctx context.Context) ([]string, error) {
	return s.repo.PoolDates(ctx)
}

// Latest 返回最新有数据的交易日；无数据时返回空字符串。
func (s *Service) Latest(ctx context.Context) (string, error) {
	dates, err := s.repo.PoolDates(ctx)
	if err != nil || len(dates) == 0 {
		return "", err
	}
	return dates[len(dates)-1], nil
}

// RecentWindow 返回最新交易日，以及 daySpan 个自然日内最早的交易日。
func (s *Service) RecentWindow(ctx context.Context, daySpan int) (latest, early string, err error) {
	dates, err := s.repo.PoolDates(ctx)
	if err != nil {
		return "", "", err
	}
	if len(dates) == 0 {
		return "", "", nil
	}
	latest = dates[len(dates)-1]
	cutoff := addDays(latest, -daySpan)
	early = latest
	for _, d := range dates {
		if d >= cutoff {
			early = d
			break
		}
	}
	return latest, early, nil
}

// Tier 是连板梯队中的一档。
type Tier struct {
	Height string `json:"height"`
	Count  int    `json:"count"`
}

// IndustryCount 是行业涨停家数。
type IndustryCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Overview 是单日复盘总览。
type Overview struct {
	Date          string          `json:"date"`
	ZTCount       int             `json:"zt_count"`
	ZBCount       int             `json:"zb_count"`
	DTCount       int             `json:"dt_count"`
	MaxHeight     int             `json:"max_height"`
	SealRate      float64         `json:"seal_rate"`
	BreakRate     float64         `json:"break_rate"`
	PromotionRate *float64        `json:"promotion_rate"`
	Amount        *float64        `json:"amount"`
	AmountChg     *float64        `json:"amount_chg"`
	Tiers         []Tier          `json:"tiers"`
	Industries    []IndustryCount `json:"industries"`
	LimitUp       []PoolStock     `json:"limit_up"`
	BreakPool     []PoolStock     `json:"break_pool"`
	LimitDown     []PoolStock     `json:"limit_down"`
}

// DailyOverview 计算单日复盘总览。
func (s *Service) DailyOverview(ctx context.Context, date string) (*Overview, error) {
	lu, err := s.repo.PoolRows(ctx, PoolLimitUp, date, date)
	if err != nil {
		return nil, err
	}
	br, err := s.repo.PoolRows(ctx, PoolBreak, date, date)
	if err != nil {
		return nil, err
	}
	dt, err := s.repo.PoolRows(ctx, PoolLimitDown, date, date)
	if err != nil {
		return nil, err
	}

	realLU := filterNotST(lu)
	tierCount := make(map[int]int)
	maxHeight := 0
	for _, x := range realLU {
		h := consecutiveOf(x)
		if h > maxHeight {
			maxHeight = h
		}
		tierCount[minInt(h, 6)]++
	}
	ztCount := len(realLU)
	zbCount := len(filterNotST(br))
	dtCount := len(filterNotST(dt))

	totalAttempt := ztCount + zbCount
	var sealRate, breakRate float64
	if totalAttempt > 0 {
		sealRate = round1(float64(ztCount) / float64(totalAttempt) * 100)
		breakRate = round1(float64(zbCount) / float64(totalAttempt) * 100)
	}

	dates, err := s.repo.PoolDates(ctx)
	if err != nil {
		return nil, err
	}
	prev := ""
	for _, d := range dates {
		if d < date {
			prev = d
		}
	}

	var promotion *float64
	if prev != "" {
		prevLU, err := s.repo.PoolRows(ctx, PoolLimitUp, prev, prev)
		if err != nil {
			return nil, err
		}
		prevConsec := make([]PoolStock, 0, len(prevLU))
		for _, x := range prevLU {
			if consecutiveOf(x) >= 2 && !isST(x) {
				prevConsec = append(prevConsec, x)
			}
		}
		if len(prevConsec) > 0 {
			today := make(map[string]bool, len(realLU))
			for _, x := range realLU {
				today[dbval.String(x, "code")] = true
			}
			succ := 0
			for _, x := range prevConsec {
				if today[dbval.String(x, "code")] {
					succ++
				}
			}
			v := round1(float64(succ) / float64(len(prevConsec)) * 100)
			promotion = &v
		}
	}

	amount := s.amountOf(ctx, date)
	var prevAmount *float64
	if prev != "" {
		prevAmount = s.amountOf(ctx, prev)
	}
	var amountChg *float64
	if amount != nil && prevAmount != nil {
		v := round1(*amount - *prevAmount)
		amountChg = &v
	}

	tiers := make([]Tier, 0, len(tierCount))
	heights := make([]int, 0, len(tierCount))
	for h := range tierCount {
		heights = append(heights, h)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(heights)))
	for _, h := range heights {
		label := strconv.Itoa(h) + "板"
		if h >= 6 {
			label = "6板+"
		}
		tiers = append(tiers, Tier{Height: label, Count: tierCount[h]})
	}

	return &Overview{
		Date:          date,
		ZTCount:       ztCount,
		ZBCount:       zbCount,
		DTCount:       dtCount,
		MaxHeight:     maxHeight,
		SealRate:      sealRate,
		BreakRate:     breakRate,
		PromotionRate: promotion,
		Amount:        amount,
		AmountChg:     amountChg,
		Tiers:         tiers,
		Industries:    industryCounts(realLU, 15),
		LimitUp:       realLU,
		BreakPool:     filterNotST(br),
		LimitDown:     filterNotST(dt),
	}, nil
}

// EmotionPoint 是情绪序列的一天。
type EmotionPoint struct {
	Date      string   `json:"date"`
	ZT        int      `json:"zt"`
	ZB        int      `json:"zb"`
	DT        int      `json:"dt"`
	SealRate  float64  `json:"seal_rate"`
	BreakRate float64  `json:"break_rate"`
	MaxHeight int      `json:"max_height"`
	Promotion *float64 `json:"promotion"`
	Amount    *float64 `json:"amount"`
	AmountChg *float64 `json:"amount_chg"`
}

// EmotionSeries 返回 [start, end] 的情绪周期序列。
func (s *Service) EmotionSeries(ctx context.Context, start, end string) ([]EmotionPoint, error) {
	dates, err := s.repo.PoolDates(ctx)
	if err != nil {
		return nil, err
	}
	inRange := make([]string, 0, len(dates))
	for _, d := range dates {
		if d >= start && d <= end {
			inRange = append(inRange, d)
		}
	}

	// 先补齐成交额，再读取：与原实现一致（补抓在复盘路由里、序列计算之前）。
	// 失败忽略，不阻断情绪序列。
	if s.ensureAmount != nil {
		for _, d := range inRange {
			if err := s.ensureAmount(ctx, d); err != nil {
				slog.Default().Warn("复盘: 补齐成交额失败，跳过该日", "date", d, "error", err)
			}
		}
	}

	amounts, err := s.repo.MarketAmounts(ctx, start, end)
	if err != nil {
		return nil, err
	}

	out := make([]EmotionPoint, 0, len(inRange))
	var prevAmount *float64
	for _, d := range inRange {
		ov, err := s.DailyOverview(ctx, d)
		if err != nil {
			return nil, err
		}
		var amount *float64
		if a, ok := amounts[d]; ok {
			amount = a.TotalAmount
		}
		var chg *float64
		if amount != nil && prevAmount != nil {
			v := round1(*amount - *prevAmount)
			chg = &v
		}
		out = append(out, EmotionPoint{
			Date: d, ZT: ov.ZTCount, ZB: ov.ZBCount, DT: ov.DTCount,
			SealRate: ov.SealRate, BreakRate: ov.BreakRate, MaxHeight: ov.MaxHeight,
			Promotion: ov.PromotionRate, Amount: amount, AmountChg: chg,
		})
		if amount != nil {
			prevAmount = amount
		}
	}
	return out, nil
}

// LadderStock 是连板梯队中的一只股票。
// 可空字段保持 any，以原样输出上游的 NULL / 数值类型。
type LadderStock struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	Industry   any    `json:"industry"`
	FirstSeal  any    `json:"first_seal"`
	BreakCount any    `json:"break_count"`
	Turnover   any    `json:"turnover"`
	Amount     any    `json:"amount"`
}

// LadderLevel 是连板梯队的一层。
type LadderLevel struct {
	Height int           `json:"height"`
	Stocks []LadderStock `json:"stocks"`
	Count  int           `json:"count"`
}

// Ladder 返回连板梯队树。
func (s *Service) Ladder(ctx context.Context, date string) (map[string]any, error) {
	rows, err := s.repo.PoolRows(ctx, PoolLimitUp, date, date)
	if err != nil {
		return nil, err
	}
	groups := make(map[int][]LadderStock)
	for _, x := range rows {
		if isST(x) {
			continue
		}
		h := consecutiveOf(x)
		groups[h] = append(groups[h], LadderStock{
			Code:       dbval.String(x, "code"),
			Name:       dbval.String(x, "name"),
			Industry:   x["industry"],
			FirstSeal:  x["first_seal"],
			BreakCount: x["break_count"],
			Turnover:   x["turnover"],
			Amount:     x["amount"],
		})
	}
	heights := make([]int, 0, len(groups))
	for h := range groups {
		heights = append(heights, h)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(heights)))
	levels := make([]LadderLevel, 0, len(heights))
	for _, h := range heights {
		levels = append(levels, LadderLevel{Height: h, Stocks: groups[h], Count: len(groups[h])})
	}
	return map[string]any{"date": date, "levels": levels}, nil
}

// SectorRank 是板块生态中的行业累计。
type SectorRank struct {
	Name  string `json:"name"`
	Total int    `json:"total"`
	Days  int    `json:"days"`
}

// TrendPoint 是某行业某日的涨停家数。
type TrendPoint struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

// SectorBoard 返回 [start, end] 的板块（行业）生态。
// 若 date 非空，则忽略 start/end，只看当日。
func (s *Service) SectorBoard(ctx context.Context, date, start, end string) (map[string]any, error) {
	if date != "" {
		start, end = date, date
	}
	if start == "" || end == "" {
		return nil, errMissingRange
	}
	dates, err := s.repo.PoolDates(ctx)
	if err != nil {
		return nil, err
	}

	agg := make(map[string]*SectorRank)
	order := make([]string, 0)
	trend := make(map[string][]TrendPoint)
	for _, day := range dates {
		if day < start || day > end {
			continue
		}
		rows, err := s.repo.PoolRows(ctx, PoolLimitUp, day, day)
		if err != nil {
			return nil, err
		}
		counts := make(map[string]int)
		dayOrder := make([]string, 0)
		for _, x := range rows {
			if isST(x) {
				continue
			}
			name := dbval.String(x, "industry")
			if name == "" {
				name = "其他"
			}
			if counts[name] == 0 {
				dayOrder = append(dayOrder, name)
			}
			counts[name]++
		}
		for _, name := range dayOrder {
			a, ok := agg[name]
			if !ok {
				a = &SectorRank{Name: name}
				agg[name] = a
				order = append(order, name)
			}
			a.Total += counts[name]
			a.Days++
			trend[name] = append(trend[name], TrendPoint{Date: day, Count: counts[name]})
		}
	}

	ranking := make([]SectorRank, 0, len(order))
	for _, name := range order {
		ranking = append(ranking, *agg[name])
	}
	sort.SliceStable(ranking, func(i, j int) bool { return ranking[i].Total > ranking[j].Total })

	topTrend := make(map[string][]TrendPoint)
	for i, r := range ranking {
		if i >= 6 {
			break
		}
		topTrend[r.Name] = trend[r.Name]
	}
	return map[string]any{
		"start":     start,
		"end":       end,
		"ranking":   ranking,
		"top_trend": topTrend,
	}, nil
}

func (s *Service) amountOf(ctx context.Context, date string) *float64 {
	if date == "" {
		return nil
	}
	m, err := s.repo.MarketAmounts(ctx, date, date)
	if err != nil {
		return nil
	}
	if a, ok := m[date]; ok {
		return a.TotalAmount
	}
	return nil
}

func filterNotST(rows []PoolStock) []PoolStock {
	out := make([]PoolStock, 0, len(rows))
	for _, x := range rows {
		if !isST(x) {
			out = append(out, x)
		}
	}
	return out
}

func isST(row PoolStock) bool {
	return strings.Contains(strings.ToUpper(row.Name()), "ST")
}

func consecutiveOf(row PoolStock) int {
	return row.Consecutive()
}

// industryCounts 按家数降序统计行业，平局保持首次出现顺序（与 Python Counter 一致）。
func industryCounts(rows []PoolStock, limit int) []IndustryCount {
	counts := make(map[string]int)
	order := make([]string, 0)
	for _, x := range rows {
		name := dbval.String(x, "industry")
		if name == "" {
			name = "其他"
		}
		if counts[name] == 0 {
			order = append(order, name)
		}
		counts[name]++
	}
	out := make([]IndustryCount, 0, len(order))
	for _, name := range order {
		out = append(out, IndustryCount{Name: name, Count: counts[name]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// round1 四舍五入到 1 位小数（与 Python round 一致）。
func round1(x float64) float64 {
	return numutil.Round(x, 1)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func addDays(date string, days int) string {
	t, err := timeutil.ParseDate(date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format(timeutil.DateLayout)
}
