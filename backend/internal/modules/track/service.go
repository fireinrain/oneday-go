package track

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

// Filter 是跟踪池筛选条件（与 store.TrackFilter 字段一致，供 HTTP 层使用）。
type Filter = store.TrackFilter

// Service 是跟踪池只读业务逻辑。
//
// 已迁移：池列表、详情、ready、summary、backtest-stats。
// 未迁移：状态流转引擎、手动加池、补跑、purge（见功能矩阵）。
type Service struct {
	store Store
	now   func() time.Time

	datesMu    sync.Mutex
	datesAt    time.Time
	datesCache []string
}

// NewService 创建服务。
func NewService(st Store) *Service {
	return &Service{store: st, now: time.Now}
}

// Pool 返回跟踪池（附凯利仓位）。
func (s *Service) Pool(ctx context.Context, f Filter) ([]map[string]any, error) {
	rows, err := s.store.TrackPool(ctx, f)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	attachKelly(rows)
	return rows, nil
}

// Detail 返回单条跟踪记录与逐日明细。
func (s *Service) Detail(ctx context.Context, id int64) (map[string]any, error) {
	row, err := s.store.TrackByID(ctx, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if row == nil {
		return nil, apperr.NotFound("跟踪记录不存在")
	}
	daily, err := s.store.TrackDaily(ctx, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	attachKelly([]map[string]any{row})
	return map[string]any{"track": row, "daily": daily}, nil
}

// Ready 返回可入场信号（按评分降序）。
func (s *Service) Ready(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.store.TrackPool(ctx, store.TrackFilter{
		Status: "ready", SortBy: "entry_score", SortDir: "desc",
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}
	attachKelly(rows)
	return rows, nil
}

// Summary 返回近 7 个交易日的概况。
func (s *Service) Summary(ctx context.Context) (map[string]any, error) {
	m, err := s.store.TrackSummary(ctx, 7)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return m, nil
}

// BacktestStats 统计已退出记录的表现。
func (s *Service) BacktestStats(ctx context.Context) (map[string]any, error) {
	rows, err := s.store.TrackPool(ctx, store.TrackFilter{
		Status: "exited", SortBy: "entry_score", SortDir: "desc",
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}
	total := len(rows)
	if total == 0 {
		return map[string]any{
			"total": 0, "win_rate": nil, "avg_pnl_pct": nil, "exit_reasons": map[string]int{},
		}, nil
	}

	reasons := make(map[string]int)
	pnls := make([]float64, 0, total)
	wins := 0
	for _, r := range rows {
		reason := dbval.String(r, "exit_reason")
		if reason == "" {
			reason = "unknown"
		}
		reasons[reason]++

		meta := map[string]any{}
		if raw := dbval.String(r, "meta_json"); raw != "" {
			if err := json.Unmarshal([]byte(raw), &meta); err != nil {
				slog.Default().Debug("涨停跟踪: meta_json 解析失败，按空元数据统计", "error", err)
			}
		}
		entry := firstPositive(meta["entered_price"], r["entry_price"])
		exit := firstPositive(meta["exit_price"], r["latest_close"])
		if entry > 0 && exit > 0 {
			pnl := (exit/entry - 1) * 100
			pnls = append(pnls, pnl)
			if pnl > 0 {
				wins++
			}
		}
	}

	var winRate, avgPnl any
	if len(pnls) > 0 {
		winRate = numutil.Round(float64(wins)/float64(len(pnls))*100, 1)
		sum := 0.0
		for _, v := range pnls {
			sum += v
		}
		avgPnl = numutil.Round(sum/float64(len(pnls)), 2)
	}
	return map[string]any{
		"total": total, "win_rate": winRate, "avg_pnl_pct": avgPnl, "exit_reasons": reasons,
	}, nil
}

// Confirm 把 ready 记录确认为入场。
func (s *Service) Confirm(ctx context.Context, id int64) error {
	row, err := s.store.TrackByID(ctx, id)
	if err != nil {
		return apperr.Internal(err)
	}
	if row == nil {
		return apperr.NotFound("跟踪记录不存在")
	}
	if dbval.String(row, "status") != "ready" {
		return apperr.BadRequest("只有 ready 状态的股票才能确认入场")
	}
	code := dbval.String(row, "code")
	ztDate := dbval.String(row, "zt_date")
	latestDate := dbval.String(row, "latest_date")
	entryPrice := row["entry_price"]
	entryStop := row["entry_stop"]
	basisDate := latestDate
	// 未入场阶段的价格/支撑位以 zt_date 为基准；确认入场时换算到入场基准日
	// （最新日线日）的原始价轴，后续 RefreshEntered 按该基准比较。
	if basisDate != "" && basisDate > ztDate {
		events, err := s.store.AdjustEvents(ctx, code)
		if err != nil {
			return apperr.Internal(err)
		}
		entryPrice = fromBasisAny(entryPrice, ztDate, basisDate, events)
		entryStop = fromBasisAny(entryStop, ztDate, basisDate, events)
	}
	extra := map[string]any{
		"entered_at":      s.now().In(timeutil.CN).Format("2006-01-02T15:04:05"),
		"entered_price":   entryPrice,
		"entered_stop":    entryStop,
		"peak_price":      entryPrice,
		"trailing_active": false,
	}
	if basisDate != "" {
		extra["basis_date"] = basisDate
	}
	meta := mergeMeta(dbval.String(row, "meta_json"), extra)
	// 顶层 entry_price/entry_stop 同步写入换算后的值，避免列表/详情仍展示涨停日基准的旧价。
	if err := s.store.UpdateTrackPool(ctx, id, map[string]any{
		"status": "entered", "entry_price": entryPrice, "entry_stop": entryStop, "meta_json": meta,
	}); err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// Exit 手动退出一笔已入场记录。
func (s *Service) Exit(ctx context.Context, id int64) error {
	row, err := s.store.TrackByID(ctx, id)
	if err != nil {
		return apperr.Internal(err)
	}
	if row == nil {
		return apperr.NotFound("跟踪记录不存在")
	}
	if dbval.String(row, "status") != "entered" {
		return apperr.BadRequest("只有 entered 状态的股票才能手动退出")
	}
	rawMeta := dbval.String(row, "meta_json")
	exitPrice := row["latest_close"]
	// 新记录统一按入场基准日价格轴保存退出价；旧记录无 basis_date 时保持原行为。
	if basisDate := dbval.AsString(parseMeta(rawMeta)["basis_date"]); basisDate != "" {
		code := dbval.String(row, "code")
		events, err := s.store.AdjustEvents(ctx, code)
		if err != nil {
			return apperr.Internal(err)
		}
		today := s.now().In(timeutil.CN).Format(timeutil.DateLayout)
		klines, err := s.store.KlineRange(ctx, code, basisDate, today)
		if err != nil {
			return apperr.Internal(err)
		}
		lastDate := ""
		var lastClose *float64
		for _, k := range klines {
			d := dbval.String(k, "date")
			if d >= lastDate {
				lastDate = d
				lastClose = dbval.Float(k, "close")
			}
		}
		if lastClose != nil {
			v := klineadjust.InBasis(*lastClose, basisDate, lastDate, events)
			exitPrice = v
		}
	}
	meta := mergeMeta(rawMeta, map[string]any{
		"exit_type":  "manual",
		"exit_price": exitPrice,
	})
	if err := s.store.UpdateTrackPool(ctx, id, map[string]any{
		"status":      "exited",
		"exit_reason": "manual_exit",
		"exit_date":   s.now().In(timeutil.CN).Format(timeutil.DateLayout),
		"meta_json":   meta,
	}); err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// Remove 移除一条跟踪记录（与旧实现一致：标记 exited/manual）。
func (s *Service) Remove(ctx context.Context, id int64) error {
	row, err := s.store.TrackByID(ctx, id)
	if err != nil {
		return apperr.Internal(err)
	}
	if row == nil {
		return apperr.NotFound("跟踪记录不存在")
	}
	if err := s.store.RemoveTrackPool(ctx, id); err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// BatchRemove 批量移除，返回实际移除数量。
func (s *Service) BatchRemove(ctx context.Context, ids []int64) (int, error) {
	removed := 0
	for _, id := range ids {
		row, err := s.store.TrackByID(ctx, id)
		if err != nil {
			return removed, apperr.Internal(err)
		}
		if row == nil {
			continue
		}
		if err := s.store.RemoveTrackPool(ctx, id); err != nil {
			return removed, apperr.Internal(err)
		}
		removed++
	}
	return removed, nil
}

// Purge 硬删除废票；dryRun 默认只预览。
func (s *Service) Purge(ctx context.Context, dryRun bool, days int) (map[string]any, error) {
	out, err := s.store.PurgeTrackDead(ctx, days, dryRun)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return out, nil
}

// mergeMeta 合并 meta_json（保留已有键，覆盖新增键）。
func mergeMeta(existing string, extra map[string]any) string {
	base := map[string]any{}
	if existing != "" {
		if err := json.Unmarshal([]byte(existing), &base); err != nil {
			slog.Default().Warn("涨停跟踪: 已有 meta_json 解析失败，按空元数据合并", "error", err)
		}
	}
	for k, v := range extra {
		base[k] = v
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(base); err != nil {
		return existing
	}
	return strings.TrimRight(b.String(), "\n")
}

// attachKelly 为 ready/entered 行计算凯利仓位；entered 另算浮动盈亏。
func attachKelly(rows []map[string]any) {
	for _, r := range rows {
		status := dbval.String(r, "status")
		entry := dbval.Float(r, "entry_price")
		stop := dbval.Float(r, "entry_stop")
		score := dbval.Float(r, "entry_score")

		switch {
		case status == "ready" && entry != nil && stop != nil && score != nil && *score != 0:
			r["kelly"] = kellyFor(r, *entry, *stop, *score)
			r["pnl_pct"] = nil
		case status == "entered" && entry != nil && stop != nil:
			p := 60.0
			if score != nil {
				p = *score
			}
			r["kelly"] = kellyFor(r, *entry, *stop, p)
			var pnl any
			if latest := dbval.Float(r, "latest_close"); latest != nil && *entry > 0 {
				pnl = numutil.Round((*latest/(*entry)-1)*100, 2)
			}
			r["pnl_pct"] = pnl
		default:
			r["kelly"] = nil
			r["pnl_pct"] = nil
		}
	}
}

func kellyFor(r map[string]any, entry, stop, score float64) map[string]any {
	ztClose := entry
	if v := dbval.Float(r, "zt_close"); v != nil && *v != 0 {
		ztClose = *v
	}
	risk := entry - stop
	target := math.Max(ztClose, entry+risk*2)
	p := ScoreToWinRate(score)
	return KellyFraction(entry, stop, target, p)
}

// firstPositive 依次取第一个可解析为正数的值。
func firstPositive(values ...any) float64 {
	for _, v := range values {
		if f := dbval.AsFloat(v); f != nil && *f > 0 {
			return *f
		}
	}
	return 0
}
