// Package stockcode 提供全系统统一的证券代码识别与北交所排除规则。
//
// 业务硬规定：oneday-go 只处理沪深股票（含主板、创业板、科创板）及
// 沪深 ETF/LOF 等非北交所标的，不处理任何北交所、北证、新三板内容。
// 本包是唯一的代码识别入口，所有数据源、入库、查询、策略、回测、问财
// 与前端交互校验都应复用这里的规则，避免各模块各自硬编码前缀造成遗漏。
package stockcode

import (
	"net/url"
	"regexp"
	"strings"
)

// beijingPrefixes 是北交所/新三板代码前缀。
//
//   - 4 开头：43/83/87/88 等老三板/新三板代码；
//   - 8 开头：83/87/88 等新三板/BJ 代码；
//   - 92 开头：920 等新北交所代码。
//
// 沪深 A 股、ETF/LOF 不存在 4/8/92 开头的六位代码，因此这些前缀可以
// 作为全系统统一排除条件。
var beijingPrefixes = []string{"4", "8", "92"}

var sixDigits = regexp.MustCompile(`^\d{6}$`)

// Normalize 归一化证券代码：去除前后空白、常见市场前缀（SH/SZ/BJ）
// 与后缀（.SH/.SZ/.BJ）。无法识别为 6 位数字时返回空串。
func Normalize(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	// 兼容 URL 编码的代码（例如 600000.SH 被编码）。
	if unescaped, err := url.QueryUnescape(s); err == nil {
		s = strings.ToUpper(strings.TrimSpace(unescaped))
	}
	for _, suffix := range []string{".SH", ".SZ", ".BJ", ".BSE"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSuffix(s, suffix)
			break
		}
	}
	for _, prefix := range []string{"SH", "SZ", "BJ", "BSE"} {
		if strings.HasPrefix(s, prefix) && len(s) > len(prefix) {
			candidate := s[len(prefix):]
			if sixDigits.MatchString(candidate) {
				s = candidate
				break
			}
		}
	}
	if !sixDigits.MatchString(s) {
		return ""
	}
	return s
}

// IsBeijing 判断原始代码是否属于北交所/北证/新三板标的。
//
// 除标准 6 位代码外，显式带 BJ/BSE 市场标识的代码也直接视为北交所，
// 即使代码本身不是常见前缀，避免通过市场前缀绕过排除规则。
func IsBeijing(raw string) bool {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	if strings.Contains(s, ".BJ") || strings.Contains(s, ".BSE") ||
		strings.HasPrefix(s, "BJ") || strings.HasPrefix(s, "BSE") {
		return true
	}
	code := Normalize(s)
	if code == "" {
		return false
	}
	for _, prefix := range beijingPrefixes {
		if strings.HasPrefix(code, prefix) {
			return true
		}
	}
	return false
}

// IsBeijingMarket 判断市场标识是否为北交所。
func IsBeijingMarket(market string) bool {
	switch strings.ToLower(strings.TrimSpace(market)) {
	case "bj", "bse", "beijing", "北交所", "北证":
		return true
	default:
		return false
	}
}

// IsExcludedCode 是全系统统一的排除判断：北交所/北证/新三板代码返回 true。
// 非 6 位代码不在此处判定，由调用方按现有参数校验处理。
func IsExcludedCode(raw string) bool {
	return IsBeijing(raw)
}

// ContainsBeijingText 判断文本是否包含北交所/北证/新三板相关关键词。
// 用于问财问句、订阅名称、电报标题/正文等文本内容的硬过滤。
func ContainsBeijingText(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	lower := strings.ToLower(text)
	for _, kw := range []string{
		"北交所", "北证", "新三板", "北京证券交易所",
		"bse", "beijing stock exchange",
	} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// SQLNotExcluded 返回对指定代码列做北交所排除的 SQL 谓词。
//
// column 必须是内部常量列名（如 "code"、"a.code"），不得来自请求输入；
// 本函数会拒绝含空白、引号、分号等异常字符的列名并退化为恒真/恒假安全条件。
func SQLNotExcluded(column string) string {
	if !sqlColumnRe.MatchString(column) {
		return "1=0"
	}
	// 4/8/92 开头覆盖北交所/新三板全部代码；%.BJ 兼容带后缀存储的旧数据。
	return "NOT (" + column + " LIKE '4%' OR " + column + " LIKE '8%' OR " +
		column + " LIKE '92%' OR " + column + " LIKE '%.BJ')"
}

var sqlColumnRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)?$`)
