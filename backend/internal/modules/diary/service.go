// Package diary 迁移复盘日记模块。
//
// 端点与原 Python 实现一致（/api/diary）：
// 保存、按日读取、分页列表、删除、情绪选项、盈利曲线、自动填充、
// 导入导出、清空。
package diary

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// AutoFillFunc 返回某日市场指标（zt_count/dt_count/seal_rate/total_amount）。
// 由路由层注入，避免 diary 直接依赖 review。
type AutoFillFunc func(ctx context.Context, date string) map[string]any

// Filter 是日记列表筛选条件（与 store.DiaryFilter 字段一致，供 HTTP 层使用）。
type Filter = store.DiaryFilter

// Service 是日记业务逻辑。
type Service struct {
	store    Store
	autoFill AutoFillFunc
}

// NewService 创建服务；autoFill 可为 nil。
func NewService(st Store, autoFill AutoFillFunc) *Service {
	return &Service{store: st, autoFill: autoFill}
}

// AutoFill 计算自动填充字段（缺失为 nil）。
func (s *Service) AutoFill(ctx context.Context, date string) map[string]any {
	row := map[string]any{
		"zt_count": nil, "dt_count": nil, "seal_rate": nil, "total_amount": nil,
	}
	if s.autoFill == nil {
		return row
	}
	for k, v := range s.autoFill(ctx, date) {
		row[k] = v
	}
	return row
}

// Save 保存或更新日记，返回 {id,date}。
func (s *Service) Save(ctx context.Context, in SaveInput) (map[string]any, error) {
	if strings.TrimSpace(in.Date) == "" {
		return nil, apperr.Validation("date: 必填")
	}
	if in.Mood != nil && *in.Mood != "" && !MoodChoices[*in.Mood] {
		return nil, apperr.BadRequest("mood 须为 " + strings.Join(moodKeys(), ", "))
	}
	if in.Rating != nil && (*in.Rating < 1 || *in.Rating > 5) {
		return nil, apperr.Validation("rating: 必须在 1-5 之间")
	}

	row := map[string]any{"date": in.Date}
	if in.Mood != nil {
		row["mood"] = *in.Mood
	}
	if in.Rating != nil {
		row["rating"] = *in.Rating
	}
	for k, v := range map[string]*string{
		"market_note": in.MarketNote,
		"trade_note":  in.TradeNote,
		"reflect":     in.Reflect,
		"plan":        in.Plan,
		"tags":        in.Tags,
	} {
		if v != nil {
			row[k] = *v
		}
	}
	if in.ProfitPct.Set {
		row["profit_pct"] = in.ProfitPct.Value
	}
	for k, v := range s.AutoFill(ctx, in.Date) {
		if v != nil {
			row[k] = v
		}
	}

	id, err := s.store.SaveDiary(ctx, row)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"id": id, "date": in.Date}, nil
}

// Get 返回某日日记（不存在时 diary 为 null）。
func (s *Service) Get(ctx context.Context, date string) (map[string]any, error) {
	row, err := s.store.GetDiary(ctx, date)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"diary": row}, nil
}

// List 返回分页列表。page 会被夹到 [1, pages]，page_size 夹到 [1, 200]。
func (s *Service) List(ctx context.Context, f Filter, page, pageSize int) (items []map[string]any, total, pages int, err error) {
	if pageSize < 1 {
		pageSize = 1
	}
	if pageSize > 200 {
		pageSize = 200
	}
	total, err = s.store.CountDiaries(ctx, f)
	if err != nil {
		return nil, 0, 0, apperr.Internal(err)
	}
	pages = (total + pageSize - 1) / pageSize
	if pages < 1 {
		pages = 1
	}
	if page < 1 {
		page = 1
	}
	if page > pages {
		page = pages
	}
	items, err = s.store.ListDiaries(ctx, f, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, 0, apperr.Internal(err)
	}
	return items, total, pages, nil
}

// Delete 删除某日日记。
func (s *Service) Delete(ctx context.Context, date string) error {
	ok, err := s.store.DeleteDiary(ctx, date)
	if err != nil {
		return apperr.Internal(err)
	}
	if !ok {
		return apperr.NotFound("日记不存在")
	}
	return nil
}

// Clear 清空全部日记，返回删除数量。
func (s *Service) Clear(ctx context.Context) (int, error) {
	n, err := s.store.ClearDiaries(ctx)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	return n, nil
}

// ProfitSeries 返回盈利点曲线数据。
func (s *Service) ProfitSeries(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.store.ProfitSeries(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return rows, nil
}

// Export 生成 json / md / txt 导出内容。
func (s *Service) Export(ctx context.Context, format string) (Export, error) {
	rows, err := s.store.ExportAllDiaries(ctx)
	if err != nil {
		return Export{}, apperr.Internal(err)
	}
	if len(rows) == 0 {
		return Export{}, apperr.BadRequest("暂无日记可导出")
	}

	if format == "json" {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rows); err != nil {
			return Export{}, apperr.Internal(err)
		}
		return Export{
			Content:     []byte(strings.TrimRight(b.String(), "\n")),
			ContentType: "application/json",
			Filename:    "diary_export.json",
		}, nil
	}

	isMD := format == "md"
	lines := make([]string, 0, len(rows)*8)
	for _, r := range rows {
		d := dbval.String(r, "date")
		ds := d
		if len(d) == 8 {
			ds = d[:4] + "-" + d[4:6] + "-" + d[6:8]
		}
		moodLabel := MoodLabels[dbval.String(r, "mood")]
		rating := dbval.Int(r, "rating")
		stars := ""
		if rating > 0 {
			stars = strings.Repeat("★", rating) + strings.Repeat("☆", 5-rating)
		}

		if isMD {
			lines = append(lines, "## "+ds)
			meta := make([]string, 0, 6)
			if moodLabel != "" {
				meta = append(meta, "情绪："+moodLabel)
			}
			if stars != "" {
				meta = append(meta, "评级："+stars)
			}
			if v := r["zt_count"]; v != nil {
				meta = append(meta, fmt.Sprintf("涨停：%v", v))
			}
			if v := r["dt_count"]; v != nil {
				meta = append(meta, fmt.Sprintf("跌停：%v", v))
			}
			if v := dbval.AsFloat(r["seal_rate"]); v != nil {
				meta = append(meta, fmt.Sprintf("封板率：%.1f%%", *v))
			}
			if v := dbval.AsFloat(r["total_amount"]); v != nil {
				meta = append(meta, "成交额："+fmtAmount(*v))
			}
			if len(meta) > 0 {
				lines = append(lines, "> "+strings.Join(meta, " | "))
			}
			appendMD := func(title, key string) {
				if t := dbval.String(r, key); t != "" {
					lines = append(lines, "\n### "+title+"\n"+t)
				}
			}
			appendMD("市场环境", "market_note")
			appendMD("操作回顾", "trade_note")
			appendMD("心得反思", "reflect")
			appendMD("明日计划", "plan")
			if tags := dbval.String(r, "tags"); tags != "" {
				lines = append(lines, "\n标签："+tags)
			}
			lines = append(lines, "\n---\n")
			continue
		}

		lines = append(lines, "========== "+ds+" ==========")
		if moodLabel != "" {
			lines = append(lines, "情绪: "+moodLabel)
		}
		if stars != "" {
			lines = append(lines, "评级: "+stars)
		}
		if v := r["zt_count"]; v != nil {
			lines = append(lines, fmt.Sprintf("涨停: %v", v))
		}
		if v := r["dt_count"]; v != nil {
			lines = append(lines, fmt.Sprintf("跌停: %v", v))
		}
		if v := dbval.AsFloat(r["seal_rate"]); v != nil {
			lines = append(lines, fmt.Sprintf("封板率: %.1f%%", *v))
		}
		if v := dbval.AsFloat(r["total_amount"]); v != nil {
			lines = append(lines, "成交额: "+fmtAmount(*v))
		}
		appendTXT := func(title, key string) {
			if t := dbval.String(r, key); t != "" {
				lines = append(lines, "\n["+title+"]\n"+t)
			}
		}
		appendTXT("市场环境", "market_note")
		appendTXT("操作回顾", "trade_note")
		appendTXT("心得反思", "reflect")
		appendTXT("明日计划", "plan")
		if tags := dbval.String(r, "tags"); tags != "" {
			lines = append(lines, "\n标签: "+tags)
		}
		lines = append(lines, "")
	}

	ext, media := "txt", "text/plain"
	if isMD {
		ext, media = "md", "text/markdown"
	}
	return Export{
		Content:     []byte(strings.Join(lines, "\n")),
		ContentType: media,
		Filename:    "diary_export." + ext,
	}, nil
}

// Import 导入结构化行或 _raw/_fmt 文本。
func (s *Service) Import(ctx context.Context, in ImportInput) (int, error) {
	if len(in.Rows) == 0 {
		return 0, apperr.BadRequest("需要 rows 数组")
	}
	parsed := make([]map[string]any, 0, len(in.Rows))
	for _, r := range in.Rows {
		raw, _ := r["_raw"].(string)
		fm, _ := r["_fmt"].(string)
		if raw != "" && fm != "" {
			parsed = append(parsed, parseRawImport(raw, fm)...)
			continue
		}
		if _, ok := r["date"]; ok {
			parsed = append(parsed, r)
		}
	}
	if len(parsed) == 0 {
		return 0, apperr.BadRequest("未找到有效日记数据")
	}
	n, err := s.store.ImportDiaries(ctx, parsed)
	if err != nil {
		return n, apperr.Internal(err)
	}
	return n, nil
}

var (
	mdHeaderRe  = regexp.MustCompile(`## (\d{4}-\d{2}-\d{2})`)
	txtHeaderRe = regexp.MustCompile(`========== (\d{4}-\d{2}-\d{2}) ==========`)
)

func parseRawImport(text, format string) []map[string]any {
	results := make([]map[string]any, 0)
	switch format {
	case "md":
		for _, sec := range splitSections(text, mdHeaderRe) {
			ds := strings.ReplaceAll(sec.date, "-", "")
			body := sec.body
			row := map[string]any{"date": ds}
			if m := regexp.MustCompile(`情绪[：:]\s*(\S+)`).FindStringSubmatch(body); m != nil {
				for k, v := range MoodLabels {
					if v == m[1] {
						row["mood"] = k
						break
					}
				}
			}
			if m := regexp.MustCompile(`评级[：:]\s*(★+)`).FindStringSubmatch(body); m != nil {
				row["rating"] = len([]rune(m[1]))
			}
			for _, sec := range []struct{ name, key string }{
				{"市场环境", "market_note"}, {"操作回顾", "trade_note"},
				{"心得反思", "reflect"}, {"明日计划", "plan"},
			} {
				if v, ok := mdSection(body, sec.name); ok {
					row[sec.key] = v
				}
			}
			if m := regexp.MustCompile(`标签[：:]\s*(.+)`).FindStringSubmatch(body); m != nil {
				row["tags"] = strings.TrimSpace(m[1])
			}
			results = append(results, row)
		}
	case "txt":
		for _, sec := range splitSections(text, txtHeaderRe) {
			ds := strings.ReplaceAll(sec.date, "-", "")
			body := sec.body
			row := map[string]any{"date": ds}
			if m := regexp.MustCompile(`情绪:\s*(\S+)`).FindStringSubmatch(body); m != nil {
				for k, v := range MoodLabels {
					if v == m[1] {
						row["mood"] = k
						break
					}
				}
			}
			if m := regexp.MustCompile(`评级:\s*(★+)`).FindStringSubmatch(body); m != nil {
				row["rating"] = len([]rune(m[1]))
			}
			for _, sec := range []struct{ name, key string }{
				{"[市场环境]", "market_note"}, {"[操作回顾]", "trade_note"},
				{"[心得反思]", "reflect"}, {"[明日计划]", "plan"},
			} {
				if v, ok := txtSection(body, sec.name); ok {
					row[sec.key] = v
				}
			}
			if m := regexp.MustCompile(`标签:\s*(.+)`).FindStringSubmatch(body); m != nil {
				row["tags"] = strings.TrimSpace(m[1])
			}
			results = append(results, row)
		}
	}
	return results
}

func fmtAmount(amt float64) string {
	if amt >= 10000 {
		return fmt.Sprintf("%.1f万亿", amt/10000)
	}
	return fmt.Sprintf("%.0f亿", amt)
}

// mdSection 提取 `### name` 之后到下一个 `###` 或 `---` 之前的内容。
// Go 的 RE2 不支持 lookahead，因此手工定位终止符。
func mdSection(body, name string) (string, bool) {
	marker := "### " + name + "\n"
	i := strings.Index(body, marker)
	if i < 0 {
		return "", false
	}
	rest := body[i+len(marker):]
	cut := len(rest)
	// 终止符：下一个小节、分隔线，或标签行。
	// 原实现没有把标签行当作终止符，导致最后一个小节吞掉标签（已批准修复，D-019）。
	for _, term := range []string{"\n###", "\n---", "\n标签：", "\n标签:"} {
		if j := strings.Index(rest, term); j >= 0 && j < cut {
			cut = j
		}
	}
	if cut == 0 {
		return "", false // 对应 Python 的 .+?
	}
	return strings.TrimSpace(rest[:cut]), true
}

// txtSection 提取 `[name]` 之后到下一个 `[` 之前的内容。
func txtSection(body, name string) (string, bool) {
	marker := name + "\n"
	i := strings.Index(body, marker)
	if i < 0 {
		return "", false
	}
	rest := body[i+len(marker):]
	cut := len(rest)
	// 同样把标签行作为终止符（D-019）。
	for _, term := range []string{"\n[", "\n标签：", "\n标签:"} {
		if j := strings.Index(rest, term); j >= 0 && j < cut {
			cut = j
		}
	}
	if cut == 0 {
		return "", false
	}
	return strings.TrimSpace(rest[:cut]), true
}

type section struct {
	date string
	body string
}

// splitSections 按带捕获组的标题正则切分。
// Go 的 regexp.Split 不会返回捕获组（与 Python re.split 不同），因此手工切。
func splitSections(text string, re *regexp.Regexp) []section {
	locs := re.FindAllStringSubmatchIndex(text, -1)
	out := make([]section, 0, len(locs))
	for i, loc := range locs {
		start := loc[1]
		end := len(text)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		out = append(out, section{date: text[loc[2]:loc[3]], body: text[start:end]})
	}
	return out
}
