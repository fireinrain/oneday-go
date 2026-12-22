package strategy

import "sort"

// NegativeInput 是负面清单判定输入。
type NegativeInput struct {
	Code        string
	Name        string
	IsZT        bool
	BreakCount  *int
	Turnover    *float64
	FloatMV     *float64
	Amount      *float64
	Consecutive *int
	FirstSeal   string
	IsBreakPool bool
}

// NegativeCheck 返回 (是否否决, 全部标记)。
//
// 原实现返回 set，顺序不确定；这里排序后返回，保证 API 输出稳定。
func NegativeCheck(in NegativeInput) (bool, []string) {
	rejects := make(map[string]bool)
	warns := make(map[string]bool)

	if IsST(in.Name) {
		rejects["ST股/退市风险"] = true
	}
	if in.Amount != nil && *in.Amount < 50_000_000 {
		rejects["流动性匮乏(成交额<5000万)"] = true
	}
	if in.IsZT && in.Consecutive != nil && *in.Consecutive >= 2 {
		if in.Turnover != nil && *in.Turnover < 0.02 && in.FirstSeal != "" &&
			len(in.FirstSeal) >= 2 && in.FirstSeal[:2] == "09" {
			rejects["疑似一字独食(开盘一字+极低换手)"] = true
		}
	}
	if in.Consecutive != nil && *in.Consecutive >= 6 {
		rejects["连板高度>=6透支风险"] = true
	}

	if in.IsBreakPool && !in.IsZT {
		if in.BreakCount != nil && *in.BreakCount >= 2 {
			warns["炸板未回封(警惕)"] = true
		} else {
			warns["高位炸板需次日验证"] = true
		}
	}
	if in.Turnover != nil && *in.Turnover > 25 && !in.IsZT {
		warns["超爆量分歧(>25%)"] = true
	}

	flags := make([]string, 0, len(rejects)+len(warns))
	for k := range rejects {
		flags = append(flags, k)
	}
	for k := range warns {
		flags = append(flags, k)
	}
	sort.Strings(flags)
	return len(rejects) > 0, flags
}
