// Package strategy 迁移选股/回测的 HTTP 模块。
//
// 已迁移：策略元数据列表、公开日 K 查询。
// 未迁移：选股、回测、选股收益统计（见功能矩阵）。
package strategy

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/stockcode"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

// Meta 是单个策略的展示信息。
type Meta struct {
	Name  string
	Label string
	Modes []string
}

// Registry 是策略元数据的有序列表。
//
// 原实现是 dict，顺序即前端展示顺序；Go 的 map 序列化会按 key 排序，
// 因此这里自定义 MarshalJSON 保持插入顺序，输出仍是对象。
type Registry []Meta

var defaultRegistry = Registry{
	{"stock-skill", "短线情绪四大形态 (stock-skill)", []string{"弱转强", "新龙头卡位", "逆市加速", "高辨识度核心"}},
	{"closing-5pct", "收盘涨幅>=5% 四模型 (closing-5pct)", []string{"烂板弱转强", "高辨识度流动性聚光", "主升温和加速", "诱多出货(回避)", "普通涨停(观察)"}},
	{"long-kong-long", "龙空龙 · 有龙做龙无龙空仓 (long-kong-long)", []string{"龙·分歧转一致回封", "龙·总龙头主升", "龙·弱转强试错", "空·退潮(回避)", "空·无龙(回避)"}},
	{"limit-up-pullback", "涨停缩量回调 (limit-up-pullback)", []string{"首板·缩量回调企稳", "首板·缩量回调", "二板·缩量回调企稳", "二板·缩量回调", "放量回调·出货信号(回避)", "破位回调·缩量失效(回避)", "高位连板·回调(回避)", "深调破势·回调过深(回避)"}},
	{"trend-resonance", "趋势共振选股 (trend-resonance)", []string{"回踩20均线企稳", "MACD零轴上金叉", "均线粘合突破", "缩量回调结束", "MACD金叉(零轴下)", "趋势确认(观察)"}},
	{"xuanxue-wuxing", "玄学黄道阴阳五行 (xuanxue-wuxing)", []string{"五行共振·天时地利双击", "五行共振·日历宜攻", "五行共振·盘面顺势", "五行随缘·持仓观察", "黄道避险·建除凶日", "黄道避险·建除凶日x五行死囚", "黄道避险·多重不利叠加"}},
	{"money-flow", "龙头资金接力·三板主攻 (money-flow)", []string{"龙头接力·三板主攻", "龙头接力·高标接力", "龙头接力·发酵试探", "龙头接力·退潮回避", "龙头接力·五板陷阱"}},
	{"ma-break", "MA20放量突破·缩量小阳 (ma-break)", []string{"MA20突破·放量标准", "MA20突破·放量偏大", "MA20突破·量能不足(回避)", "MA20突破·放量过头(回避)"}},
	{"zhaban-dip-buy", "涨停炸板次日低吸 (zhaban-dip-buy)", []string{"首板·炸板低吸", "二板·炸板低吸", "连板·炸板低吸", "高位炸板·回避", "多次炸板·回避", "巨量分歧·回避", "缩量炸板·回避", "弱势炸板·回避", "破位炸板·回避", "破均价线·回避", "收盘弱势·回避", "孤板无共振·回避", "尾盘炸板·回避", "非早板炸板·回避", "退潮炸板·回避"}},
}

// MarshalJSON 按定义顺序输出 {name: {label, modes}}。
func (r Registry) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, item := range r {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := json.Marshal(item.Name)
		if err != nil {
			return nil, err
		}
		val, err := json.Marshal(map[string]any{"label": item.Label, "modes": item.Modes})
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(val)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// Service 是策略模块业务逻辑。
type Service struct {
	store        Store
	now          func() time.Time
	ensureKlines func(ctx context.Context, code, start, end string) error
}

// NewService 创建服务。
func NewService(st Store) *Service {
	return &Service{store: st, now: time.Now}
}

// WithKlineEnsurer 注入日线补全器（仅在调用方具备写权限时使用）。
func (s *Service) WithKlineEnsurer(f func(ctx context.Context, code, start, end string) error) *Service {
	s.ensureKlines = f
	return s
}

// Strategies 返回策略元数据。
func (s *Service) Strategies() Registry {
	return defaultRegistry
}

// Kline 返回日线。游客与管理员共用；Go 版不触发外部抓取，
// 区间未覆盖时在响应里带 error 字段（与原游客分支一致）。
func (s *Service) Kline(ctx context.Context, code, start, end, adjust string, canFetch bool) (map[string]any, error) {
	if s.store == nil {
		return nil, apperr.New(502, 502, "数据库未配置")
	}
	if stockcode.IsExcludedCode(code) {
		return nil, apperr.BadRequest("已按规则排除北交所/北证/新三板股票")
	}
	if normalized := stockcode.Normalize(code); normalized != "" {
		code = normalized
	}
	mode, err := normalizeAdjustMode(adjust)
	if err != nil {
		return nil, err
	}
	now := s.now().In(timeutil.CN)
	if end == "" {
		end = now.Format(timeutil.DateLayout)
	}
	if start == "" {
		start = now.AddDate(0, 0, -400).Format(timeutil.DateLayout)
	}

	rows, err := s.store.KlineRange(ctx, code, start, end)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	latestDate, err := s.store.KlineMaxDate(ctx, code)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	covered := func() bool {
		return len(rows) > 0 && latestDate != "" && latestDate >= end
	}
	// 只有具备 data:write 的调用方才触发抓取（不再比较固定 token）。
	if !covered() && canFetch && s.ensureKlines != nil {
		if err := s.ensureKlines(ctx, code, start, end); err == nil {
			if rows, err = s.store.KlineRange(ctx, code, start, end); err != nil {
				return nil, apperr.Internal(err)
			}
			if latestDate, err = s.store.KlineMaxDate(ctx, code); err != nil {
				return nil, apperr.Internal(err)
			}
		}
	}

	// 复权只影响展示与收益统计；raw_kline 始终保留原始价，
	// 并附带 pre_close（按除权事件调整后的昨收）供前端独立判断涨停。
	var events []klineadjust.Event
	if len(rows) > 0 {
		ev, err := s.store.AdjustEvents(ctx, code)
		if err != nil {
			slog.Default().Warn("策略: 读取复权因子失败，回退原始价", "code", code, "error", err)
		} else {
			events = ev
		}
	}
	rawRows := klineadjust.WithReferenceClose(rows, events)
	displayRows := rawRows
	if mode != "none" && len(events) > 0 {
		anchor := latestDate
		if anchor == "" && len(rawRows) > 0 {
			anchor = dbvalDate(rawRows[len(rawRows)-1])
		}
		displayRows = klineadjust.AdjustRows(rawRows, events, mode, anchor)
	}

	out := map[string]any{
		"code": code, "kline": displayRows, "raw_kline": rawRows,
		"adjust": mode, "factor_count": len(events),
	}
	if !covered() {
		out["error"] = "本地日线未覆盖该区间，且补抓失败或无权限；请先在『数据』页补齐"
	}
	return out, nil
}

// normalizeAdjustMode 归一化复权参数：缺省为 qfq（自绘日K默认前复权）。
func normalizeAdjustMode(raw string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	switch mode {
	case "":
		return "qfq", nil
	case "qfq", "hfq", "none":
		return mode, nil
	default:
		return "", apperr.Validation("adjust 仅支持 qfq、hfq、none")
	}
}

func dbvalDate(row map[string]any) string {
	if v, ok := row["date"].(string); ok {
		return v
	}
	return ""
}

// ensureKlineRange 为批量代码补拉日线；未注入补线器时为空操作。
func (s *Service) ensureKlineRange(ctx context.Context, codes []string, start, end string) {
	if s.ensureKlines == nil {
		return
	}
	for _, code := range codes {
		if err := s.ensureKlines(ctx, code, start, end); err != nil {
			slog.Default().Warn("策略: 补齐日线失败", "code", code, "error", err)
		}
	}
}
