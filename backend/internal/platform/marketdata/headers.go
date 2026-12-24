package marketdata

import "net/http"

// BrowserUA 是一套接近真实 Chrome 的 User-Agent。
const BrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// BrowserHeaders 返回浏览器风格请求头（map 形式，供代理池等不直接构造 http.Request 的场景使用）。
// referer 为空时不包含 Referer。
func BrowserHeaders(referer string) map[string]string {
	h := map[string]string{
		"User-Agent":      BrowserUA,
		"Accept":          "application/json, text/plain, */*",
		"Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
	}
	if referer != "" {
		h["Referer"] = referer
	}
	return h
}

// SetBrowserHeaders 给请求设置浏览器风格的头，减少被风控的概率。
// referer 为空时不设置 Referer。
func SetBrowserHeaders(req *http.Request, referer string) {
	for k, v := range BrowserHeaders(referer) {
		req.Header.Set(k, v)
	}
}
