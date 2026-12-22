// Package middleware 提供 HTTP 横切能力。
package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/fight-for-stock/backend/internal/shared/apperr"
)

// AccessLog 记录每个请求的方法、路径、状态码、耗时与请求 ID。
// 它放在 RequestID 之后，保证日志能带上请求 ID。
func AccessLog(log *slog.Logger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: c.Response(), status: http.StatusOK}
			c.SetResponse(rec)

			err := next(c)

			status := rec.status
			if err != nil && status < http.StatusBadRequest {
				// 错误处理器在中间件返回之后才写响应，这里按错误类型推导状态码。
				if ae, ok := apperr.As(err); ok {
					status = ae.Status
				} else if code := echo.StatusCode(err); code != 0 {
					status = code
				} else {
					status = http.StatusInternalServerError
				}
			}

			req := c.Request()
			log.Info("http",
				"method", req.Method,
				"path", req.URL.Path,
				"status", status,
				"duration_ms", time.Since(start).Milliseconds(),
				"request_id", c.Response().Header().Get(echo.HeaderXRequestID),
				"remote_ip", c.RealIP(),
			)
			return err
		}
	}
}

func asHTTPError(err error, target **echo.HTTPError) bool {
	for err != nil {
		if he, ok := err.(*echo.HTTPError); ok {
			*target = he
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// statusRecorder 记录实际写出的状态码。
type statusRecorder struct {
	http.ResponseWriter
	status  int
	written bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.written {
		r.status = code
		r.written = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.written {
		r.written = true
	}
	return r.ResponseWriter.Write(b)
}

// Flush 保留流式响应能力（SSE 等）。
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
