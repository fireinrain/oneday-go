package wencai

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var stockCodeRe = regexp.MustCompile(`(?:^|[^0-9])(\d{6})(?:[^0-9]|$)`)

// extractStockCode 从行里识别 6 位股票代码（兼容 605555.SH / 605555 / code 字段）。
func extractStockCode(row map[string]any) string {
	for _, key := range []string{"股票代码", "代码", "code", "证券代码"} {
		if v, ok := row[key]; ok {
			if code := matchStockCode(valueText(v)); code != "" {
				return code
			}
		}
	}
	// 兜底：按 key 排序扫描以保持结果稳定
	keys := make([]string, 0, len(row))
	for k := range row {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !strings.Contains(k, "代码") {
			continue
		}
		if code := matchStockCode(valueText(row[k])); code != "" {
			return code
		}
	}
	return ""
}

func matchStockCode(s string) string {
	m := stockCodeRe.FindStringSubmatch(s)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}

func valueText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	default:
		return strings.TrimSpace(fmt.Sprint(t))
	}
}

// rowString 先找精确匹配的 key，再按前缀匹配（keys 顺序即优先级，每级按 key 排序保证稳定）。
func rowString(row map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := row[key]; ok {
			if s := strings.TrimSpace(valueText(v)); s != "" {
				return s
			}
		}
	}
	for _, key := range keys {
		candidates := make([]string, 0)
		for k := range row {
			if strings.HasPrefix(k, key) {
				candidates = append(candidates, k)
			}
		}
		sort.Strings(candidates)
		for _, k := range candidates {
			if s := strings.TrimSpace(valueText(row[k])); s != "" {
				return s
			}
		}
	}
	return ""
}

func toFloat(v any) *float64 {
	if v == nil {
		return nil
	}
	var f float64
	switch t := v.(type) {
	case float64:
		f = t
	case float32:
		f = float64(t)
	case int:
		f = float64(t)
	case int64:
		f = float64(t)
	case json.Number:
		n, err := t.Float64()
		if err != nil {
			return nil
		}
		f = n
	case string:
		s := strings.TrimSpace(t)
		s = strings.TrimSuffix(s, "%")
		s = strings.ReplaceAll(s, ",", "")
		if s == "" || s == "-" || s == "--" {
			return nil
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil
		}
		f = n
	default:
		return nil
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

func rowFloat(row map[string]any, keys ...string) *float64 {
	for _, key := range keys {
		if v, ok := row[key]; ok {
			if f := toFloat(v); f != nil {
				return f
			}
		}
	}
	for _, key := range keys {
		candidates := make([]string, 0)
		for k := range row {
			if strings.HasPrefix(k, key) {
				candidates = append(candidates, k)
			}
		}
		sort.Strings(candidates)
		for _, k := range candidates {
			if f := toFloat(row[k]); f != nil {
				return f
			}
		}
	}
	return nil
}

// klineClose / klineDate 读取 daily_kline 行里的收盘价与日期。
func mapFloat(m map[string]any, key string) *float64 {
	if m == nil {
		return nil
	}
	return toFloat(m[key])
}

func mapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	return strings.TrimSpace(valueText(m[key]))
}

func roundTo(v float64, places int) float64 {
	p := math.Pow10(places)
	return math.Round(v*p) / p
}
