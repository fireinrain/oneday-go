package http

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/labstack/echo/v5"
)

// serveSPA 托管内嵌前端：命中静态文件就返回，否则回退 index.html（前端路由）。
// /api 下的未知路径仍返回 JSON 404。
func serveSPA(fsys fs.FS) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p := strings.TrimPrefix(c.Request().URL.Path, "/")
		if strings.HasPrefix(p, "api/") {
			return echo.ErrNotFound
		}
		if p == "" {
			p = "index.html"
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			data, err = fs.ReadFile(fsys, "index.html")
			if err != nil {
				return echo.ErrNotFound
			}
			p = "index.html"
		}
		ctype := mime.TypeByExtension(path.Ext(p))
		if ctype == "" {
			ctype = http.DetectContentType(data)
		}
		return c.Blob(http.StatusOK, ctype, data)
	}
}
