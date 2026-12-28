package klinefill

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/platform/marketdata"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

const (
	adjustFactorSource = "tdx_gbbq"
	// adjustFactorFreshTTL 内不再重复请求单只 GBBQ；全市场日更仍会每日强制刷新。
	adjustFactorFreshTTL = 24 * time.Hour
)

// FactorSyncer 负责把通达信 GBBQ 除权除息事件同步到 adjust_factor。
type FactorSyncer struct {
	store *store.Store
	src   marketdata.AdjustEventProvider
	now   func() time.Time
}

// NewFactorSyncer 创建复权因子同步器；src 为 nil 时所有操作是空操作。
func NewFactorSyncer(st *store.Store, src marketdata.AdjustEventProvider) *FactorSyncer {
	return &FactorSyncer{store: st, src: src, now: time.Now}
}

// SyncAll 全市场刷新：一次下载 GBBQ 压缩包、原子替换 adjust_factor。
func (s *FactorSyncer) SyncAll(ctx context.Context) (int, error) {
	if s == nil || s.store == nil || s.src == nil {
		return 0, nil
	}
	events, err := s.src.AllAdjustEvents(ctx)
	if err != nil {
		return 0, err
	}
	normalized := normalizeAdjustEvents(events, "")
	if len(normalized) == 0 {
		// 防止上游异常空响应清空已有因子。
		return 0, errors.New("复权因子同步: GBBQ 未返回任何除权除息事件")
	}
	ts := s.now().In(timeutil.CN).Format(time.RFC3339)
	n, err := s.store.ReplaceAllAdjustEvents(ctx, normalized, adjustFactorSource, ts)
	if err != nil {
		return 0, fmt.Errorf("复权因子同步: 写入失败: %w", err)
	}
	return n, nil
}

// EnsureCode 按需兜底：若该股票（或全市场）在 TTL 内同步过则跳过，
// 否则通过通达信 GBBQ 单只接口补齐。
func (s *FactorSyncer) EnsureCode(ctx context.Context, code string) error {
	if s == nil || s.store == nil || s.src == nil || code == "" {
		return nil
	}
	at, ok, err := s.store.AdjustFactorSyncedAt(ctx, code)
	if err != nil {
		return err
	}
	if ok && s.now().Sub(at) < adjustFactorFreshTTL {
		return nil
	}
	events, err := s.src.AdjustEvents(ctx, code)
	if err != nil {
		return fmt.Errorf("复权因子同步(%s): %w", code, err)
	}
	normalized := normalizeAdjustEvents(events, code)
	ts := s.now().In(timeutil.CN).Format(time.RFC3339)
	if _, err := s.store.ReplaceAdjustEvents(ctx, code, normalized, adjustFactorSource, ts); err != nil {
		return fmt.Errorf("复权因子同步(%s): 写入失败: %w", code, err)
	}
	return nil
}

// normalizeAdjustEvents 把行情源事件转为落库事件：统一为 6 位代码，
// 同 code+date 的多条事件合并，按 code/date 排序，避免主键冲突。
func normalizeAdjustEvents(events []marketdata.AdjustEvent, forceCode string) []klineadjust.Event {
	merged := make(map[string]*klineadjust.Event, len(events))
	order := make([]string, 0, len(events))
	for _, ev := range events {
		code := ev.Code
		if forceCode != "" {
			code = forceCode
		}
		if code == "" || ev.Date == "" {
			continue
		}
		key := code + "|" + ev.Date
		cur, ok := merged[key]
		if !ok {
			cur = &klineadjust.Event{Code: code, Date: ev.Date}
			merged[key] = cur
			order = append(order, key)
		}
		cur.Fenhong += ev.Fenhong
		cur.Songzhuangu += ev.Songzhuangu
		cur.Peigu += ev.Peigu
		if ev.Peigu > 0 && ev.Peigujia > 0 {
			cur.Peigujia = ev.Peigujia
		}
	}
	out := make([]klineadjust.Event, 0, len(order))
	for _, key := range order {
		out = append(out, *merged[key])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Code != out[j].Code {
			return out[i].Code < out[j].Code
		}
		return out[i].Date < out[j].Date
	})
	return out
}
