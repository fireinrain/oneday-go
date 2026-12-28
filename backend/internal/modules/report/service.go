// Package report 迁移每日报告归档模块。
//
// 目录约定：stock-report/YYYY/MM/DD/<标题>_<策略>_<日期>_<时分>.md，
// 路径中的年月日即复盘日期。本地目录优先，目录不存在或为空时回退 GitHub API。
package report

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// Config 是报告模块配置。
type Config struct {
	Dir    string
	Repo   string
	Branch string
	Token  string
}

// 分类定义（token 出现在文件名中）。
var kindDefs = []struct {
	token, label, key string
	order             int
}{
	{"stock-skill", "涨停情绪", "stock-skill", 10},
	{"stock-closing-5pct-analysis", "5% 强标", "closing-5pct", 20},
	{"long-kong-long", "龙头战法", "long-kong-long", 30},
}

var (
	kindByToken = map[string][2]string{}
	kindLabels  = map[string]string{}
	kindOrders  = map[string]int{}
	titleRules  = []struct{ needle, key string }{
		{"5pct", "closing-5pct"}, {"5%", "closing-5pct"}, {"龙头", "long-kong-long"},
		{"涨停", "stock-skill"}, {"尾盘", "stock-skill"},
	}
	otherKind, otherLabel, otherOrder = "other", "其他复盘", 90
)

func init() {
	for _, d := range kindDefs {
		kindByToken[d.token] = [2]string{d.key, d.label}
		kindLabels[d.key] = d.label
		kindOrders[d.key] = d.order
	}
}

var (
	dateRe    = regexp.MustCompile(`(\d{4})-(\d{2})-(\d{2})`)
	genRe     = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})_(\d{2})-(\d{2})`)
	dateParam = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

const (
	reportDeadlineHM = 1530
	missingLookback  = 7
	githubCacheTTL   = 5 * time.Minute
	weekdayCN        = "一二三四五六日"
)

// row 是扫描到的一份报告。
type row struct {
	Name        string
	Date        string
	Title       string
	Kind        string
	KindLabel   string
	Order       int
	GeneratedAt string
	Size        int64
	Mtime       string
	path        string // 本地绝对路径或 GitHub 路径
	source      string // local / github
}

func (r row) public() map[string]any {
	return map[string]any{
		"name": r.Name, "date": r.Date, "title": r.Title,
		"kind": r.Kind, "kind_label": r.KindLabel, "order": r.Order,
		"generated_at": r.GeneratedAt, "size": r.Size, "mtime": r.Mtime,
	}
}

// dayGroup 是日期树中的一天。
type dayGroup struct {
	Date  string           `json:"date"`
	Year  int              `json:"year"`
	Month int              `json:"month"`
	Day   int              `json:"day"`
	Count int              `json:"count"`
	Kinds []map[string]any `json:"kinds"`
}

// Service 是报告业务逻辑。
type Service struct {
	cfg Config
	st  Store
	gh  *GitHub
	now func() time.Time

	mu      sync.Mutex
	cache   []row
	cacheAt time.Time
}

// NewService 创建服务；st 可为 nil（缺报检查退化为工作日）。
func NewService(cfg Config, st Store) *Service {
	return &Service{
		cfg: cfg,
		st:  st,
		gh:  NewGitHub(20*time.Second, "", cfg.Repo, cfg.Branch, cfg.Token),
		now: time.Now,
	}
}

// SetGitHubBaseURL 供测试注入。
func (s *Service) SetGitHubBaseURL(u string) {
	s.gh = NewGitHub(20*time.Second, u, s.cfg.Repo, s.cfg.Branch, s.cfg.Token)
}

func classify(name string) (string, string) {
	for token, kl := range kindByToken {
		if strings.Contains(name, token) {
			return kl[0], kl[1]
		}
	}
	for _, rule := range titleRules {
		if strings.Contains(name, rule.needle) {
			return rule.key, kindLabels[rule.key]
		}
	}
	return otherKind, otherLabel
}

func dateOf(rel, stem string) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) >= 4 && allDigits(parts[0]) && allDigits(parts[1]) && allDigits(parts[2]) && len(parts[2]) == 2 {
		return parts[0] + "-" + parts[1] + "-" + parts[2]
	}
	if m := dateRe.FindStringSubmatch(stem); m != nil {
		return m[1] + "-" + m[2] + "-" + m[3]
	}
	return ""
}

func generatedAt(stem string, fallback time.Time) string {
	matches := genRe.FindAllStringSubmatch(stem, -1)
	if len(matches) > 0 {
		m := matches[len(matches)-1]
		return m[1] + " " + m[2] + ":" + m[3]
	}
	return fallback.In(timeutil.CN).Format("2006-01-02 15:04")
}

// reportDir 返回本地报告目录；不存在返回空串。
func (s *Service) reportDir() string {
	if s.cfg.Dir != "" {
		if info, err := os.Stat(s.cfg.Dir); err == nil && info.IsDir() {
			return s.cfg.Dir
		}
	}
	for _, cand := range []string{"../stock-report", "../../stock-report", "/app/stock-report"} {
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			return cand
		}
	}
	return ""
}

func (s *Service) scanLocal(base string) ([]row, error) {
	rows := make([]row, 0, 128)
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // 与 Python 的 OSError 跳过一致
		}
		if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		if strings.HasPrefix(strings.ToLower(d.Name()), "readme") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return nil
		}
		stem := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
		date := dateOf(rel, stem)
		if date == "" {
			return nil
		}
		kind, label := classify(d.Name())
		order, ok := kindOrders[kind]
		if !ok {
			order = otherOrder
		}
		rows = append(rows, row{
			Name: d.Name(), Date: date, Title: strings.SplitN(stem, "_", 2)[0],
			Kind: kind, KindLabel: label, Order: order,
			GeneratedAt: generatedAt(stem, info.ModTime()),
			Size:        info.Size(),
			Mtime:       info.ModTime().In(timeutil.CN).Format("2006-01-02 15:04:05"),
			path:        path, source: "local",
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sortRows(rows)
	return rows, nil
}

func sortRows(rows []row) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Date != rows[j].Date {
			return rows[i].Date < rows[j].Date
		}
		if rows[i].Order != rows[j].Order {
			return rows[i].Order < rows[j].Order
		}
		return rows[i].Name < rows[j].Name
	})
}

// scan 返回报告行与来源（local / github）。
func (s *Service) scan(ctx context.Context) ([]row, string, error) {
	base := s.reportDir()
	if base != "" {
		rows, err := s.scanLocal(base)
		if err == nil && len(rows) > 0 {
			return rows, "local", nil
		}
	}
	rows, err := s.scanGitHub(ctx)
	if err != nil {
		if base != "" {
			return []row{}, "local", nil
		}
		slog.Default().Warn("股票报告获取失败", "error", err)
		return nil, "", apperr.ServiceUnavailable("本地 stock-report 目录不存在且 GitHub API 获取失败", err)
	}
	return rows, "github", nil
}

func (s *Service) scanGitHub(ctx context.Context) ([]row, error) {
	s.mu.Lock()
	if s.cache != nil && time.Since(s.cacheAt) < githubCacheTTL {
		cached := s.cache
		s.mu.Unlock()
		return cached, nil
	}
	s.mu.Unlock()

	tree, err := s.gh.Tree(ctx)
	if err != nil {
		if err == ErrGitHubNotFound {
			return nil, fmt.Errorf("GitHub API 获取失败：404。若仓库为私有且未配置 token，" +
				"GitHub 会返回 404 而不是 401。请设置 GITHUB_TOKEN，或把 stock-report 目录放到容器内")
		}
		return nil, err
	}

	now := s.now()
	rows := make([]row, 0, len(tree))
	for _, item := range tree {
		if item.Type != "blob" || !strings.HasPrefix(item.Path, "stock-report/") {
			continue
		}
		name := item.Path[strings.LastIndex(item.Path, "/")+1:]
		if strings.HasPrefix(strings.ToLower(name), "readme") || !strings.HasSuffix(name, ".md") {
			continue
		}
		rel := strings.TrimPrefix(item.Path, "stock-report/")
		stem := strings.TrimSuffix(name, ".md")
		date := dateOf(rel, stem)
		if date == "" {
			continue
		}
		kind, label := classify(name)
		order, ok := kindOrders[kind]
		if !ok {
			order = otherOrder
		}
		rows = append(rows, row{
			Name: name, Date: date, Title: strings.SplitN(stem, "_", 2)[0],
			Kind: kind, KindLabel: label, Order: order,
			GeneratedAt: generatedAt(stem, now),
			Size:        item.Size,
			Mtime:       now.In(timeutil.CN).Format("2006-01-02 15:04:05"),
			path:        item.Path, source: "github",
		})
	}
	sortRows(rows)
	s.mu.Lock()
	s.cache, s.cacheAt = rows, time.Now()
	s.mu.Unlock()
	return rows, nil
}

// days 返回日期树、总数、最新日期与缺报提示。
func (s *Service) Days(ctx context.Context) (map[string]any, error) {
	rows, source, err := s.scan(ctx)
	if err != nil {
		return nil, err
	}
	groups := make(map[string]*dayGroup)
	order := make([]string, 0)
	for _, r := range rows {
		g, ok := groups[r.Date]
		if !ok {
			y, _ := strconv.Atoi(r.Date[:4])
			m, _ := strconv.Atoi(r.Date[5:7])
			d, _ := strconv.Atoi(r.Date[8:10])
			g = &dayGroup{Date: r.Date, Year: y, Month: m, Day: d, Kinds: []map[string]any{}}
			groups[r.Date] = g
			order = append(order, r.Date)
		}
		g.Count++
		g.Kinds = append(g.Kinds, map[string]any{
			"kind": r.Kind, "label": r.KindLabel, "name": r.Name, "title": r.Title,
		})
	}
	items := make([]*dayGroup, 0, len(order))
	for _, d := range order {
		items = append(items, groups[d])
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Date > items[j].Date })

	present := make(map[string]bool, len(items))
	for _, it := range items {
		sort.Slice(it.Kinds, func(i, j int) bool {
			oi, oj := kindOrderOf(it.Kinds[i]), kindOrderOf(it.Kinds[j])
			if oi != oj {
				return oi < oj
			}
			return it.Kinds[i]["name"].(string) < it.Kinds[j]["name"].(string)
		})
		present[it.Date] = true
	}

	var latest any
	if len(items) > 0 {
		latest = items[0].Date
	}
	return map[string]any{
		"days":          items,
		"total_days":    len(items),
		"total_reports": len(rows),
		"latest":        latest,
		"source":        source,
		"missing":       s.missingDays(ctx, present),
	}, nil
}

// Day 返回某日的报告列表。
func (s *Service) Day(ctx context.Context, date string) (map[string]any, error) {
	if !dateParam.MatchString(date) {
		return nil, apperr.BadRequest("日期格式应为 YYYY-MM-DD")
	}
	rows, _, err := s.scan(ctx)
	if err != nil {
		return nil, err
	}
	filtered := make([]row, 0)
	for _, r := range rows {
		if r.Date == date {
			filtered = append(filtered, r)
		}
	}
	if len(filtered) == 0 {
		return nil, apperr.NotFound(date + " 没有报告")
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Order != filtered[j].Order {
			return filtered[i].Order < filtered[j].Order
		}
		return filtered[i].Name < filtered[j].Name
	})
	reports := make([]map[string]any, 0, len(filtered))
	for _, r := range filtered {
		reports = append(reports, r.public())
	}
	return map[string]any{"date": date, "reports": reports}, nil
}

// Content 返回某份报告的内容与元信息（含路径穿越防护）。
func (s *Service) Content(ctx context.Context, date, name string) (map[string]any, error) {
	if !dateParam.MatchString(date) {
		return nil, apperr.BadRequest("日期格式应为 YYYY-MM-DD")
	}
	if !strings.HasSuffix(name, ".md") || strings.ContainsAny(name, "/\\\x00") || name == "." || name == ".." {
		return nil, apperr.BadRequest("非法的报告文件名")
	}

	var (
		content   string
		kind      string
		kindLabel string
		mtime     time.Time
	)

	base := s.reportDir()
	if base != "" {
		baseResolved, err := filepath.EvalSymlinks(base)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		path := filepath.Join(baseResolved, date[:4], date[5:7], date[8:10], name)
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || resolved == baseResolved ||
			!strings.HasPrefix(resolved, baseResolved+string(os.PathSeparator)) {
			return nil, apperr.NotFound("报告不存在")
		}
		info, err := os.Stat(resolved)
		if err != nil || !info.Mode().IsRegular() {
			return nil, apperr.NotFound("报告不存在")
		}
		raw, err := os.ReadFile(resolved)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		content = string(raw)
		kind, kindLabel = classify(name)
		mtime = info.ModTime()
	} else {
		rows, _, err := s.scan(ctx)
		if err != nil {
			return nil, err
		}
		var found *row
		for i := range rows {
			if rows[i].Date == date && rows[i].Name == name {
				found = &rows[i]
				break
			}
		}
		if found == nil {
			return nil, apperr.NotFound("报告不存在")
		}
		content, err = s.gh.Content(ctx, found.path)
		if err != nil {
			return nil, apperr.Upstream("报告内容获取失败", err)
		}
		kind, kindLabel = found.Kind, found.KindLabel
		mtime = s.now()
	}

	stem := strings.TrimSuffix(name, ".md")
	return map[string]any{
		"name": name, "date": date, "title": strings.SplitN(stem, "_", 2)[0],
		"kind": kind, "kind_label": kindLabel,
		"generated_at": generatedAt(stem, mtime),
		"mtime":        mtime.In(timeutil.CN).Format("2006-01-02 15:04:05"),
		"size":         len([]byte(content)),
		"chars":        utf8.RuneCountInString(content),
		"lines":        strings.Count(content, "\n") + 1,
		"content":      content,
	}, nil
}

// Search 在报告正文中检索关键词。
func (s *Service) Search(ctx context.Context, q string, limit int) (map[string]any, error) {
	kw := strings.TrimSpace(q)
	if kw == "" {
		return map[string]any{"q": q, "items": []map[string]any{}, "total": 0, "date_hits": map[string]int{}}, nil
	}
	if utf8.RuneCountInString(kw) > 50 {
		return nil, apperr.Validation("q: 长度不能超过 50")
	}
	if limit < 1 || limit > 100 {
		return nil, apperr.Validation("limit: 必须在 1-100 之间")
	}

	rows, source, err := s.scan(ctx)
	if err != nil {
		return nil, err
	}
	sorted := make([]row, len(rows))
	copy(sorted, rows)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Date != sorted[j].Date {
			return sorted[i].Date > sorted[j].Date
		}
		return sorted[i].Order > sorted[j].Order
	})

	needle := strings.ToLower(kw)
	needleRunes := utf8.RuneCountInString(kw)
	items := make([]map[string]any, 0, limit)
	dateHits := make(map[string]int)
	total := 0

	// 本地文件并发读取（IO bound），结果按下标保存以保持既有顺序。
	texts := make([]string, len(sorted))
	readOK := make([]bool, len(sorted))
	if source == "local" {
		const workers = 8
		sem := make(chan struct{}, workers)
		var wg sync.WaitGroup
		for i := range sorted {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int) {
				defer wg.Done()
				defer func() { <-sem }()
				if raw, err := os.ReadFile(sorted[i].path); err == nil {
					texts[i] = string(raw)
					readOK[i] = true
				}
			}(i)
		}
		wg.Wait()
	}

	for i, r := range sorted {
		var text string
		if source == "local" {
			if !readOK[i] {
				continue
			}
			text = texts[i]
		} else {
			t, err := s.gh.Content(ctx, r.path)
			if err != nil {
				continue
			}
			text = t
		}

		bytePos := strings.Index(strings.ToLower(text), needle)
		if bytePos < 0 {
			continue
		}
		total++
		dateHits[r.Date]++

		if len(items) >= limit {
			continue
		}
		runes := []rune(text)
		startChar := utf8.RuneCountInString(text[:bytePos])
		start := maxInt(0, startChar-40)
		end := startChar + needleRunes + 80
		if end > len(runes) {
			end = len(runes)
		}
		snippet := strings.TrimSpace(strings.ReplaceAll(string(runes[start:end]), "\n", " "))
		items = append(items, map[string]any{
			"date": r.Date, "name": r.Name, "title": r.Title,
			"kind": r.Kind, "kind_label": r.KindLabel,
			"generated_at": r.GeneratedAt, "snippet": snippet,
		})
	}
	return map[string]any{"q": kw, "items": items, "total": total, "date_hits": dateHits}, nil
}

// missingDays 返回最近应有却缺失的复盘日期（新 → 旧）。
func (s *Service) missingDays(ctx context.Context, present map[string]bool) []map[string]any {
	out := make([]map[string]any, 0)
	for _, d := range s.expectedDates(ctx, missingLookback, s.now()) {
		if present[d] {
			continue
		}
		wd := "周一"
		if t, err := time.ParseInLocation("2006-01-02", d, timeutil.CN); err == nil {
			// time.Weekday 以周日为 0；原实现用 Python weekday()（周一为 0）。
			idx := (int(t.Weekday()) + 6) % 7
			wd = "周" + string([]rune(weekdayCN)[idx])
		}
		out = append(out, map[string]any{
			"date": d, "weekday": wd,
			"dir": fmt.Sprintf("stock-report/%s/%s/%s/", d[:4], d[5:7], d[8:10]),
		})
	}
	return out
}

// expectedDates 返回最近 lookback 个「本应有报告」的交易日（新 → 旧）。
// 交易日当天需过 15:30 才算应有报告。
func (s *Service) expectedDates(ctx context.Context, lookback int, now time.Time) []string {
	now = now.In(timeutil.CN)
	today := now.Format(timeutil.DateLayout)
	includeToday := now.Hour()*100+now.Minute() >= reportDeadlineHM && s.isOpenDay(ctx, now)

	raw := make([]string, 0, lookback+1)
	if s.st != nil {
		if days, err := s.st.RecentTradingDays(ctx, today, lookback+1); err == nil {
			raw = days
		}
	}
	if len(raw) == 0 {
		d := now
		for len(raw) < lookback+1 {
			if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
				raw = append(raw, d.Format(timeutil.DateLayout))
			}
			d = d.AddDate(0, 0, -1)
		}
	}
	if !includeToday {
		filtered := raw[:0]
		for _, d := range raw {
			if d < today {
				filtered = append(filtered, d)
			}
		}
		raw = filtered
	}
	if len(raw) > lookback {
		raw = raw[:lookback]
	}
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		out = append(out, d[:4]+"-"+d[4:6]+"-"+d[6:])
	}
	return out
}

// isOpenDay 以 trade_calendar 为准，未收录时退回周一~周五。
func (s *Service) isOpenDay(ctx context.Context, t time.Time) bool {
	if s.st != nil {
		if open, err := s.st.IsTradingDay(ctx, t.Format(timeutil.DateLayout)); err == nil && open != nil {
			return *open
		}
	}
	return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
}

func kindOrderOf(m map[string]any) int {
	kind, _ := m["kind"].(string)
	if o, ok := kindOrders[kind]; ok {
		return o
	}
	return otherOrder
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
