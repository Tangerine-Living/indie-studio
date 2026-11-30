// Package apperr 定义跨越 Wails 边界的错误。
//
// 每个错误都带有稳定的机器码和面向用户的中文消息。
// 前端可以按冒号前的 code 前缀分流，以便针对
// 特定失败做出反应，同时仍然显示可读的消息。
package apperr

import (
	"errors"
	"fmt"
)

// Error 是面向用户的应用错误。
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Detail)
}

// New 创建一个带有 code 和中文消息的错误。
func New(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Newf 创建一个带有格式化中文消息的错误。
func Newf(code, message string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(message, args...)}
}

// WithDetail 附加可以安全地显示在可展开区域
// 或日志文件中的技术细节。
func (e *Error) WithDetail(detail string) *Error {
	e.Detail = detail
	return e
}

// Wrap 保留已有的 *Error；否则用 code 和
// 中文消息包装 err。
func Wrap(code, message string, err error) *Error {
	if err == nil {
		return nil
	}
	var existing *Error
	if errors.As(err, &existing) {
		return existing
	}
	return &Error{Code: code, Message: message, Detail: err.Error()}
}

// Is 报告 err 是否为带有给定 code 的 *Error。
func Is(err error, code string) bool {
	var target *Error
	return errors.As(err, &target) && target.Code == code
}
