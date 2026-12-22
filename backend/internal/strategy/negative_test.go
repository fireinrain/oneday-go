package strategy

import "testing"

func TestNegativeCheck(t *testing.T) {
	cases := []struct {
		name       string
		in         NegativeInput
		wantReject bool
		wantFlag   string
	}{
		{
			name:       "ST 否决",
			in:         NegativeInput{Name: "*ST测试"},
			wantReject: true,
			wantFlag:   "ST股/退市风险",
		},
		{
			name:       "流动性否决",
			in:         NegativeInput{Amount: fp(40_000_000)},
			wantReject: true,
			wantFlag:   "流动性匮乏(成交额<5000万)",
		},
		{
			name:       "连板透支否决",
			in:         NegativeInput{Consecutive: ip(6)},
			wantReject: true,
			wantFlag:   "连板高度>=6透支风险",
		},
		{
			name:       "一字独食否决",
			in:         NegativeInput{IsZT: true, Consecutive: ip(2), Turnover: fp(0.01), FirstSeal: "093000"},
			wantReject: true, wantFlag: "疑似一字独食(开盘一字+极低换手)",
		},
		{
			name:       "炸板警示",
			in:         NegativeInput{IsBreakPool: true, IsZT: false, BreakCount: ip(2)},
			wantReject: false, wantFlag: "炸板未回封(警惕)",
		},
		{
			name:       "爆量警示",
			in:         NegativeInput{Turnover: fp(30), IsZT: false},
			wantReject: false, wantFlag: "超爆量分歧(>25%)",
		},
		{
			name:       "干净",
			in:         NegativeInput{Name: "浦发银行", Amount: fp(1e9), Turnover: fp(5)},
			wantReject: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rejected, flags := NegativeCheck(tc.in)
			if rejected != tc.wantReject {
				t.Fatalf("rejected = %v, want %v", rejected, tc.wantReject)
			}
			if tc.wantFlag == "" {
				if len(flags) != 0 {
					t.Fatalf("flags = %v", flags)
				}
				return
			}
			found := false
			for _, f := range flags {
				if f == tc.wantFlag {
					found = true
				}
			}
			if !found {
				t.Fatalf("flags = %v, missing %q", flags, tc.wantFlag)
			}
		})
	}
}

func TestNegativeCheckWarnBreakCount(t *testing.T) {
	// 炸板池且非涨停、炸板次数 0~1 → 「高位炸板需次日验证」。
	_, flags := NegativeCheck(NegativeInput{IsBreakPool: true, IsZT: false, BreakCount: ip(1)})
	if len(flags) != 1 || flags[0] != "高位炸板需次日验证" {
		t.Fatalf("flags = %v", flags)
	}
}
