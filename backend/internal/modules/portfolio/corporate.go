package portfolio

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/dbval"
	"github.com/fireinrain/oneday-go/backend/internal/shared/klineadjust"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

const (
	caStatusApplied = "applied"
	caStatusPartial = "partial"
	caStatusSkipped = "skipped"
)

type corporateCandidate struct {
	code  string
	name  string
	event klineadjust.Event
}

type positionState struct {
	shares int
	avg    float64
	name   string
}

// applyCorporateActions 将组合内尚未入账、除权日 <= upTo 的公司行动按除权日顺序入账。
// 规则：
//   - 送转：股数增加，成本总额不变，每股成本摊薄；
//   - 现金分红：按除权前股数计算现金（含税简化，不扣红利税），计入现金与已实现收益；
//   - 配股：默认自动足额参与，现金不足时整笔放弃并在流水标注 skipped/partial；
//   - 交易/估值/涨跌停仍使用不复权原始价；
//   - 同一 (portfolio_id, code, ex_date) 只入账一次，重复调用幂等。
func (s *Service) applyCorporateActions(ctx context.Context, pid int64, upTo string) (int, error) {
	unlock := s.lockPortfolio(pid)
	defer unlock()
	return s.applyCorporateActionsLocked(ctx, pid, upTo)
}

// applyCorporateActionsLocked 在已持有组合锁时入账；遇到并发 claim 冲突会重新读取最新状态重试。
func (s *Service) applyCorporateActionsLocked(ctx context.Context, pid int64, upTo string) (int, error) {
	const maxAttempts = 3
	total := 0
	for attempt := 0; attempt < maxAttempts; attempt++ {
		applied, conflict, err := s.applyCorporateActionsOnce(ctx, pid, upTo)
		total += applied
		if err != nil {
			return total, err
		}
		if !conflict {
			return total, nil
		}
	}
	return total, apperr.Conflict("公司行动入账发生并发冲突，请重试")
}

func (s *Service) applyCorporateActionsOnce(ctx context.Context, pid int64, upTo string) (int, bool, error) {
	if upTo == "" {
		return 0, false, nil
	}
	p, err := s.store.GetPortfolio(ctx, pid)
	if err != nil {
		return 0, false, apperr.Internal(err)
	}
	if p == nil {
		return 0, false, nil
	}
	positions, err := s.store.PortfolioPositions(ctx, pid)
	if err != nil {
		return 0, false, apperr.Internal(err)
	}
	if len(positions) == 0 {
		return 0, false, nil
	}
	actions, err := s.store.PortfolioCorporateActions(ctx, pid)
	if err != nil {
		return 0, false, apperr.Internal(err)
	}
	processed := make(map[string]bool, len(actions))
	for _, a := range actions {
		processed[dbval.String(a, "code")+"|"+dbval.String(a, "ex_date")] = true
	}

	codes := make([]string, 0, len(positions))
	seen := make(map[string]bool, len(positions))
	for _, pos := range positions {
		code := dbval.String(pos, "code")
		if code != "" && !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
	}
	eventsByCode, err := s.store.AdjustEventsMany(ctx, codes)
	if err != nil {
		return 0, false, apperr.Internal(err)
	}

	states := make(map[string]positionState, len(positions))
	candidates := make([]corporateCandidate, 0)
	for _, pos := range positions {
		code := dbval.String(pos, "code")
		if code == "" {
			continue
		}
		shares := dbval.Int(pos, "shares")
		avg := dbval.OrZero(dbval.Float(pos, "avg_cost"))
		name := dbval.String(pos, "name")
		openDate := dbval.String(pos, "opened_at")
		states[code] = positionState{shares: shares, avg: avg, name: name}
		for _, e := range eventsByCode[code] {
			if e.Date == "" || e.Date > upTo {
				continue
			}
			// 除权除息在开盘前生效；除权日当天才买入不享有本次权益。
			if openDate != "" && e.Date <= openDate {
				continue
			}
			if processed[code+"|"+e.Date] {
				continue
			}
			if e.Fenhong == 0 && e.Peigujia == 0 && e.Songzhuangu == 0 && e.Peigu == 0 {
				continue
			}
			candidates = append(candidates, corporateCandidate{code: code, name: name, event: e})
		}
	}
	if len(candidates) == 0 {
		return 0, false, nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].event.Date != candidates[j].event.Date {
			return candidates[i].event.Date < candidates[j].event.Date
		}
		return candidates[i].code < candidates[j].code
	})

	cash := dbval.OrZero(dbval.Float(p, "cash"))
	realized := dbval.OrZero(dbval.Float(p, "realized"))
	applied := 0
	for _, cand := range candidates {
		st := states[cand.code]
		if st.shares <= 0 {
			continue
		}
		key := cand.code + "|" + cand.event.Date
		if processed[key] {
			continue
		}
		e := cand.event
		sharesBefore := st.shares
		avgBefore := st.avg
		costTotal := avgBefore * float64(sharesBefore)

		bonus := roundShares(float64(sharesBefore) * e.Songzhuangu / 10)
		if bonus < 0 {
			bonus = 0
		}
		rights := roundShares(float64(sharesBefore) * e.Peigu / 10)
		if rights < 0 {
			rights = 0
		}
		divCash := 0.0
		if e.Fenhong > 0 {
			divCash = round2(float64(sharesBefore) * e.Fenhong / 10)
		}
		rightsCost := round2(float64(rights) * e.Peigujia)

		newShares := sharesBefore + bonus
		avgAfter := avgBefore
		if bonus > 0 && newShares > 0 {
			avgAfter = round4(costTotal / float64(newShares))
		}
		cashDelta := 0.0
		dividendCash := 0.0
		status := caStatusApplied
		notes := make([]string, 0, 3)

		if e.Songzhuangu > 0 {
			notes = append(notes, fmt.Sprintf("每10股送转%s股（+%d股）", fmtNum(e.Songzhuangu), bonus))
		}
		if e.Fenhong > 0 {
			cash = round2(cash + divCash)
			realized = round2(realized + divCash)
			cashDelta += divCash
			dividendCash = divCash
			notes = append(notes, fmt.Sprintf("每10股派息%s元（+%.2f元）", fmtNum(e.Fenhong), divCash))
		}
		if e.Peigu > 0 || rights > 0 {
			if rights > 0 && cash+1e-9 >= rightsCost {
				newShares += rights
				costTotal += rightsCost
				cash = round2(cash - rightsCost)
				cashDelta -= rightsCost
				if newShares > 0 {
					avgAfter = round4(costTotal / float64(newShares))
				}
				notes = append(notes, fmt.Sprintf("每10股配%s股@%s元（自动参与+%d股，扣款%.2f元）",
					fmtNum(e.Peigu), fmtNum(e.Peigujia), rights, rightsCost))
			} else {
				reason := "配股数量为0"
				if rights > 0 {
					reason = fmt.Sprintf("配股需现金%.2f元，可用%.2f元，现金不足未参与", rightsCost, cash)
				}
				notes = append(notes, reason)
				rights = 0
				if dividendCash > 0 || bonus > 0 {
					status = caStatusPartial
				} else {
					status = caStatusSkipped
				}
			}
		}
		if len(notes) == 0 {
			continue
		}

		sharesDelta := newShares - sharesBefore
		positionChanged := sharesDelta != 0 || avgAfter != avgBefore
		portfolioChanged := cashDelta != 0 || dividendCash != 0
		act := store.PortfolioCorporateAction{
			PortfolioID:      pid,
			Code:             cand.code,
			Name:             st.name,
			ExDate:           e.Date,
			Fenhong:          e.Fenhong,
			Peigujia:         e.Peigujia,
			Songzhuangu:      e.Songzhuangu,
			Peigu:            e.Peigu,
			SharesBefore:     sharesBefore,
			SharesDelta:      sharesDelta,
			CashDelta:        round2(cashDelta),
			DividendCash:     round2(dividendCash),
			AvgCostBefore:    round4(avgBefore),
			AvgCostAfter:     round4(avgAfter),
			Status:           status,
			Note:             strings.Join(notes, "；"),
			PositionChanged:  positionChanged,
			NewShares:        newShares,
			NewAvgCost:       round4(avgAfter),
			PortfolioChanged: portfolioChanged,
			NewCash:          round2(cash),
			NewRealized:      round2(realized),
			ClearPrice:       true,
		}
		ok, err := s.store.ApplyPortfolioCorporateAction(ctx, act)
		if err != nil {
			return applied, false, apperr.Internal(err)
		}
		if !ok {
			// 其他请求已抢占该事件：不能继续用旧快照写后续事件，交由外层重读重算。
			return applied, true, nil
		}
		processed[key] = true
		applied++
		states[cand.code] = positionState{shares: newShares, avg: avgAfter, name: st.name}
	}
	return applied, false, nil
}

func roundShares(v float64) int {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return int(math.Round(v))
}

func fmtNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
