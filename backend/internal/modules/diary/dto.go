package diary

import (
	"encoding/json"
	"strconv"
	"strings"
)

// OptFloat 接受数字、null 或空字符串（前端清空 number 输入框时提交 ""）。
type OptFloat struct {
	Set   bool
	Value float64
}

// UnmarshalJSON 实现空字符串按 null 处理。
func (o *OptFloat) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == `""` {
		return nil
	}
	if unquoted, err := strconv.Unquote(s); err == nil {
		s = unquoted
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	o.Set, o.Value = true, v
	return nil
}

// SaveInput 是保存日记的请求体。
type SaveInput struct {
	Date       string   `json:"date"`
	Mood       *string  `json:"mood"`
	Rating     *int     `json:"rating"`
	MarketNote *string  `json:"market_note"`
	TradeNote  *string  `json:"trade_note"`
	Reflect    *string  `json:"reflect"`
	Plan       *string  `json:"plan"`
	Tags       *string  `json:"tags"`
	ProfitPct  OptFloat `json:"profit_pct"`
}

// AutoFillInput 是自动填充请求。
type AutoFillInput struct {
	Date string `json:"date"`
}

// ImportInput 是导入请求：rows 中每项要么是含 date 的日记，要么是
// {_raw, _fmt} 文本片段（md / txt）。
type ImportInput struct {
	Rows []map[string]any `json:"rows"`
}

// Export 是导出结果。
type Export struct {
	Content     []byte
	ContentType string
	Filename    string
}

// MoodChoices 是合法情绪值。
var MoodChoices = map[string]bool{
	"climax": true, "ebb": true, "ice": true, "calm": true, "warm": true, "rally": true,
}

// MoodLabels 是情绪中文名。
var MoodLabels = map[string]string{
	"climax": "情绪高潮",
	"ebb":    "退潮",
	"ice":    "冰点",
	"calm":   "平静",
	"warm":   "回暖",
	"rally":  "主升",
}

// moodKeys 返回固定顺序的情绪键（用于错误消息）。
func moodKeys() []string {
	return []string{"calm", "climax", "ebb", "ice", "rally", "warm"}
}

// MarshalJSON 让 OptFloat 只输出数字（未设置时输出 null）。
func (o OptFloat) MarshalJSON() ([]byte, error) {
	if !o.Set {
		return []byte("null"), nil
	}
	return json.Marshal(o.Value)
}
