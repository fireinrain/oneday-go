package marketdata

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"time"
)

// ErrNoData 表示所有来源均成功返回但没有数据。
var ErrNoData = errors.New("marketdata: 无数据")

// ErrInvalidParam 表示参数非法（不触发来源降级）。
var ErrInvalidParam = errors.New("marketdata: 参数错误")

// SourceMeta 是数据来源元数据（不直接改变对外 API，供内部记录与排查）。
type SourceMeta struct {
	// Provider 是实际提供数据的来源名称。
	Provider string
	// FetchedAt 是本次抓取时间。
	FetchedAt time.Time
	// DataAt 是数据时间（如分时日期），无法解析时为 nil。
	DataAt *time.Time
}

// NamedIntradaySource 是带名称的个股分时来源。
type NamedIntradaySource struct {
	Name  string
	Fetch func(ctx context.Context, code string) (IntradayTrend, error)
}

// IntradayResult 是分时查询结果（附来源元数据）。
type IntradayResult struct {
	Trend  IntradayTrend
	Source SourceMeta
}

// IntradayCoordinator 按优先级编排多个分时来源。
//
// 规则：
//   - 参数错误（空代码）直接返回 ErrInvalidParam，不打上游、不降级；
//   - 来源返回错误或空结果时继续尝试下一个来源；
//   - 全部为空且无错误时返回 ErrNoData；否则返回最后一个错误；
//   - 每次调用记录结构化日志：provider、capability、duration_ms、success、
//     error_class、fallback_used、data_at（不打印任何密钥或完整 URL）。
//
// 只有数据语义一致的分时来源才应放入同一个 Coordinator。
type IntradayCoordinator struct {
	sources []NamedIntradaySource
	log     *slog.Logger
	now     func() time.Time
}

// NewIntradayCoordinator 创建分时组合器；log 可为 nil（不输出日志）。
func NewIntradayCoordinator(log *slog.Logger, sources ...NamedIntradaySource) *IntradayCoordinator {
	return &IntradayCoordinator{sources: sources, log: log, now: time.Now}
}

// Intraday 按优先级获取个股分时。
func (c *IntradayCoordinator) Intraday(ctx context.Context, code string) (IntradayResult, error) {
	if strings.TrimSpace(code) == "" {
		return IntradayResult{}, ErrInvalidParam
	}
	if c == nil || len(c.sources) == 0 {
		return IntradayResult{}, errors.New("marketdata: 未配置分时数据源")
	}
	var lastErr error
	for i, src := range c.sources {
		if src.Fetch == nil {
			continue
		}
		started := c.now()
		tr, err := src.Fetch(ctx, code)
		dur := c.now().Sub(started)
		fallbackUsed := i > 0
		switch {
		case err != nil:
			lastErr = err
			c.logCall(code, src.Name, dur, false, err, fallbackUsed, nil)
			continue
		case len(tr.Points) == 0:
			c.logCall(code, src.Name, dur, true, ErrNoData, fallbackUsed, nil)
			continue
		default:
			dataAt := parseIntradayDate(tr.Date)
			c.logCall(code, src.Name, dur, true, nil, fallbackUsed, dataAt)
			return IntradayResult{
				Trend: tr,
				Source: SourceMeta{
					Provider:  src.Name,
					FetchedAt: c.now(),
					DataAt:    dataAt,
				},
			}, nil
		}
	}
	if lastErr != nil {
		return IntradayResult{}, lastErr
	}
	return IntradayResult{}, ErrNoData
}

func (c *IntradayCoordinator) logCall(code, provider string, dur time.Duration,
	success bool, err error, fallbackUsed bool, dataAt *time.Time) {
	if c.log == nil {
		return
	}
	attrs := []any{
		"capability", "intraday",
		"provider", provider,
		"code", code,
		"duration_ms", dur.Milliseconds(),
		"success", success,
		"fallback_used", fallbackUsed,
		"data_at", nil,
	}
	if dataAt != nil {
		attrs[len(attrs)-1] = dataAt.Format("20060102")
	}
	if err != nil {
		attrs = append(attrs, "error_class", errorClass(err))
		if !errors.Is(err, ErrNoData) {
			msg := err.Error()
			if len(msg) > 200 {
				msg = msg[:200]
			}
			attrs = append(attrs, "error", msg)
		}
	}
	c.log.Info("行情源调用", attrs...)
}

func errorClass(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrNoData):
		return "empty"
	case errors.Is(err, ErrInvalidParam):
		return "invalid_param"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	var ne net.Error
	if errors.As(err, &ne) {
		if ne.Timeout() {
			return "timeout"
		}
		return "network"
	}
	return "error"
}

var cnLoc = time.FixedZone("Asia/Shanghai", 8*3600)

func parseIntradayDate(date string) *time.Time {
	if date == "" {
		return nil
	}
	t, err := time.ParseInLocation("20060102", date, cnLoc)
	if err != nil {
		return nil
	}
	return &t
}
