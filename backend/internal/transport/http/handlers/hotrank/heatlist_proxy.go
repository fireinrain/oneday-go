package hotrank

import (
	"net/http"

	"github.com/labstack/echo/v5"
)

// HeatListProxy 原用于通过同源反向代理加载第三方全网热度聚合页面。
//
// 该页面内容不受控，无法保证不包含北交所/北证/新三板股票和信息；
// 按系统硬性排除规则，入口已停用：不再向第三方发起请求，统一返回 410 Gone。
type HeatListProxy struct {
	client *http.Client
}

// NewHeatListProxy 保留构造签名以兼容装配；client 不再用于发起请求。
func NewHeatListProxy(client *http.Client) *HeatListProxy {
	return &HeatListProxy{client: client}
}

// RegisterHeatListProxy 保留原路由路径，统一返回 410，避免旧链接打到第三方内容。
func RegisterHeatListProxy(g *echo.Group, p *HeatListProxy) {
	if p == nil {
		return
	}
	hr := g.Group("/hot-rank")
	hr.GET("/heat-list", p.Page)
	hr.Any("/heat-proxy/*", p.Proxy)
}

// Page 返回 410：第三方全网热度列表因无法保证不含北交所内容而停用。
func (p *HeatListProxy) Page(c *echo.Context) error {
	return echo.NewHTTPError(http.StatusGone, "全网热度列表为第三方内容，无法保证不含北交所信息，已按系统规则停用")
}

// Proxy 返回 410，不再转发任何资源或数据请求。
func (p *HeatListProxy) Proxy(c *echo.Context) error {
	return echo.NewHTTPError(http.StatusGone, "全网热度列表为第三方内容，无法保证不含北交所信息，已按系统规则停用")
}
