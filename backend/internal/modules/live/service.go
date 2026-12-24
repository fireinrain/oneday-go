package live

import (
	"context"
	"errors"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
)

// THSAnomaly 是盘面异动解读条目（领域类型，隔离具体行情源）。
type THSAnomaly struct {
	AnalysisID       string
	Domain           string
	AnalysisContent  string
	KeyWordList      []string
	AnomalyType      string
	TagCode          string
	TagName          string
	LinkURL          string
	CreateTime       int64
	LastAnomalyTime  int64
	FirstPublishTime int64
}

// THSHotStock 是热股榜单条目（领域类型，隔离具体行情源）。
type THSHotStock struct {
	THSCode    string
	Ticker     string
	Name       string
	Rank       int
	Heat       string
	RankChange int
	RankTrend  string
}

// Service 是盘面动态业务逻辑。
type Service struct {
	store     Store
	changes   *ChangesSource
	telegraph *TelegraphSource
	yesterday *YesterdaySource
	now       func() time.Time

	thsChanges    func(ctx context.Context) ([]THSAnomaly, error)
	thsPopularity func(ctx context.Context, limit int) ([]THSHotStock, error)
}

// WithTHSSources 注入同花顺官方数据源（未注入时端点返回 503）。
func (s *Service) WithTHSSources(
	changes func(ctx context.Context) ([]THSAnomaly, error),
	popularity func(ctx context.Context, limit int) ([]THSHotStock, error),
) *Service {
	s.thsChanges, s.thsPopularity = changes, popularity
	return s
}

// THSChanges 返回盘面异动解读。
func (s *Service) THSChanges(ctx context.Context) ([]THSAnomaly, error) {
	if s.thsChanges == nil {
		return nil, errors.New("同花顺数据源未配置")
	}
	return s.thsChanges(ctx)
}

// THSPopularity 返回热股榜单。
func (s *Service) THSPopularity(ctx context.Context, limit int) ([]THSHotStock, error) {
	if s.thsPopularity == nil {
		return nil, errors.New("同花顺数据源未配置")
	}
	return s.thsPopularity(ctx, limit)
}

// NewService 创建服务。
func NewService(st Store, changes *ChangesSource) *Service {
	return &Service{store: st, changes: changes, now: time.Now}
}

// WithTelegraph 注入电报数据源。
func (s *Service) WithTelegraph(t *TelegraphSource) *Service {
	s.telegraph = t
	return s
}

// WithYesterday 注入昨涨停数据源。
func (s *Service) WithYesterday(y *YesterdaySource) *Service {
	s.yesterday = y
	return s
}

// Telegraph 返回财联社当日电报（带市场状态）。
func (s *Service) Telegraph(ctx context.Context, category, before string, pages int) (TelegraphResult, error) {
	if s.telegraph == nil {
		return TelegraphResult{}, apperr.New(502, 502, "财联社电报数据源未配置")
	}
	res, err := s.telegraph.Fetch(ctx, category, before, pages)
	if err != nil {
		return TelegraphResult{}, apperr.New(502, 502, "财联社电报获取失败: "+err.Error())
	}
	res.N = MarketStatus(s.now())
	return res, nil
}

// YesterdayZT 返回昨日涨停今日表现（带市场状态）。
func (s *Service) YesterdayZT(ctx context.Context, date string) (YesterdayResult, error) {
	if s.yesterday == nil {
		return YesterdayResult{}, apperr.New(502, 502, "东财昨涨停数据源未配置")
	}
	res, err := s.yesterday.Fetch(ctx, date, 7)
	if err != nil {
		return YesterdayResult{}, apperr.New(502, 502, "东财昨日涨停表现获取失败: "+err.Error())
	}
	res.N = MarketStatus(s.now())
	return res, nil
}

// CaptureYesterdayZT 抓取并落库某表现日的昨涨停表现（当天已有记录则跳过）。
// 返回写入行数。
func (s *Service) CaptureYesterdayZT(ctx context.Context, date string) (int, error) {
	if s.yesterday == nil {
		return 0, apperr.New(502, 502, "东财昨涨停数据源未配置")
	}
	res, err := s.YesterdayZT(ctx, date)
	if err != nil {
		return 0, err
	}
	if len(res.Items) == 0 {
		return 0, nil
	}
	exists, err := s.store.YesterdayZTPerfExists(ctx, date)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	if exists {
		return 0, nil
	}
	rows := make([]map[string]any, 0, len(res.Items))
	for _, it := range res.Items {
		rows = append(rows, map[string]any{
			"date": date, "code": it.Code, "name": it.Name, "price": it.Price,
			"zt_price": it.ZTPrice, "change_pct": it.ChangePct, "amount": it.Amount,
			"turnover_rate": it.TurnoverRate, "amplitude": it.Amplitude,
			"open_ratio": it.OpenRatio, "yesterday_cont": it.YesterdayCont,
			"sector": it.Sector, "zt_days": it.ZTDays, "zt_count": it.ZTCount,
		})
	}
	n, err := s.store.SaveYesterdayZTPerf(ctx, rows)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	return n, nil
}

// Changes 返回东财盘口异动（带市场状态）。
func (s *Service) Changes(ctx context.Context, changeType string, filterST bool, limit int) (ChangesResult, error) {
	if _, ok := ChangeTypeMap[changeType]; !ok {
		return ChangesResult{}, apperr.Validation("不支持的异动类型: " + changeType)
	}
	if s.changes == nil {
		return ChangesResult{}, apperr.New(502, 502, "东财盘口异动数据源未配置")
	}
	res, err := s.changes.Fetch(ctx, changeType, filterST, limit)
	if err != nil {
		return ChangesResult{}, apperr.New(502, 502, "东财盘口异动获取失败: "+err.Error())
	}
	res.N = MarketStatus(s.now())
	return res, nil
}

// YesterdayZTStats 返回落库的昨涨停按日聚合。
func (s *Service) YesterdayZTStats(ctx context.Context, days int) (map[string]any, error) {
	series, err := s.store.YesterdayZTPerfStats(ctx, days)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"series": series}, nil
}

// YesterdayZTDetail 返回某日昨涨停明细。
func (s *Service) YesterdayZTDetail(ctx context.Context, date string) (map[string]any, error) {
	items, err := s.store.GetYesterdayZTPerf(ctx, date)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return map[string]any{"date": date, "items": items}, nil
}
