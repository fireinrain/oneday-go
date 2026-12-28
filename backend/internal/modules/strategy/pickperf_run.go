package strategy

import (
	"context"
	"log/slog"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/modules/review"
	"github.com/fireinrain/oneday-go/backend/internal/modules/review/storeadapter"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/shared/numutil"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
	sbase "github.com/fireinrain/oneday-go/backend/internal/strategy"
)

const (
	rollingDays = 12
	maxPerfRows = 1000
	maxGapDays  = 14
)

// RunDate 重算单个信号日：已有快照且非 force 时复用存量行，只回填收益。
func (s *Service) RunDate(ctx context.Context, d string, strategies []string, force bool) (map[string]any, error) {
	dates, err := s.store.PoolDates(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if indexOf(dates, d) < 0 {
		return map[string]any{"date": d, "skipped": "非交易日或无池数据"}, nil
	}
	nxt, err := s.nextDates(ctx, dates, d, 2)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	buyD, sellD := "", ""
	if len(nxt) > 0 {
		buyD = nxt[0]
	}
	if len(nxt) > 1 {
		sellD = nxt[1]
	}

	prevSnap, err := s.store.PickPerfSnapshots(ctx, d)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	cached := make(map[string][]map[string]any)
	stored, err := s.store.ListPickPerf(ctx, store.PickPerfFilter{SignalDate: d}, maxPerfRows, 0)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	for _, r := range stored {
		sg := dbval.String(r, "strategy")
		cached[sg] = append(cached[sg], r)
	}

	cycle := s.cycleOf(ctx, d)
	rows := make([]map[string]any, 0, 64)
	snaps := make([]map[string]any, 0, 9)
	reran := make([]string, 0)

	names := strategyNames(strategies)
	for _, sg := range names {
		hit := cached[sg]
		if len(hit) > 0 && !force {
			rows = append(rows, hit...)
			// 复用存量行时只需要 mode 判断可买性。
			cachedSigs := make([]sbase.Signal, 0, len(hit))
			for _, r := range hit {
				cachedSigs = append(cachedSigs, sbase.Signal{
					Code: dbval.String(r, "code"), Mode: dbval.String(r, "mode"),
				})
			}
			snaps = append(snaps, snapshotRow(sg, d, cycle, cachedSigs, prevSnap[sg]))
			continue
		}
		reran = append(reran, sg)
		sigs := s.SignalsForDate(ctx, sg, d, map[string]any{}, 60)
		for _, sig := range sigs {
			rows = append(rows, buildPerfRow(sg, d, buyD, sellD, sig, cycle))
		}
		snaps = append(snaps, snapshotRow(sg, d, cycle, sigs, nil))
	}
	if _, err := s.store.UpsertPickPerfSnapshots(ctx, snaps); err != nil {
		return nil, apperr.Internal(err)
	}

	// 存量行也刷新 T+1/T+2（日历修正后可就地补上）。
	for _, r := range rows {
		r["buy_date"] = buyD
		r["sell_date"] = sellD
	}

	settled := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if dbval.String(r, "buy_date") != "" && dbval.String(r, "sell_date") != "" {
			settled = append(settled, r)
		}
	}

	kmaps := make(map[string]map[string]map[string]any)
	if len(settled) > 0 && buyD != "" && sellD != "" {
		codes := make([]string, 0, len(settled))
		seen := make(map[string]bool)
		for _, r := range settled {
			code := dbval.String(r, "code")
			if !seen[code] {
				seen[code] = true
				codes = append(codes, code)
			}
		}
		b0 := shiftDays(buyD, -10)
		s1 := shiftDays(sellD, 10)
		s.ensureKlineRange(ctx, codes, b0, s1)
		slices, err := s.store.KlineSeriesMany(ctx, codes, b0, s1)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		adjustEvents, err := s.store.AdjustEventsMany(ctx, codes)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		for code, list := range slices {
			km := make(map[string]map[string]any, len(list))
			for _, r := range list {
				km[dbval.String(r, "date")] = r
			}
			kmaps[code] = km
		}

		for _, r := range settled {
			code := dbval.String(r, "code")
			km := kmaps[code]
			buyD, sellD := dbval.String(r, "buy_date"), dbval.String(r, "sell_date")
			k1, k2 := km[buyD], km[sellD]
			evs := adjustEvents[code]
			o1, c1 := klineField(k1, "open"), klineField(k1, "close")
			// 收益统一换算到买入日基准：卖出日若在买入日之后发生除权，先还原到买入日价格轴。
			o2 := inBasisPtr(klineField(k2, "open"), buyD, sellD, evs)
			c2 := inBasisPtr(klineField(k2, "close"), buyD, sellD, evs)

			r["open_1"], r["close_1"] = anyPtr(o1), anyPtr(c1)
			r["open_2"], r["close_2"] = anyPtr(o2), anyPtr(c2)
			r["r_oo"] = anyPtr(pctBetween(o1, o2))
			r["r_oc"] = anyPtr(pctBetween(o1, c2))
			r["r_co"] = anyPtr(pctBetween(c1, o2))
			r["r_cc"] = anyPtr(pctBetween(c1, c2))

			sigClose := dbval.Float(km[d], "close")
			sealed := false
			if k1 != nil {
				limit := sbase.LimitPct(code, dbval.String(r, "name"))
				// 涨停判断必须使用原始价与除权参考昨收，不能用前复权价硬比。
				refPrev := klineadjust.ReferenceClose(dbval.OrZero(sigClose), d, buyD, evs)
				sealed = sbase.IsSealedLimitUp(k1, refPrev, &limit)
			}
			if sealed {
				r["untradable"] = 1
			} else {
				r["untradable"] = 0
			}

			net := func(a, b *float64) any {
				if sealed {
					return nil
				}
				return anyPtr(sbase.NetPnLPct(dbval.OrZero(a), dbval.OrZero(b)))
			}
			r["n_oo"] = net(o1, o2)
			r["n_oc"] = net(o1, c2)
			r["n_co"] = net(c1, o2)
			r["n_cc"] = net(c1, c2)

			if o1 != nil && c1 != nil && o2 != nil && c2 != nil {
				r["status"] = "done"
				r["pending_reason"] = ""
			} else {
				r["status"] = "pending"
				r["pending_reason"] = "no_kline"
			}
		}
	}

	today := s.now().In(timeutil.CN).Format(timeutil.DateLayout)
	for _, r := range rows {
		if dbval.String(r, "status") == "done" {
			continue
		}
		sd := dbval.String(r, "sell_date")
		switch {
		case dbval.String(r, "buy_date") == "" || sd == "":
			r["pending_reason"] = "calendar_gap"
		case sd > today:
			r["pending_reason"] = "awaiting_date"
		case isSuspended(kmaps[dbval.String(r, "code")], dbval.String(r, "buy_date"), sd):
			r["status"] = "skipped"
			r["pending_reason"] = "suspended"
		default:
			r["pending_reason"] = "no_kline"
		}
	}

	filled := 0
	for _, r := range rows {
		if dbval.String(r, "status") == "done" {
			filled++
		}
	}
	n, err := s.store.UpsertPickPerf(ctx, rows)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{
		"date": d, "buy_date": buyD, "sell_date": sellD,
		"rows": n, "filled": filled, "reused": len(reran) == 0 && !force,
	}, nil
}

// RunRecent 滚动重算最近 days 个交易日。
func (s *Service) RunRecent(ctx context.Context, end string, days int, strategies []string,
	force bool, onlyDates []string) (map[string]any, error) {
	dates, err := s.store.PoolDates(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(dates) == 0 {
		return map[string]any{"ok": false, "error": "无交易日数据"}, nil
	}

	var window []string
	if len(onlyDates) > 0 {
		want := make(map[string]bool, len(onlyDates))
		for _, d := range onlyDates {
			want[d] = true
		}
		for _, d := range dates {
			if want[d] {
				window = append(window, d)
			}
		}
		if len(window) == 0 {
			return map[string]any{"ok": false, "error": "指定日期均非交易日: " + strings.Join(onlyDates, ",")}, nil
		}
	} else {
		if end == "" {
			end = dates[len(dates)-1]
		}
		i := indexOf(dates, end)
		if i < 0 {
			i = len(dates) - 1
		}
		start := i - days + 1
		if start < 0 {
			start = 0
		}
		window = dates[start : i+1]
	}

	out := make([]map[string]any, 0, len(window))
	totalRows, totalFilled, signalsRan := 0, 0, 0
	for _, d := range window {
		res, err := s.RunDate(ctx, d, strategies, force)
		if err != nil {
			return nil, err
		}
		out = append(out, res)
		totalRows += dbval.Int(res, "rows")
		totalFilled += dbval.Int(res, "filled")
		if reused, _ := res["reused"].(bool); !reused {
			signalsRan++
		}
	}
	return map[string]any{
		"ok": true, "from": window[0], "to": window[len(window)-1], "days": len(window),
		"rows": totalRows, "filled": totalFilled, "signals_ran": signalsRan, "detail": out,
	}, nil
}

// OrphanPendingDates 返回需要兜底重算的 pending 日期。
func (s *Service) OrphanPendingDates(ctx context.Context, today string, maxAge int) ([]string, error) {
	if today == "" {
		today = s.now().In(timeutil.CN).Format(timeutil.DateLayout)
	}
	cutoff := shiftDays(today, -maxAge)
	return s.store.PendingPickPerfDatesBefore(ctx, cutoff)
}

// ReconcileOrphans 兜底重算孤儿 pending 日（不重跑已有快照的策略）。
func (s *Service) ReconcileOrphans(ctx context.Context, today string, maxAge int) (map[string]any, error) {
	dates, err := s.OrphanPendingDates(ctx, today, maxAge)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	detail := make([]map[string]any, 0, len(dates))
	for _, d := range dates {
		res, err := s.RunDate(ctx, d, nil, false)
		if err != nil {
			slog.Default().Error("策略表现兜底重算失败", "date", d, "error", err)
			detail = append(detail, map[string]any{"date": d, "error": "该日期重算失败，请稍后重试"})
			continue
		}
		detail = append(detail, res)
	}
	pending, err := s.store.PendingPickPerfReasonCounts(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"ok": true, "dates": dates, "detail": detail, "pending": pending}, nil
}

// cycleOf 计算信号日情绪周期；失败返回空串。
func (s *Service) cycleOf(ctx context.Context, d string) string {
	ov, err := review.NewService(storeadapter.NewFromSource(s.store), nil).DailyOverview(ctx, d)
	if err != nil {
		return ""
	}
	return sbase.ClassifyCycle(ov.ZTCount, ov.DTCount, ov.SealRate, ov.MaxHeight, ov.AmountChg)
}

func snapshotRow(sg, d, cycle string, sigs []sbase.Signal, prev map[string]any) map[string]any {
	tradeable := 0
	for _, sig := range sigs {
		if !strings.Contains(sig.Mode, AvoidKey) {
			tradeable++
		}
	}
	reason := ""
	if len(sigs) == 0 || tradeable == 0 {
		reuse := false
		if prev != nil {
			reuse = dbval.Int(prev, "signal_count") > 0 && dbval.Int(prev, "tradeable_count") > 0
		}
		if !reuse {
			reason = EmptyReasonOf(sg, cycle, sigs)
		}
	}
	var envJSON any
	if prev != nil {
		envJSON = prev["env_json"]
	}
	return map[string]any{
		"signal_date": d, "strategy": sg, "cycle": cycle,
		"signal_count": len(sigs), "tradeable_count": tradeable,
		"empty_reason": reason, "env_json": envJSON,
	}
}

func buildPerfRow(sg, d, buyD, sellD string, sig sbase.Signal, cycle string) map[string]any {
	tradeable := 1
	if strings.Contains(sig.Mode, AvoidKey) {
		tradeable = 0
	}
	return map[string]any{
		"signal_date": d, "strategy": sg, "code": sig.Code, "name": sig.Name,
		"mode": sig.Mode, "score": sig.Score, "tradeable": tradeable,
		"cycle": cycle, "meta_json": sig.MetaJSON,
		"buy_date": buyD, "sell_date": sellD, "status": "pending",
	}
}

func isSuspended(km map[string]map[string]any, buyDate, sellDate string) bool {
	if km == nil || buyDate == "" || sellDate == "" {
		return false
	}
	if km[buyDate] != nil || km[sellDate] != nil {
		return false
	}
	hasBefore, hasAfter := false, false
	for d := range km {
		if d < buyDate {
			hasBefore = true
		}
		if d > sellDate {
			hasAfter = true
		}
	}
	return hasBefore && hasAfter
}

func klineField(k map[string]any, key string) *float64 {
	if k == nil {
		return nil
	}
	return dbval.Float(k, key)
}

func inBasisPtr(p *float64, baseDate, date string, events []klineadjust.Event) *float64 {
	if p == nil {
		return nil
	}
	v := klineadjust.InBasis(*p, baseDate, date, events)
	return &v
}

func anyPtr(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

// pctBetween 返回 b 相对 a 的涨幅（%），保留 3 位。
func pctBetween(a, b *float64) *float64 {
	if a == nil || b == nil || *a <= 0 {
		return nil
	}
	v := numutil.Round((*b/(*a)-1)*100, 3)
	return &v
}

func shiftDays(date string, days int) string {
	t, err := timeutil.ParseDate(date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format(timeutil.DateLayout)
}

func strategyNames(explicit []string) []string {
	if len(explicit) > 0 {
		return explicit
	}
	out := make([]string, 0, len(defaultRegistry))
	for _, meta := range defaultRegistry {
		out = append(out, meta.Name)
	}
	return out
}

// nextDates 优先用交易日历；日历不可用时退回池日期 + 最大间隔防护。
func (s *Service) nextDates(ctx context.Context, dates []string, d string, n int) ([]string, error) {
	cal, err := s.store.NextOpenDays(ctx, d, n)
	if err != nil {
		return nil, err
	}
	if len(cal) > 0 {
		return cal, nil
	}
	i := indexOf(dates, d)
	if i < 0 {
		return nil, nil
	}
	base, err := timeutil.ParseDate(d)
	if err != nil {
		return nil, nil
	}
	out := make([]string, 0, n)
	for _, nd := range dates[i+1:] {
		cur, err := timeutil.ParseDate(nd)
		if err != nil {
			break
		}
		if int(cur.Sub(base).Hours()/24) > maxGapDays {
			break
		}
		out = append(out, nd)
		if len(out) == n {
			break
		}
	}
	return out, nil
}
