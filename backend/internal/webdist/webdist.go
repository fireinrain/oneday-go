// Package webdist 内嵌构建后的前端静态资源。
//
// dist/index.html 是仓库内的占位文件，保证 `go build` 在没有构建前端时也能通过；
// 发布构建会用 `web/dist` 覆盖它（见 Makefile 与 GitHub Actions）。
package webdist

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

// FS 返回以 dist 为根的静态资源（index.html、assets/...）。
func FS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		return embedded
	}
	return sub
}
