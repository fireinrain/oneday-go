package http

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"
)

const (
	immutableCacheControl  = "public, max-age=31536000, immutable"
	revalidateCacheControl = "no-cache"
	// 与 Nginx gzip_min_length 保持一致，小文件压缩收益不足以抵消头部开销。
	gzipMinSize = 1024
)

// staticAsset 是启动时预读进内存的内嵌静态文件。
// 二进制本身已内嵌全部资源，预读只额外占一份内存，换来：
// 请求阶段零文件读取、每次请求可复用同一份 ETag 与预压缩内容。
type staticAsset struct {
	raw          []byte
	gzip         []byte
	contentType  string
	etag         string
	gzipETag     string
	compressible bool
}

type spaHandler struct {
	assets map[string]staticAsset
}

// serveSPA 托管内嵌前端：
//   - assets/* 与带扩展名的路径必须真实存在，缺失直接 404（避免浏览器把 HTML 当 JS/CSS 解析）；
//   - 仅无扩展名的前端路由（如 /review、/some/deep/route）与根路径回退 index.html；
//   - /api 下的未知路径仍返回 Echo 的 JSON 404。
func serveSPA(fsys fs.FS) echo.HandlerFunc {
	h := newSPAHandler(fsys)
	return h.serve
}

func newSPAHandler(fsys fs.FS) *spaHandler {
	h := &spaHandler{assets: make(map[string]staticAsset)}
	if fsys == nil {
		return h
	}
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, readErr := fs.ReadFile(fsys, p)
		if readErr != nil {
			return readErr
		}
		asset := staticAsset{raw: data, contentType: contentTypeFor(p, data), etag: contentETag(data)}
		asset.compressible = isCompressible(asset.contentType)
		if asset.compressible && len(data) >= gzipMinSize {
			if zipped, zipErr := gzipBytes(data); zipErr == nil && len(zipped) < len(data) {
				asset.gzip = zipped
				asset.gzipETag = contentETag(zipped)
			}
		}
		h.assets[p] = asset
		return nil
	})
	return h
}

func (h *spaHandler) serve(c *echo.Context) error {
	urlPath := c.Request().URL.Path
	p := strings.TrimPrefix(urlPath, "/")
	if p == "api" || strings.HasPrefix(p, "api/") {
		return echo.ErrNotFound
	}
	if p == "" {
		p = "index.html"
	}

	asset, ok := h.assets[p]
	if ok {
		return h.writeAsset(c, p, asset)
	}

	// 缺失的静态资源（assets/* 或任何带扩展名的文件）必须返回 404，
	// 不能回退 index.html，否则前端会收到 200 HTML 再报 MIME/解析错误。
	if p == "assets" || strings.HasPrefix(p, "assets/") || path.Ext(p) != "" {
		return echo.ErrNotFound
	}

	index, ok := h.assets["index.html"]
	if !ok {
		return echo.ErrNotFound
	}
	return h.writeAsset(c, "index.html", index)
}

func (h *spaHandler) writeAsset(c *echo.Context, name string, asset staticAsset) error {
	req := c.Request()
	payload := asset.raw
	etag := asset.etag
	encoding := ""
	useGzip := asset.gzip != nil && acceptsGzip(req.Header.Get("Accept-Encoding"))
	if useGzip {
		payload = asset.gzip
		etag = asset.gzipETag
		encoding = "gzip"
	}

	header := c.Response().Header()
	header.Set("ETag", etag)
	if asset.compressible {
		header.Set("Vary", "Accept-Encoding")
	}
	if strings.HasPrefix(name, "assets/") {
		header.Set("Cache-Control", immutableCacheControl)
	} else {
		header.Set("Cache-Control", revalidateCacheControl)
	}
	header.Set("X-Content-Type-Options", "nosniff")

	if etagMatches(req.Header.Get("If-None-Match"), etag) {
		return c.NoContent(http.StatusNotModified)
	}

	if encoding != "" {
		header.Set("Content-Encoding", encoding)
	}
	header.Set("Content-Length", strconv.Itoa(len(payload)))
	header.Set("Content-Type", asset.contentType)

	if req.Method == http.MethodHead {
		return c.NoContent(http.StatusOK)
	}
	return c.Blob(http.StatusOK, asset.contentType, payload)
}

func contentTypeFor(name string, data []byte) string {
	if ctype := mime.TypeByExtension(path.Ext(name)); ctype != "" {
		return ctype
	}
	return http.DetectContentType(data)
}

func contentETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

func etagMatches(header, etag string) bool {
	if strings.TrimSpace(header) == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		// 显式 q=0 表示客户端拒绝 gzip。
		q := 1.0
		for _, param := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(k), "q") {
				continue
			}
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				q = parsed
			}
		}
		return q > 0
	}
	return false
}

func isCompressible(contentType string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch base {
	case "text/html", "text/css", "text/plain", "text/javascript",
		"application/javascript", "application/json", "application/xml", "text/xml",
		"image/svg+xml":
		return true
	default:
		return false
	}
}

func gzipBytes(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(data); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
