package marketdata

import "net/http"

// BrowserUA 是一套接近真实 Chrome 的 User-Agent。
const BrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// SetBrowserHeaders 给请求设置浏览器风格的头，减少被风控的概率。
// referer 为空时不设置 Referer。
func SetBrowserHeaders(req *http.Request, referer string) {
	req.Header.Set("User-Agent", BrowserUA)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
}
