// Package apperr 定义应用错误。
//
// 错误同时携带 HTTP 状态码与业务错误码，由 HTTP 层的统一错误处理器
// 转换为对外响应；原始错误只进日志，不返回给客户端。
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// Error 是可对外安全展示的应用错误。
type Error struct {
	Status  int    // HTTP 状态码
	Code    int    // 业务错误码（沿用原项目：默认等于 HTTP 状态码）
	Message string // 对外消息
	Err     error  // 内部原因，不对外暴露
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

// Unwrap 支持 errors.Is / errors.As 检查内部原因。
func (e *Error) Unwrap() error { return e.Err }

// New 创建一个应用错误。
func New(status, code int, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Wrap 包装内部错误。
func Wrap(err error, status, code int, message string) *Error {
	return &Error{Status: status, Code: code, Message: message, Err: err}
}

// 常用错误构造器。

func BadRequest(message string) *Error {
	return New(http.StatusBadRequest, http.StatusBadRequest, message)
}

func Validation(message string) *Error {
	return New(http.StatusUnprocessableEntity, http.StatusUnprocessableEntity, message)
}

func Unauthorized(message string) *Error {
	if message == "" {
		message = "需要登录"
	}
	return New(http.StatusUnauthorized, http.StatusUnauthorized, message)
}

func Forbidden(message string) *Error {
	if message == "" {
		message = "权限不足"
	}
	return New(http.StatusForbidden, http.StatusForbidden, message)
}

func NotFound(message string) *Error {
	if message == "" {
		message = "资源不存在"
	}
	return New(http.StatusNotFound, http.StatusNotFound, message)
}

func Conflict(message string) *Error {
	return New(http.StatusConflict, http.StatusConflict, message)
}

func Unavailable(message string) *Error {
	return New(http.StatusServiceUnavailable, http.StatusServiceUnavailable, message)
}

func Internal(err error) *Error {
	return Wrap(err, http.StatusInternalServerError, http.StatusInternalServerError, "服务器内部错误")
}

// Upstream 表示第三方上游或外部数据源不可用。
// message 必须是稳定、可安全展示的文案；err 仅作为内部原因写入服务端日志。
func Upstream(message string, err error) *Error {
	if message == "" {
		message = "外部数据源暂不可用"
	}
	return Wrap(err, http.StatusBadGateway, http.StatusBadGateway, message)
}

// ServiceUnavailable 表示依赖服务或能力暂不可用。
// message 必须是稳定、可安全展示的文案；err 仅作为内部原因写入服务端日志。
func ServiceUnavailable(message string, err error) *Error {
	if message == "" {
		message = "服务暂不可用"
	}
	return Wrap(err, http.StatusServiceUnavailable, http.StatusServiceUnavailable, message)
}

// PublicMessage 返回可安全展示给客户端的文案。
// 仅 apperr.Error 的 Message 可信；其他错误一律退化为调用方提供的 fallback。
func PublicMessage(err error, fallback string) string {
	if ae, ok := As(err); ok && ae.Message != "" {
		return ae.Message
	}
	if fallback == "" {
		fallback = "服务暂时不可用，请稍后重试"
	}
	return fallback
}

// As 提取 *Error。
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}
