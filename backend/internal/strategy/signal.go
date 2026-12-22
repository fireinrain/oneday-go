package strategy

import "context"

// Signal 是策略输出的统一信号。
type Signal struct {
	Date      string
	Code      string
	Name      string
	Strategy  string
	Mode      string
	Price     float64
	Score     float64
	Tradeable bool
	MetaJSON  string
}

// Strategy 是选股策略接口。
//
// 新增策略只需实现该接口并注册，不修改分发逻辑。
type Strategy interface {
	Name() string
	Run(ctx context.Context, from, to string, params map[string]any) ([]Signal, error)
}

// ParamInt 读取整数参数。
func ParamInt(params map[string]any, key string, def int) int {
	if params == nil {
		return def
	}
	switch v := params[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	default:
		return def
	}
}

// ParamFloat 读取浮点参数。
func ParamFloat(params map[string]any, key string, def float64) float64 {
	if params == nil {
		return def
	}
	switch v := params[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	default:
		return def
	}
}
