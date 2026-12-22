package xuanxue

import "testing"

// 锚点矩阵来自原项目 docs，并用镜像内的 lunar-python 1.4.8 实测核对。
// 原文档 2025-01-29 写「旬空戌亥 / 建除除」，实测为「辰巳 / 收」。
func TestDailyAnchors(t *testing.T) {
	cases := []struct {
		ymd                           string
		dayGZ, xunkong, nayin, jc     string
		monthGZ, lunarMonth, lunarDay string
	}{
		{ymd: "20250129", dayGZ: "戊戌", xunkong: "辰巳", nayin: "平地木", jc: "收", monthGZ: "丁丑", lunarMonth: "正", lunarDay: "初一"},
		{ymd: "20000101", dayGZ: "戊午", xunkong: "子丑", nayin: "天上火", jc: "破", monthGZ: "丙子", lunarMonth: "冬", lunarDay: "廿五"},
		{ymd: "20260924", dayGZ: "辛丑", xunkong: "辰巳", nayin: "壁上土", jc: "定", monthGZ: "丁酉", lunarMonth: "八", lunarDay: "十四"},
	}
	for _, tc := range cases {
		got, err := Daily(tc.ymd)
		if err != nil {
			t.Fatalf("%s: %v", tc.ymd, err)
		}
		if got["day_ganzhi"] != tc.dayGZ {
			t.Errorf("%s day_ganzhi = %v, want %s", tc.ymd, got["day_ganzhi"], tc.dayGZ)
		}
		if tc.xunkong != "" && got["xunkong"] != tc.xunkong {
			t.Errorf("%s xunkong = %v, want %s", tc.ymd, got["xunkong"], tc.xunkong)
		}
		if tc.nayin != "" && got["day_nayin"] != tc.nayin {
			t.Errorf("%s nayin = %v, want %s", tc.ymd, got["day_nayin"], tc.nayin)
		}
		if tc.jc != "" && got["jianchu"] != tc.jc {
			t.Errorf("%s jianchu = %v, want %s", tc.ymd, got["jianchu"], tc.jc)
		}
		if tc.monthGZ != "" && got["month_ganzhi"] != tc.monthGZ {
			t.Errorf("%s month_ganzhi = %v, want %s", tc.ymd, got["month_ganzhi"], tc.monthGZ)
		}
		if tc.lunarMonth != "" && got["lunar_month"] != tc.lunarMonth {
			t.Errorf("%s lunar_month = %v, want %s", tc.ymd, got["lunar_month"], tc.lunarMonth)
		}
		if tc.lunarDay != "" && got["lunar_day"] != tc.lunarDay {
			t.Errorf("%s lunar_day = %v, want %s", tc.ymd, got["lunar_day"], tc.lunarDay)
		}
	}
}

func TestDailyWuXingState(t *testing.T) {
	got, err := Daily("20260924")
	if err != nil {
		t.Fatal(err)
	}
	state := got["wx_state"].(map[string]string)
	// 每个五行必须落入旺/相/休/囚/死之一。
	for _, wx := range WuXing {
		switch state[wx] {
		case "旺", "相", "休", "囚", "死":
		default:
			t.Errorf("%s 状态缺失: %q", wx, state[wx])
		}
	}
	if len(got["attack_wx"].([]string))+len(got["avoid_wx"].([]string)) == 0 {
		t.Error("attack/avoid 不应同时为空")
	}
}

func TestDailyInvalidDate(t *testing.T) {
	if _, err := Daily("2026-09-24"); err == nil {
		t.Fatal("非法日期应报错")
	}
}
