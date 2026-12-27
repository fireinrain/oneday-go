package hotrank

import (
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
)

const (
	// 固定只代理该站点的全网热度列表页面及其 /companys/、/js/ 资源，避免成为开放代理。
	heatListTargetOrigin = "http://wzslinker.top"
	heatListTargetPage   = "/companys/%E6%83%85%E7%BB%AA%E4%B8%BA%E7%8E%8B-01%E5%85%AB%E4%B8%80%E7%83%AD%E6%A6%9C.html"
	heatListProxyPrefix  = "/api/hot-rank/heat-proxy"

	heatListMaxResponseBytes = 12 << 20 // 12 MiB
	heatListMaxRequestBody   = 512 << 10
)

// HeatListProxy 通过同源反向代理加载全网热度列表页面，避免目标站点
// X-Frame-Options: SAMEORIGIN 导致 iframe 无法展示。
type HeatListProxy struct {
	client       *http.Client
	targetOrigin string
	pagePath     string
}

// NewHeatListProxy 创建全网热度列表代理；client 由 bootstrap 注入。
func NewHeatListProxy(client *http.Client) *HeatListProxy {
	return &HeatListProxy{
		client:       client,
		targetOrigin: heatListTargetOrigin,
		pagePath:     heatListTargetPage,
	}
}

// RegisterHeatListProxy 注册页面代理与子资源代理路由。
func RegisterHeatListProxy(g *echo.Group, p *HeatListProxy) {
	if p == nil {
		return
	}
	hr := g.Group("/hot-rank")
	hr.GET("/heat-list", p.Page)
	hr.Any("/heat-proxy/*", p.Proxy)
}

// Page 处理 GET /api/hot-rank/heat-list：返回改写后的目标页面 HTML。
func (p *HeatListProxy) Page(c *echo.Context) error {
	return p.forward(c, http.MethodGet, p.pagePath, "", true)
}

// Proxy 处理 /api/hot-rank/heat-proxy/*：按白名单转发静态资源与数据接口。
func (p *HeatListProxy) Proxy(c *echo.Context) error {
	userPath := "/" + strings.TrimPrefix(c.Param("*"), "/")
	if !isAllowedHeatProxyPath(userPath) {
		return echo.ErrNotFound
	}

	method := c.Request().Method
	switch method {
	case http.MethodGet, http.MethodHead:
	case http.MethodPost:
		// 只有页面自身的数据代理接口需要 POST。
		if userPath != "/companys/api-proxy.php" {
			return echo.ErrMethodNotAllowed
		}
	default:
		return echo.ErrMethodNotAllowed
	}

	query := c.Request().URL.RawQuery
	return p.forward(c, method, userPath, query, false)
}

func (p *HeatListProxy) forward(c *echo.Context, method, targetPath, rawQuery string, isPage bool) error {
	if p == nil || p.client == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "全网热度代理未配置")
	}

	ctx := c.Request().Context()
	targetURL := p.targetOrigin + targetPath
	if rawQuery != "" {
		targetURL += "?" + rawQuery
	}

	var body io.Reader
	if method == http.MethodPost {
		raw, err := io.ReadAll(io.LimitReader(c.Request().Body, heatListMaxRequestBody+1))
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "读取请求体失败")
		}
		if len(raw) > heatListMaxRequestBody {
			return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "请求体过大")
		}
		body = strings.NewReader(string(raw))
	}

	upReq, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadGateway, "构造上游请求失败")
	}
	upReq.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	upReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	upReq.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	// 目标站的数据接口会校验 Origin/Referer；统一使用其自身地址。
	upReq.Header.Set("Origin", p.targetOrigin)
	upReq.Header.Set("Referer", p.targetOrigin+"/companys/")
	if method == http.MethodPost {
		if ct := c.Request().Header.Get("Content-Type"); ct != "" {
			upReq.Header.Set("Content-Type", ct)
		} else {
			upReq.Header.Set("Content-Type", "application/json")
		}
	}
	// 不转发浏览器 Cookie，避免把本站登录凭证带给第三方站点。

	resp, err := p.client.Do(upReq)
	if err != nil {
		slog.Default().Warn("全网热度代理请求失败", "path", targetPath, "error", err)
		if isPage {
			return c.String(http.StatusBadGateway, "全网热度列表暂时无法加载，请稍后重试")
		}
		return echo.NewHTTPError(http.StatusBadGateway, "代理请求失败")
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, heatListMaxResponseBytes+1))
	if err != nil {
		return echo.NewHTTPError(http.StatusBadGateway, "读取上游响应失败")
	}
	if len(data) > heatListMaxResponseBytes {
		return echo.NewHTTPError(http.StatusBadGateway, "上游响应过大")
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if shouldRewriteHeatContent(contentType, targetPath) {
		data = rewriteHeatContent(data)
	}

	if method == http.MethodHead {
		c.Response().Header().Set("Content-Type", contentType)
		c.Response().Header().Set("Cache-Control", heatListCacheControl(resp.Header.Get("Cache-Control")))
		c.Response().WriteHeader(resp.StatusCode)
		return nil
	}

	if isPage && resp.StatusCode != http.StatusOK {
		slog.Default().Warn("全网热度页面返回非 200", "status", resp.StatusCode, "path", targetPath)
		return c.String(http.StatusBadGateway, "全网热度列表暂时无法加载，请稍后重试")
	}

	c.Response().Header().Set("Cache-Control", heatListCacheControl(resp.Header.Get("Cache-Control")))
	return c.Blob(resp.StatusCode, contentType, data)
}

func isAllowedHeatProxyPath(p string) bool {
	if p == "" || strings.Contains(p, "..") || strings.Contains(p, "\\") {
		return false
	}
	return strings.HasPrefix(p, "/companys/") || strings.HasPrefix(p, "/js/") || p == "/favicon.ico"
}

func shouldRewriteHeatContent(contentType, path string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "text/html") || strings.Contains(ct, "text/css") ||
		strings.Contains(ct, "javascript") || strings.Contains(ct, "ecmascript") {
		return true
	}
	lowerPath := strings.ToLower(path)
	return strings.HasSuffix(lowerPath, ".html") || strings.HasSuffix(lowerPath, ".css") || strings.HasSuffix(lowerPath, ".js")
}

var heatPathReplacer = strings.NewReplacer(
	"/companys/", heatListProxyPrefix+"/companys/",
	"/js/", heatListProxyPrefix+"/js/",
)

func rewriteHeatContent(data []byte) []byte {
	return []byte(heatPathReplacer.Replace(string(data)))
}

func heatListCacheControl(upstream string) string {
	if strings.TrimSpace(upstream) != "" {
		return upstream
	}
	return "no-store"
}
