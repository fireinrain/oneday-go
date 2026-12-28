package auction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
)

const (
	// DefaultValidationMaxDates 是历史验证默认纳入的竞价快照日上限。
	DefaultValidationMaxDates = 120
	// maxValidationMaxDates 是历史验证日期上限（与旧 GET 参数保持一致）。
	maxValidationMaxDates = 240
	validationMetaPrefix  = "auction:validation:v1:"
)

// ErrValidationNotReady 表示持久化的历史验证结果尚未生成。
var ErrValidationNotReady = errors.New("auction validation not ready")

// NormalizeValidationMaxDates 将请求的 max_dates 规范到 1..240；<=0 使用默认 120。
func NormalizeValidationMaxDates(n int) int {
	if n <= 0 {
		return DefaultValidationMaxDates
	}
	if n > maxValidationMaxDates {
		return maxValidationMaxDates
	}
	if n < 1 {
		return 1
	}
	return n
}

func validationMetaKey(maxDates int) string {
	return fmt.Sprintf("%s%d", validationMetaPrefix, NormalizeValidationMaxDates(maxDates))
}

// ComputeAndSaveValidation 计算历史验证并持久化到 meta 表。
// 这是每日收盘后定时任务和手动“重新计算”任务的唯一入口；同一进程内串行执行，
// 避免用户点击与定时任务同时重算把 CPU 打满。
func (s *Service) ComputeAndSaveValidation(ctx context.Context, maxDates int) (*ValidationResult, error) {
	n := NormalizeValidationMaxDates(maxDates)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	started := s.now().In(timeutil.CN)
	s.validationMu.Lock()
	defer s.validationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 等待锁期间若另一个任务（如收盘定时任务）刚算完同一粒度，直接复用结果，
	// 不重复跑完整回测；只有结果生成时间早于本次请求才开始重算。
	if prev, err := s.ValidationCached(ctx, n); err == nil && prev.GeneratedAt != "" {
		if gen, err := time.Parse(time.RFC3339, prev.GeneratedAt); err == nil && !gen.Before(started) {
			return prev, nil
		}
	}
	res, err := s.Validation(ctx, n)
	if err != nil {
		return nil, err
	}
	res.GeneratedAt = s.now().In(timeutil.CN).Format(time.RFC3339)
	res.MaxDates = n
	body, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("序列化历史验证结果失败: %w", err)
	}
	if err := s.store.SetMeta(ctx, validationMetaKey(n), string(body)); err != nil {
		return nil, fmt.Errorf("保存历史验证结果失败: %w", err)
	}
	return res, nil
}

// ValidationCached 只读取持久化的历史验证结果，不在请求线程里触发计算。
// 未生成时返回 ErrValidationNotReady。
func (s *Service) ValidationCached(ctx context.Context, maxDates int) (*ValidationResult, error) {
	n := NormalizeValidationMaxDates(maxDates)
	raw, ok, err := s.store.GetMeta(ctx, validationMetaKey(n))
	if err != nil {
		return nil, err
	}
	if !ok || raw == "" {
		return nil, ErrValidationNotReady
	}
	var res ValidationResult
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		return nil, fmt.Errorf("解析历史验证结果失败: %w", err)
	}
	return &res, nil
}
