package nationaltm

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/modules/nationaltm"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/platform/cache"
	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/httpx"
)

// Handler 是国家投资 HTTP 处理器。
type Handler struct {
	svc   *nationaltm.Service
	jobs  *nationaltm.NTJobManager
	cache *cache.Cache
}

// NewHandler 创建处理器；jobs 可为 nil（后台任务端点返回 503）；cache 可为 nil（退化为直查）。
func NewHandler(svc *nationaltm.Service, jobs *nationaltm.NTJobManager, c *cache.Cache) *Handler {
	return &Handler{svc: svc, jobs: jobs, cache: c}
}

// 缓存时长：聚合/列表数据源为落库同步（非实时行情），60s 足够；
// 字典/元数据几乎不变，放宽到 300s。
const (
	ntAggregateTTL = 60 * time.Second
	ntMetaTTL      = 300 * time.Second
)

// cached 读写缓存；cache 为 nil 时直接执行。
func (h *Handler) cached(ctx context.Context, scope string, params map[string]any,
	ttl time.Duration, fn func(context.Context) (any, error)) (json.RawMessage, error) {
	if h.cache == nil {
		v, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	return h.cache.GetOrSetJSON(ctx, cache.Key("api", scope, params), ttl, fn)
}

// Groups 处理 GET /api/nt/groups。
func (h *Handler) Groups(c *echo.Context) error {
	payload, err := h.cached(c.Request().Context(), "nt/groups", map[string]any{}, ntMetaTTL,
		func(ctx context.Context) (any, error) {
			data, ferr := h.svc.Groups(ctx)
			if ferr != nil {
				return nil, ferr
			}
			return map[string]any{"groups": data}, nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Statuses 处理 GET /api/nt/statuses。
func (h *Handler) Statuses(c *echo.Context) error {
	payload, err := h.cached(c.Request().Context(), "nt/statuses", map[string]any{}, ntMetaTTL,
		func(ctx context.Context) (any, error) {
			data, ferr := h.svc.Statuses(ctx)
			if ferr != nil {
				return nil, ferr
			}
			return map[string]any{"statuses": data}, nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// ConfidenceLevels 处理 GET /api/nt/confidence-levels。
func (h *Handler) ConfidenceLevels(c *echo.Context) error {
	payload, err := h.cached(c.Request().Context(), "nt/confidence_levels", map[string]any{}, ntMetaTTL,
		func(ctx context.Context) (any, error) {
			data, ferr := h.svc.ConfidenceLevels(ctx)
			if ferr != nil {
				return nil, ferr
			}
			return map[string]any{"levels": data}, nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// LatestDate 处理 GET /api/nt/latest-date。
func (h *Handler) LatestDate(c *echo.Context) error {
	payload, err := h.cached(c.Request().Context(), "nt/latest_date", map[string]any{}, ntMetaTTL,
		func(ctx context.Context) (any, error) {
			data, ferr := h.svc.LatestDate(ctx)
			if ferr != nil {
				return nil, ferr
			}
			return map[string]any{"date": data}, nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Rank 处理 GET /api/nt/rank?limit=&sort_by=。
func (h *Handler) Rank(c *echo.Context) error {
	limit := 10
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 30 {
			return apperr.Validation("limit: 必须在 1-30 之间")
		}
		limit = n
	}
	sortBy := c.QueryParam("sort_by")
	if sortBy == "" {
		sortBy = "total_profit"
	}
	if sortBy != "total_profit" && sortBy != "avg_profit_pct" {
		return apperr.Validation("sort_by: 必须是 total_profit|avg_profit_pct")
	}
	payload, err := h.cached(c.Request().Context(), "nt/rank",
		map[string]any{"limit": limit, "sort_by": sortBy}, ntAggregateTTL,
		func(ctx context.Context) (any, error) {
			data, ferr := h.svc.Rank(ctx, limit, sortBy)
			if ferr != nil {
				return nil, ferr
			}
			return map[string]any{"ranks": data}, nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// StockDetail 处理 GET /api/nt/detail/:ts_code。
func (h *Handler) StockDetail(c *echo.Context) error {
	return httpx.Success(c, h.svc.StockDetail(c.Request().Context(), c.Param("ts_code")))
}

// HistoryCosts 处理 GET /api/nt/detail/:ts_code/history-costs。
func (h *Handler) HistoryCosts(c *echo.Context) error {
	data := h.svc.HistoryCosts(c.Request().Context(), c.Param("ts_code"))
	return httpx.Success(c, map[string]any{"costs": data})
}

// History 处理 GET /api/nt/history?ts_code=&holder=。
func (h *Handler) History(c *echo.Context) error {
	tsCode, holder := c.QueryParam("ts_code"), c.QueryParam("holder")
	if tsCode == "" || holder == "" {
		return apperr.Validation("ts_code 与 holder 必填")
	}
	data := h.svc.PositionHistory(c.Request().Context(), tsCode, holder)
	return httpx.Success(c, map[string]any{"history": data})
}

// Overview 处理 GET /api/nt/overview。
func (h *Handler) Overview(c *echo.Context) error {
	group, status, confidence, holder := c.QueryParam("group"), c.QueryParam("status"),
		c.QueryParam("confidence"), c.QueryParam("holder")
	payload, err := h.cached(c.Request().Context(), "nt/overview",
		map[string]any{"group": group, "status": status, "confidence": confidence, "holder": holder},
		ntAggregateTTL,
		func(ctx context.Context) (any, error) {
			return h.svc.Overview(ctx, group, status, confidence, holder), nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// Positions 处理 GET /api/nt/positions。
func (h *Handler) Positions(c *echo.Context) error {
	page, pageSize := 1, 50
	if raw := c.QueryParam("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return apperr.Validation("page: 必须 >= 1")
		}
		page = n
	}
	if raw := c.QueryParam("page_size"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			return apperr.Validation("page_size: 必须在 1-200 之间")
		}
		pageSize = n
	}
	group, status, search := c.QueryParam("group"), c.QueryParam("status"), c.QueryParam("search")
	sortBy, sortDir, confidence := c.QueryParam("sort_by"), c.QueryParam("sort_dir"), c.QueryParam("confidence")
	holder := c.QueryParam("holder")
	payload, err := h.cached(c.Request().Context(), "nt/positions",
		map[string]any{
			"group": group, "status": status, "search": search,
			"page": page, "page_size": pageSize,
			"sort_by": sortBy, "sort_dir": sortDir,
			"confidence": confidence, "holder": holder,
		}, ntAggregateTTL,
		func(ctx context.Context) (any, error) {
			return h.svc.Positions(ctx, group, status, search,
				page, pageSize, sortBy, sortDir, confidence, holder), nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// HolderPortfolio 处理 GET /api/nt/holder-portfolio?holder=。
func (h *Handler) HolderPortfolio(c *echo.Context) error {
	holder := c.QueryParam("holder")
	if holder == "" {
		return apperr.Validation("holder: 必填")
	}
	status, confidence := c.QueryParam("status"), c.QueryParam("confidence")
	payload, err := h.cached(c.Request().Context(), "nt/holder_portfolio",
		map[string]any{"holder": holder, "status": status, "confidence": confidence},
		ntAggregateTTL,
		func(ctx context.Context) (any, error) {
			return h.svc.HolderPortfolio(ctx, holder, status, confidence), nil
		})
	if err != nil {
		return err
	}
	return httpx.Success(c, payload)
}

// RepairStatus 处理 GET /api/nt/repair-status。
func (h *Handler) RepairStatus(c *echo.Context) error {
	return httpx.Success(c, h.svc.RepairStatus(c.Request().Context()))
}

// ReportMonitor 处理 GET /api/nt/report-monitor。
func (h *Handler) ReportMonitor(c *echo.Context) error {
	return httpx.Success(c, h.svc.ReportMonitor(c.Request().Context()))
}

// Reanalyze 处理 POST /api/nt/reanalyze（后台任务）。
func (h *Handler) Reanalyze(c *echo.Context) error {
	if h.jobs == nil {
		return apperr.Unavailable("任务管理未配置")
	}
	res := h.jobs.Start("reanalyze", "", func(ctx context.Context) (any, error) {
		return h.svc.RunAnalysis(ctx)
	})
	return httpx.Success(c, res)
}

// Repair 处理 POST /api/nt/repair（后台任务）。
func (h *Handler) Repair(c *echo.Context) error {
	if h.jobs == nil {
		return apperr.Unavailable("任务管理未配置")
	}
	res := h.jobs.Start("repair", "", func(ctx context.Context) (any, error) {
		return h.svc.RepairAnalysis(ctx)
	})
	return httpx.Success(c, res)
}

// SyncStatus 处理 GET /api/nt/sync-status/:job_id。
func (h *Handler) SyncStatus(c *echo.Context) error {
	if h.jobs == nil {
		return apperr.Unavailable("任务管理未配置")
	}
	job, ok := h.jobs.Get(c.Param("job_id"))
	if !ok {
		return apperr.NotFound("任务不存在")
	}
	return httpx.Success(c, job)
}

// TestData 处理 POST /api/nt/sync-test-data（生成合成数据并重跑分析）。
func (h *Handler) TestData(c *echo.Context) error {
	res, err := h.svc.GenerateTestData(c.Request().Context())
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.Success(c, res)
}

// HistoryTrace 处理 POST /api/nt/history-trace?mode=full|incremental。
func (h *Handler) HistoryTrace(c *echo.Context) error {
	mode := c.QueryParam("mode")
	if mode == "" {
		mode = "incremental"
	}
	if h.jobs == nil {
		return apperr.Unavailable("任务管理未配置")
	}
	res := h.jobs.Start("history-trace", mode, func(ctx context.Context) (any, error) {
		return h.svc.RunHistoryTrace(ctx, mode)
	})
	return httpx.Success(c, res)
}

// Sync 处理 POST /api/nt/sync（全量同步，后台任务）。
func (h *Handler) Sync(c *echo.Context) error {
	if h.jobs == nil {
		return apperr.Unavailable("任务管理未配置")
	}
	res := h.jobs.Start("sync", "", func(ctx context.Context) (any, error) {
		return h.svc.SyncAll(ctx)
	})
	return httpx.Success(c, res)
}

// SyncIncremental 处理 POST /api/nt/sync-incremental（增量同步，后台任务）。
func (h *Handler) SyncIncremental(c *echo.Context) error {
	if h.jobs == nil {
		return apperr.Unavailable("任务管理未配置")
	}
	res := h.jobs.Start("sync-incremental", "", func(ctx context.Context) (any, error) {
		return h.svc.SyncIncremental(ctx)
	})
	return httpx.Success(c, res)
}
