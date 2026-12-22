// Package xuanxue 迁移玄学预测模块。
//
// 日历引擎使用 6tail/lunar-go（与 lunar-python 同作者、同版本 v1.4.8），
// 保证干支/建除/纳音/旬空等口径与 Python 一致。
// 已迁移：daily 日历要素与 /daily、/calendar 相关端点。
// 未迁移：五行行业映射、选股回测、预测与结算（见功能矩阵）。
package xuanxue

import (
	"fmt"
	"strconv"

	"github.com/6tail/lunar-go/calendar"
)

// 五行生克：木→火→土→金→水→木。
var (
	Sheng  = map[string]string{"木": "火", "火": "土", "土": "金", "金": "水", "水": "木"}
	Ke     = map[string]string{"木": "土", "土": "水", "水": "火", "火": "金", "金": "木"}
	WuXing = []string{"木", "火", "土", "金", "水"}
	GanWX  = map[string]string{"甲": "木", "乙": "木", "丙": "火", "丁": "火", "戊": "土",
		"己": "土", "庚": "金", "辛": "金", "壬": "水", "癸": "水"}
	ZhiWX = map[string]string{"子": "水", "丑": "土", "寅": "木", "卯": "木", "辰": "土", "巳": "火",
		"午": "火", "未": "土", "申": "金", "酉": "金", "戌": "土", "亥": "水"}
	ZhiYY = map[string]string{"子": "阳", "丑": "阴", "寅": "阳", "卯": "阴", "辰": "阳", "巳": "阴",
		"午": "阳", "未": "阴", "申": "阳", "酉": "阴", "戌": "阳", "亥": "阴"}
)

// JianchuInfo 是建除十二神的属性。
type JianchuInfo struct {
	Grade string
	Cap   float64
	Note  string
}

// Jianchu 是建除十二神 → 吉凶 / 仓位系数 / 建议。
var Jianchu = map[string]JianchuInfo{
	"建": {"吉", 0.95, "建:立也,宜新建仓"},
	"除": {"吉", 0.90, "除:去也,宜调仓换股"},
	"满": {"吉", 1.00, "满:盈也,宜重仓进攻"},
	"平": {"平", 0.80, "平:平也,宜中性持盈"},
	"定": {"吉", 0.90, "定:定也,宜守核心票"},
	"执": {"平", 0.70, "执:执也,宜轻仓观察"},
	"破": {"凶", 0.30, "破:破也,忌开新仓"},
	"危": {"凶", 0.40, "危:危也,只宜减仓"},
	"成": {"吉", 1.00, "成:成也,宜满仓主攻"},
	"收": {"平", 0.85, "收:收也,宜获利了结"},
	"开": {"吉", 0.95, "开:开也,宜开新仓"},
	"闭": {"凶", 0.30, "闭:闭也,宜空仓防守"},
}

// NaYinWX 是纳音 → 五行。
var NaYinWX = map[string]string{
	"海中金": "金", "炉中火": "火", "大林木": "木", "路旁土": "土", "剑锋金": "金",
	"山头火": "火", "涧下水": "水", "城头土": "土", "白蜡金": "金", "杨柳木": "木",
	"泉水": "", "井泉水": "水", "长流水": "水", "沙中金": "金", "屋上土": "土",
	"霹雳火": "火", "山下火": "火", "平地木": "木", "壁上土": "土", "金箔金": "金",
	"覆灯火": "火", "天河水": "水", "大驿土": "土", "钗钏金": "金", "桑柘木": "木",
	"大溪水": "水", "沙中土": "土", "天上火": "火", "石榴木": "木", "大海水": "水",
}

// SolarOf 解析 YYYYMMDD。
func SolarOf(ymd string) (*calendar.Solar, error) {
	if len(ymd) != 8 {
		return nil, fmt.Errorf("日期格式应为 YYYYMMDD")
	}
	y, err1 := strconv.Atoi(ymd[:4])
	m, err2 := strconv.Atoi(ymd[4:6])
	d, err3 := strconv.Atoi(ymd[6:8])
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, fmt.Errorf("日期格式应为 YYYYMMDD")
	}
	return calendar.NewSolarFromYmd(y, m, d), nil
}

// Daily 返回某日的完整玄学要素（确定性、可回算）。
func Daily(ymd string) (map[string]any, error) {
	solar, err := SolarOf(ymd)
	if err != nil {
		return nil, err
	}
	l := solar.GetLunar()
	ec := l.GetEightChar()

	yg, yz := ec.GetYearGan(), ec.GetYearZhi()
	mg, mz := ec.GetMonthGan(), ec.GetMonthZhi()
	dg, dz := ec.GetDayGan(), ec.GetDayZhi()

	nayin := ec.GetDayNaYin()
	jianchu := l.GetZhiXing()
	jc, ok := Jianchu[jianchu]
	if !ok {
		jc = JianchuInfo{Grade: "平", Cap: 0.8}
	}

	// 五行旺相休囚死：当令 = 月支五行（月建）。
	monthLing := ZhiWX[mz]
	state := make(map[string]string, len(WuXing))
	attack := make([]string, 0, len(WuXing))
	avoid := make([]string, 0, len(WuXing))
	for _, wx := range WuXing {
		switch {
		case wx == monthLing:
			state[wx] = "旺"
		case Sheng[monthLing] == wx:
			state[wx] = "相"
		case Sheng[wx] == monthLing:
			state[wx] = "休"
		case Ke[wx] == monthLing:
			state[wx] = "囚"
		case Ke[monthLing] == wx:
			state[wx] = "死"
		}
		if st := state[wx]; st == "旺" || st == "相" {
			attack = append(attack, wx)
		}
		if st := state[wx]; st == "死" || st == "囚" {
			avoid = append(avoid, wx)
		}
	}

	return map[string]any{
		"ymd":           ymd,
		"year_ganzhi":   yg + yz,
		"month_ganzhi":  mg + mz,
		"day_ganzhi":    dg + dz,
		"year_wx":       GanWX[yg],
		"month_wx":      GanWX[mg],
		"day_wx":        GanWX[dg],
		"day_zhi_wx":    ZhiWX[dz],
		"day_yinyang":   ZhiYY[dz],
		"month_ling_wx": monthLing,
		"wx_state":      state,
		"attack_wx":     attack,
		"avoid_wx":      avoid,
		"jianchu":       jianchu,
		"jianchu_grade": jc.Grade,
		"jianchu_cap":   jc.Cap,
		"jianchu_note":  jc.Note,
		"day_nayin":     nayin,
		"day_nayin_wx":  NaYinWX[nayin],
		"xunkong":       l.GetDayXunKongExact(),
		"lunar_year":    l.GetYearInChinese(),
		"lunar_month":   l.GetMonthInChinese(),
		"lunar_day":     l.GetDayInChinese(),
		"prev_jieqi":    l.GetPrevJieQi().GetName(),
		"next_jieqi":    l.GetNextJieQi().GetName(),
	}, nil
}
