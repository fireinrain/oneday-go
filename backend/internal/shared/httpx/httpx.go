// Package httpx 统一 HTTP 响应信封与错误转换。
//
// 对外响应格式与迁移前的 Python 项目保持一致：
//
//	{"code": 0, "message": "ok", "data": <payload>}
//
// 错误时 code 为业务错误码（默认等于 HTTP 状态码），data 为 null。
package httpx

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/labstack/echo/v5"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
)

// Envelope 是统一响应信封。
type Envelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      any    `json:"data"`
	RequestID string `json:"request_id,omitempty"`
}

// Success 返回成功信封。
func Success(c *echo.Context, data any) error {
	return c.JSON(http.StatusOK, Envelope{Code: 0, Message: "ok", Data: data})
}

// SuccessWithMessage 返回带自定义消息的成功信封。
func SuccessWithMessage(c *echo.Context, message string, data any) error {
	return c.JSON(http.StatusOK, Envelope{Code: 0, Message: message, Data: data})
}

// Created 返回 201 成功信封。
func Created(c *echo.Context, data any) error {
	return c.JSON(http.StatusCreated, Envelope{Code: 0, Message: "ok", Data: data})
}

// Fail 返回错误信封，状态码同时作为业务错误码。
func Fail(c *echo.Context, status int, message string) error {
	return c.JSON(status, Envelope{Code: status, Message: message, Data: nil, RequestID: requestID(c)})
}

// FailCode 返回指定业务错误码的错误信封。
func FailCode(c *echo.Context, status, code int, message string) error {
	return c.JSON(status, Envelope{Code: code, Message: message, Data: nil, RequestID: requestID(c)})
}

// ErrorHandler 把内部错误转换为稳定、统一的对外响应。
type ErrorHandler struct {
	Log *slog.Logger
}

// Handle 实现 echo.HTTPErrorHandler。
//
// 规则：
//   - apperr.Error：使用其状态码/业务码/消息；
//   - echo.HTTPError：沿用 Echo 的状态码（404/405/400 等）；
//   - 其他错误：记录日志并返回 500，绝不把内部细节回给客户端。
func (h *ErrorHandler) Handle(c *echo.Context, err error) {
	req := c.Request()

	if res, ok := c.Response().(*echo.Response); ok && res.Committed {
		return
	}

	if ae, ok := apperr.As(err); ok {
		if ae.Status >= 500 && h.Log != nil {
			h.Log.Error("请求失败", "method", req.Method, "path", req.URL.Path, "error", ae.Err, "request_id", requestID(c))
		}
		h.writeFail(c, ae.Status, ae.Code, ae.Message)
		return
	}

	var sc echo.HTTPStatusCoder
	if errors.As(err, &sc) {
		status := sc.StatusCode()
		msg := statusMessage(status)
		// 4xx 允许 Echo/处理器提供的安全消息；5xx 一律使用稳定文案，
		// 避免把底层错误文本经 HTTPError.Message 带给客户端。
		if status < 500 {
			var he *echo.HTTPError
			if errors.As(err, &he) && he.Message != "" {
				msg = he.Message
			}
		} else if h.Log != nil {
			h.Log.Error("请求失败",
				"method", req.Method,
				"path", req.URL.Path,
				"request_id", requestID(c),
				"error", err,
			)
		}
		h.writeFail(c, status, status, msg)
		return
	}

	if h.Log != nil {
		h.Log.Error("未处理异常",
			"method", req.Method,
			"path", req.URL.Path,
			"request_id", requestID(c),
			"error", err,
		)
	}
	h.writeFail(c, http.StatusInternalServerError, http.StatusInternalServerError, "服务器内部错误")
}

// writeFail 写出错误响应；连接已断开等写入失败无法再补救，只记录日志便于排查。
func (h *ErrorHandler) writeFail(c *echo.Context, status, code int, msg string) {
	if err := FailCode(c, status, code, msg); err != nil {
		if h.Log != nil {
			h.Log.Warn("写入错误响应失败", "status", status, "error", err)
		} else {
			slog.Default().Warn("写入错误响应失败", "status", status, "error", err)
		}
	}
}

// requestID 读取 RequestID 中间件写入响应头的请求 ID。
func requestID(c *echo.Context) string {
	return c.Response().Header().Get(echo.HeaderXRequestID)
}

// statusMessage 把常见 HTTP 状态码转换为稳定的中文提示。
func statusMessage(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "请求参数错误"
	case http.StatusUnauthorized:
		return "需要登录"
	case http.StatusForbidden:
		return "权限不足"
	case http.StatusNotFound:
		return "资源不存在"
	case http.StatusMethodNotAllowed:
		return "方法不允许"
	case http.StatusRequestEntityTooLarge:
		return "请求体过大"
	case http.StatusUnprocessableEntity:
		return "参数校验失败"
	case http.StatusTooManyRequests:
		return "请求过于频繁"
	case http.StatusInternalServerError:
		return "服务器内部错误"
	case http.StatusBadGateway:
		return "外部数据源暂不可用"
	case http.StatusServiceUnavailable:
		return "服务暂不可用"
	case http.StatusGatewayTimeout:
		return "上游响应超时"
	default:
		return "请求失败"
	}
}

// Pagination 是分页元信息，字段与原项目一致。
type Pagination struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
	Pages    int `json:"pages"`
}

// Paginated 构造分页数据体：{"items": [...], "pagination": {...}}。
func Paginated(items any, total, page, pageSize int) any {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	pages := (total + pageSize - 1) / pageSize
	if pages < 1 {
		pages = 1
	}
	return map[string]any{
		"items": items,
		"pagination": Pagination{
			Page:     page,
			PageSize: pageSize,
			Total:    total,
			Pages:    pages,
		},
	}
}
